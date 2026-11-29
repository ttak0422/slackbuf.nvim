package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOAuthPKCEAndBearerOnly(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	redirect := "http://" + ln.Addr().String() + "/slack/callback"
	c := New()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var challenge string
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Host != "slack.com" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected OAuth destination or cookie")
		}
		switch r.URL.Path {
		case "/api/oauth.v2.access":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			verifier := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(verifier[:]) != challenge ||
				r.Form.Get("redirect_uri") != redirect || r.Form.Get("code") != "test-code" || r.Form.Get("client_secret") != "" || r.Header.Get("Authorization") != "" {
				t.Fatal("PKCE exchange mismatch")
			}
			fmt.Fprintf(rec, `{"ok":true,"team":{"id":"T123"},"authed_user":{"id":"U123","access_token":"xoxp-fixture","token_type":"user","scope":%q}}`, OAuthUserScopes)
		case "/api/auth.test":
			if r.Header.Get("Authorization") != "Bearer xoxp-fixture" {
				t.Fatal("missing OAuth bearer")
			}
			fmt.Fprint(rec, `{"ok":true,"team":"Synthetic workspace","team_id":"T123","user_id":"U123"}`)
		case "/api/chat.postMessage":
			fmt.Fprint(rec, `{"ok":true,"channel":"D123","ts":"123.123456","message":{"user":"U123"}}`)
		default:
			t.Fatalf("unexpected API path %s", r.URL.Path)
		}
		return rec.Result(), nil
	})
	s, err := c.login(ctx, "123.456", redirect, ln, func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		q := u.Query()
		if u.Host != "slack.com" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "" || q.Get("user_scope") != OAuthUserScopes || q.Get("state") == "" {
			t.Fatal("unexpected authorization URL")
		}
		challenge = q.Get("code_challenge")
		for _, test := range []struct {
			state string
			code  int
		}{{"incorrect", 400}, {q.Get("state"), 200}} {
			req, err := http.NewRequestWithContext(ctx, "GET", redirect+"?code=test-code&state="+url.QueryEscape(test.state), nil)
			if err != nil {
				return err
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			res.Body.Close()
			if res.StatusCode != test.code {
				t.Fatalf("callback %d, want %d", res.StatusCode, test.code)
			}
		}
		return nil
	})
	if err != nil || !s.LoggedIn() || s.BrowserSession() || s.Workspace.UserID != "U123" {
		t.Fatalf("bad OAuth login: %v", err)
	}
	if _, err := c.PostMessage(ctx, s, "D123", "", "hello"); err != nil {
		t.Fatal(err)
	}
}

func TestOAuthRefreshIsSharedAcrossRequests(t *testing.T) {
	c := New()
	var refreshes atomic.Int32
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Path == "/api/oauth.v2.access" {
			refreshes.Add(1)
			if err := r.ParseForm(); err != nil || r.Form.Get("refresh_token") != "xoxe-expired" || r.Form.Get("client_secret") != "" {
				t.Error("invalid refresh form")
			}
			fmt.Fprint(rec, `{"ok":true,"access_token":"xoxe.xoxp-renewed","refresh_token":"xoxe-rotated","expires_in":43200,"token_type":"user"}`)
		} else {
			if r.Header.Get("Cookie") != "" || !strings.HasSuffix(r.Header.Get("Authorization"), "xoxe.xoxp-renewed") {
				t.Error("wrong authenticated request")
			}
			fmt.Fprint(rec, `{"ok":true,"messages":[]}`)
		}
		return rec.Result(), nil
	})
	s := Session{Workspace: Workspace{ID: "T123", UserID: "U123"}, oauth: &oauthSession{clientID: "123.456", token: oauthGrant{ID: "U123", Refresh: "xoxe-expired"}, expires: time.Now()}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.History(context.Background(), s, "D123"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if refreshes.Load() != 1 {
		t.Fatalf("refreshed %d times", refreshes.Load())
	}
}
