package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBrowserSessionLoginAndThreadPost(t *testing.T) {
	const token = "xoxc-fixture"
	const cookie = "fixture%2Fsession"
	c := New()
	calls := 0
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "slack.com" || r.Header.Get("Authorization") != "Bearer "+token ||
			r.Header.Get("Cookie") != "d="+cookie {
			t.Fatal("browser session missing on allowed origin")
		}
		var body string
		switch r.URL.Path {
		case "/api/auth.test":
			body = `{"ok":true,"team":"Fixture","team_id":"T123","user":"alice","user_id":"U123"}`
		case "/api/chat.postMessage":
			if err := r.ParseForm(); err != nil || r.Form.Get("channel") != "D123" ||
				r.Form.Get("thread_ts") != "5.000001" || r.Form.Get("text") != "a & b 日本語" {
				t.Fatal("incorrect thread post form")
			}
			body = `{"ok":true,"channel":"D123","ts":"5.000002","message":{"ts":"5.000002","user":"U123"}}`
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := context.Background()
	s, err := c.LoginBrowser(ctx, token, cookie)
	if err != nil || s.Workspace != (Workspace{ID: "T123", Name: "Fixture"}) {
		t.Fatalf("browser login: %v", err)
	}
	if _, err = s.EncodeCredential(); err == nil {
		t.Fatal("browser session must not be persistable")
	}
	posted, err := c.PostMessage(ctx, s, "D123", "5.000001", "a & b 日本語")
	if err != nil || posted.TS != "5.000002" || calls != 2 {
		t.Fatalf("post: %v, calls: %d", err, calls)
	}
	c.base = "https://not-slack.example"
	if _, err := c.PostMessage(ctx, s, "D123", "", "test"); err == nil || calls != 2 {
		t.Fatal("attempted to send browser credentials outside Slack")
	}
}

func TestBrowserSessionInvalidCredentialsAndRedirect(t *testing.T) {
	c := New()
	calls := 0
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 {
			t.Fatal("followed redirect with session credentials")
		}
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": {"https://not-slack.example"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	for _, pair := range [][2]string{{"xoxp-fixture", "valid"}, {"xoxc-fixture", "x; d=y"}, {"xoxc-fixture", ""}} {
		if _, err := c.LoginBrowser(context.Background(), pair[0], pair[1]); err == nil || calls != 0 {
			t.Fatal("invalid credentials were accepted or sent")
		}
	}
	if _, err := c.LoginBrowser(context.Background(), "xoxc-fixture", "valid"); err == nil || calls != 1 {
		t.Fatal("redirect did not fail login")
	}
}

func TestBrowserSessionCannotLoginAsBotOrExpired(t *testing.T) {
	for _, tc := range []struct{ response, want string }{
		{`{"ok":true,"team":"Fixture","team_id":"T123","user_id":"U123","bot_id":"B123"}`, "did not verify"},
		{`{"ok":false,"error":"token_revoked"}`, "SlackBufWorkspace"},
	} {
		c := New()
		c.http.Transport = uploadTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
		})
		_, err := c.LoginBrowser(context.Background(), "xoxc-fixture", "valid")
		if err == nil || !strings.Contains(fmt.Sprint(err), tc.want) {
			t.Fatalf("unexpected result: %v", err)
		}
	}
}
