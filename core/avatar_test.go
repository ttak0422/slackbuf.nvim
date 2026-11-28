package core

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type avatarTransport func(*http.Request) (*http.Response, error)

func (f avatarTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAvatarFromSlackProfile(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxp-fixture" {
			t.Error("profile request must be authorized")
		}
		switch r.URL.Path {
		case "/api/users.info":
			if r.URL.Query().Get("user") != "U1" {
				t.Error("wrong user")
			}
			fmt.Fprint(w, `{"ok":true,"user":{"id":"U1","profile":{"image_48":"https://avatars.slack-edge.com/user.png"}}}`)
		case "/api/bots.info":
			if r.URL.Query().Get("bot") != "B1" {
				t.Error("wrong bot")
			}
			fmt.Fprint(w, `{"ok":true,"bot":{"id":"B1","icons":{"image_48":"https://a.slack-edge.com/bot.png"}}}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer api.Close()

	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for x := range 8 {
		for y := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(10 * (x / 2)), G: uint8(20 * (y / 2)), B: 90, A: 255})
		}
	}
	img.SetNRGBA(0, 0, color.NRGBA{})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	c := New()
	c.base = api.URL
	attempts := 0
	c.images.Transport = avatarTransport(func(r *http.Request) (*http.Response, error) {
		attempts++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credentials sent to avatar CDN")
		}
		switch r.URL.Path {
		case "/user.png", "/bot.png":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(encoded.Bytes()))}, nil
		case "/redirect":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.org/other.png"}},
				Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			t.Errorf("unexpected CDN request %s", r.URL)
			return nil, fmt.Errorf("unexpected CDN request")
		}
	})
	for _, id := range []AvatarAuthor{{User: "U1"}, {Bot: "B1"}} {
		face, err := c.Avatar(context.Background(), Session{token: "xoxp-fixture"}, id)
		if err != nil || face[0] != "00005abf" || face[3] != "1e005aff" || face[15] != "1e3c5aff" {
			t.Fatalf("avatar %v: %v, %v", id, face, err)
		}
	}
	for _, invalid := range []string{"https://example.org/avatar.png", "https://avatars.slack-edge.com:444/x",
		"http://avatars.slack-edge.com/x", "https://x@avatars.slack-edge.com/x"} {
		if _, err := downloadAvatar(context.Background(), c.images, invalid); err == nil {
			t.Fatalf("accepted non-CDN URL %s", invalid)
		}
	}
	if attempts != 2 {
		t.Fatal("invalid URL reached network")
	}
	if _, err := downloadAvatar(context.Background(), c.images, "https://avatars.slack-edge.com/redirect"); err == nil || attempts != 3 {
		t.Fatal("redirect must not be followed")
	}
}
