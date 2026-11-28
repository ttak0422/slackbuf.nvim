package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPKCEAndDMHistory(t *testing.T) {
	var exchanged atomic.Int32
	challenge := make(chan string, 1)
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/oauth.v2.access":
			exchanged.Add(1)
			if err := r.ParseForm(); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if r.Method != "POST" || r.Form.Get("client_secret") != "" || r.Form.Get("code") != "fixture-code" ||
				strings.HasPrefix(r.Form.Get("redirect_uri"), "http://127.0.0.1:") == false ||
				(<-challenge) != base64.RawURLEncoding.EncodeToString(sum[:]) {
				t.Error("incorrect authorization exchange")
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"ok":true,"team":{"id":"T123"},"authed_user":{"access_token":"xoxe.xoxp-fixture","scope":"im:history,im:read,users:read"}}`)
		case "/api/conversations.history":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer xoxe.xoxp-fixture" ||
				r.URL.Query().Get("channel") != "D123" || r.URL.Query().Get("limit") != "30" {
				t.Error("incorrect history request")
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"ok":true,"messages":[{"user":"U123","text":"こんにちは\n次の行","ts":"1795831000.000001"}]}`)
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer slack.Close()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	redirect := "http://" + ln.Addr().String() + "/slack/callback"
	c := New()
	c.base = slack.URL
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := c.login(ctx, "123.456", redirect, ln, func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		q := u.Query()
		if q.Get("user_scope") != userScopes || q.Get("scope") != "" || q.Has("team") ||
			q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != redirect ||
			u.Path != "/oauth/v2/authorize" {
			t.Error("incorrect authorization parameters")
		}
		challenge <- q.Get("code_challenge")
		for _, v := range []struct {
			s      string
			status int
		}{{"wrong", 400}, {q.Get("state"), 200}} {
			res, err := c.http.Get(redirect + "?" + url.Values{"state": {v.s}, "code": {"fixture-code"}}.Encode())
			if err != nil {
				return err
			}
			res.Body.Close()
			if res.StatusCode != v.status {
				t.Errorf("callback status = %d", res.StatusCode)
			}
			if v.status == 400 && exchanged.Load() != 0 {
				t.Error("exchanged invalid state")
			}
		}
		return nil
	})
	if err != nil || !s.LoggedIn() || s.Workspace.ID != "T123" || exchanged.Load() != 1 {
		t.Fatalf("login: %v, got %d exchanges", err, exchanged.Load())
	}
	msgs, err := c.History(ctx, s, "D123")
	if err != nil || len(msgs) != 1 || msgs[0].TS != "1795831000.000001" || msgs[0].Text != "こんにちは\n次の行" {
		t.Fatalf("history: %v %+v", err, msgs)
	}
	if _, err := c.History(ctx, s, "U100"); err == nil {
		t.Fatal("accepted a user ID as a conversation")
	}
}

func TestRateLimitAndRedirect(t *testing.T) {
	var hitRedirect atomic.Bool
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("channel") {
		case "D1":
			w.Header().Set("Retry-After", "15")
			w.WriteHeader(429)
		case "D2":
			http.Redirect(w, r, "/redirected", http.StatusFound)
		default:
			hitRedirect.Store(true)
			w.WriteHeader(500)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	s := Session{token: "xoxp-fixture"}
	for _, v := range []struct{ id, want string }{{"D1", "15s"}, {"D2", "302"}} {
		_, err := c.History(context.Background(), s, v.id)
		if err == nil || !strings.Contains(err.Error(), v.want) {
			t.Fatalf("error for %s: %v", v.id, err)
		}
	}
	if hitRedirect.Load() {
		t.Fatal("followed a redirect")
	}
}

func TestInvalidWorkspace(t *testing.T) {
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true,"team":{"id":"not-a-workspace"},"authed_user":{"access_token":"xoxp-fixture","scope":"im:history,im:read,users:read"}}`)
	}))
	defer slack.Close()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	redirect := "http://" + ln.Addr().String() + "/slack/callback"
	c := New()
	c.base = slack.URL
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := c.login(ctx, "123.456", redirect, ln, func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		res, err := c.http.Get(redirect + "?" + url.Values{"state": {u.Query().Get("state")}, "code": {"fixture-code"}}.Encode())
		if err != nil {
			return err
		}
		return res.Body.Close()
	})
	if err == nil || !strings.Contains(err.Error(), "valid workspace") || session.LoggedIn() {
		t.Fatalf("invalid workspace did not fail closed: %v", err)
	}
}

func TestConversationSelectorData(t *testing.T) {
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxp-fixture" {
			t.Error("missing user authorization")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/users.conversations":
			switch r.URL.Query().Get("types") {
			case "im":
				if r.URL.Query().Get("cursor") == "next" {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","user":"U1","is_im":true},{"id":"D2","user":"U2","is_im":true}]}`)
				} else {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","user":"U1","is_im":true},{"id":"C1","is_im":false}],"response_metadata":{"next_cursor":"next"}}`)
				}
			case "public_channel":
				if r.URL.Query().Get("cursor") == "public-next" {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C1","name":"general","is_channel":true}]}`)
				} else {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C99","is_channel":true,"is_archived":true}],"response_metadata":{"next_cursor":"public-next"}}`)
				}
			case "private_channel":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"G1","name":"secret","is_group":true,"is_private":true},{"id":"C2","name":"modern-private","is_channel":true,"is_private":true},{"id":"G3","is_mpim":true,"is_private":true}]}`)
			default:
				t.Error("unexpected conversation category")
			}
		case "/api/users.list":
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"U1","real_name":"Dot","profile":{"display_name":"ドット"}}]}`)
		default:
			t.Error("unexpected API request")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	var batches []ConversationList
	list, err := c.StreamConversations(context.Background(), Session{token: "xoxp-fixture"}, func(delta ConversationList) {
		batches = append(batches, delta)
	})
	if len(batches) != 5 || batches[0].Items[0].ID != "D1" || batches[1].Items[0].ID != "D2" ||
		batches[2].Items[0].ID != "C1" || batches[4].Names["U1"] != "ドット" {
		t.Fatalf("incremental conversation updates: %+v", batches)
	}
	items := list.Items
	if err != nil || len(items) != 5 || items[0].ID != "D1" || items[0].Name != "ドット" ||
		items[1].ID != "D2" || items[1].Name != "" || items[2].ID != "C1" || items[2].Name != "general" ||
		items[2].Kind != "public_channel" || items[3].ID != "G1" || items[4].ID != "C2" ||
		items[3].Kind != "private_channel" || items[4].Kind != "private_channel" || list.Names["U1"] != "ドット" {
		t.Fatalf("selector conversations: %v %+v", err, list)
	}
}

func TestExistingDMSessionWithoutChannelScopes(t *testing.T) {
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/users.conversations" && r.URL.Query().Get("types") == "im":
			fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","is_im":true}]}`)
		case r.URL.Path == "/api/users.conversations":
			fmt.Fprint(w, `{"ok":false,"error":"missing_scope"}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	list, err := c.Conversations(context.Background(), Session{token: "xoxp-fixture"})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != "D1" ||
		strings.Join(list.MissingScopes, ",") != "channels:read,groups:read" {
		t.Fatalf("legacy session: %+v %v", list, err)
	}
}

func TestAppManifest(t *testing.T) {
	raw := AppManifest()
	for _, required := range []string{Redirect, `"pkce_enabled": true`, `"im:history"`, `"im:read"`, `"users:read"`, `"chat:write"`, `"channels:read"`, `"channels:history"`, `"groups:read"`, `"groups:history"`} {
		if !strings.Contains(raw, required) {
			t.Errorf("missing %s in manifest", required)
		}
	}
	for _, forbidden := range []string{`"bot"`, `"client_secret"`} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("unexpected %s in manifest", forbidden)
		}
	}
}

func TestTokenRotation(t *testing.T) {
	s := Session{token: "xoxe.xoxp-old", refresh: "xoxe-old", expiresAt: time.Now(), Workspace: Workspace{ID: "T123", Name: "Fixture"}}
	var nested atomic.Bool
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/oauth.v2.access" || r.ParseForm() != nil ||
			r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("client_id") != "123.456" ||
			r.Form.Get("refresh_token") != "xoxe-old" || r.Form.Get("client_secret") != "" ||
			r.Form.Get("code_verifier") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected OAuth refresh request")
			w.WriteHeader(400)
			return
		}
		if nested.Load() {
			fmt.Fprint(w, `{"ok":true,"authed_user":{"access_token":"xoxe.xoxp-new","refresh_token":"xoxe-new","expires_in":43200}}`)
		} else {
			fmt.Fprint(w, `{"ok":true,"access_token":"xoxe.xoxp-new","refresh_token":"xoxe-new","expires_in":43200,"token_type":"user"}`)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	if !s.NeedsRefresh(time.Now()) {
		t.Fatal("expired session needs refresh")
	}
	next, err := c.Refresh(context.Background(), "123.456", s)
	if err != nil || next.token != "xoxe.xoxp-new" || next.refresh != "xoxe-new" ||
		next.NeedsRefresh(time.Now()) || next.Workspace != s.Workspace {
		t.Fatal("did not return the expected replacement session", err)
	}
	nested.Store(true)
	wrapped, err := c.Refresh(context.Background(), "123.456", s)
	if err != nil || wrapped.token != next.token || wrapped.refresh != next.refresh {
		t.Fatal("did not accept authed_user refresh response", err)
	}
	raw, err := next.EncodeCredential()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCredential(raw)
	if err != nil || decoded.token != next.token || decoded.refresh != next.refresh || !decoded.expiresAt.Equal(next.expiresAt) {
		t.Fatal("credential round trip failed", err)
	}
}

func TestDMThreadsAndExplicitPost(t *testing.T) {
	var posts atomic.Int32
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxp-fixture" {
			t.Error("request did not use the user token")
		}
		switch r.URL.Path {
		case "/api/conversations.replies":
			if r.Method != "GET" || r.URL.Query().Get("channel") != "D1" ||
				r.URL.Query().Get("ts") != "1.000001" || r.URL.Query().Get("cursor") != "page2" || r.URL.Query().Get("limit") != "50" {
				t.Error("wrong thread target or cursor")
			}
			fmt.Fprint(w, `{"ok":true,"messages":[{"text":"reply","ts":"2.000001","thread_ts":"1.000001"}],"response_metadata":{"next_cursor":"page3"}}`)
		case "/api/chat.postMessage":
			posts.Add(1)
			var msg map[string]any
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" ||
				json.NewDecoder(r.Body).Decode(&msg) != nil || msg["channel"] != "D1" ||
				msg["unfurl_links"] != false || msg["unfurl_media"] != false || msg["mrkdwn"] != false {
				t.Error("wrong post request")
			}
			switch msg["text"] {
			case "返信\n二行目":
				if msg["thread_ts"] != "1.000001" {
					t.Error("reply lost its thread root")
				}
				fmt.Fprint(w, `{"ok":true,"channel":"D1","ts":"3.000001"}`)
			case "new":
				if msg["thread_ts"] != nil {
					t.Error("top-level message had a thread root")
				}
				fmt.Fprint(w, `{"ok":true,"channel":"D1","ts":"4.000001"}`)
			case "missing":
				fmt.Fprint(w, `{"ok":false,"error":"missing_scope"}`)
			case "uncertain":
				w.WriteHeader(500)
			default:
				t.Error("unexpected post contents")
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	s := Session{token: "xoxp-fixture"}
	ctx := context.Background()
	page, err := c.Thread(ctx, s, "D1", "1.000001", "page2")
	if err != nil || len(page.Messages) != 1 || page.Cursor != "page3" || page.Messages[0].ThreadTS != "1.000001" {
		t.Fatalf("thread fetch: %+v %v", page, err)
	}
	if got, err := c.Post(ctx, s, "D1", "1.000001", "返信\n二行目"); got != "3.000001" || err != nil {
		t.Fatal("reply not confirmed:", err)
	}
	if got, err := c.Post(ctx, s, "D1", "", "new"); got != "4.000001" || err != nil {
		t.Fatal("new DM not confirmed:", err)
	}
	if _, err := c.Post(ctx, s, "D1", "", "missing"); err == nil || !strings.Contains(err.Error(), "chat:write") || errors.Is(err, ErrPostUncertain) {
		t.Fatalf("missing scope must not be treated as an uncertain send: %v", err)
	}
	if _, err := c.Post(ctx, s, "D1", "", "uncertain"); !errors.Is(err, ErrPostUncertain) {
		t.Fatalf("HTTP error must be classified as uncertain: %v", err)
	}
	if _, err := c.Post(ctx, s, "U1", "", "invalid"); err == nil || posts.Load() != 4 {
		t.Fatal("invalid destination reached Slack or a post was retried")
	}
}

func TestHistoryPageFallsBackToTimeBoundary(t *testing.T) {
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/conversations.history" || r.URL.Query().Get("limit") != "30" ||
			r.URL.Query().Get("cursor") != "" {
			t.Error("bad history request")
		}
		if r.URL.Query().Get("latest") == "" {
			fmt.Fprint(w, `{"ok":true,"messages":[{"text":"newest","ts":"3.000001"},{"text":"oldest","ts":"2.000001"}],"has_more":true}`)
		} else if r.URL.Query().Get("latest") == "2.000001" {
			fmt.Fprint(w, `{"ok":true,"messages":[{"text":"older","ts":"1.000001"}],"has_more":false}`)
		} else {
			t.Error("wrong older boundary")
			w.WriteHeader(400)
		}
	}))
	defer slack.Close()
	c := New()
	c.base = slack.URL
	s := Session{token: "xoxp-fixture"}
	ctx := context.Background()
	p, err := c.HistoryPage(ctx, s, "D1", "")
	if err != nil || p.Cursor != "ts:2.000001" {
		t.Fatal("history did not supply a fallback cursor", err)
	}
	p, err = c.HistoryPage(ctx, s, "D1", p.Cursor)
	if err != nil || p.Cursor != "" || len(p.Messages) != 1 || p.Messages[0].TS != "1.000001" {
		t.Fatal("older page did not stop", err)
	}
}

func TestChannelHistoryThreadAndPost(t *testing.T) {
	for _, id := range []string{"C123", "G789"} {
		t.Run(id, func(t *testing.T) {
			slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer xoxp-fixture" {
					t.Error("channel access must use the authorized user token")
				}
				switch r.URL.Path {
				case "/api/conversations.history", "/api/conversations.replies":
					q := r.URL.Query()
					if q.Get("channel") != id || r.Method != "GET" {
						t.Error("incorrect channel history target")
					}
					if r.URL.Path == "/api/conversations.replies" && q.Get("ts") != "1.000001" {
						t.Error("incorrect thread root")
					}
					fmt.Fprint(w, `{"ok":true,"messages":[{"text":"message","ts":"1.000001","username":"Buildbot","bot_id":"B123","reactions":[{"name":"white_check_mark","count":2}]}]}`)
				case "/api/chat.postMessage":
					var body struct {
						Channel  string `json:"channel"`
						ThreadTS string `json:"thread_ts"`
						Text     string `json:"text"`
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil ||
						body.Channel != id || body.ThreadTS != "1.000001" || body.Text != "reply" {
						t.Error("incorrect channel send target")
					}
					fmt.Fprintf(w, `{"ok":true,"channel":%q,"ts":"2.000001","message":{"user":"U123"}}`, id)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
			}))
			defer slack.Close()
			c := New()
			c.base = slack.URL
			ctx, s := context.Background(), Session{token: "xoxp-fixture"}
			if page, err := c.HistoryPage(ctx, s, id, ""); err != nil || len(page.Messages) != 1 || page.Messages[0].BotID != "B123" ||
				len(page.Messages[0].Reactions) != 1 || page.Messages[0].Reactions[0].Count != 2 {
				t.Fatalf("channel history: %+v %v", page, err)
			}
			if page, err := c.Thread(ctx, s, id, "1.000001", ""); err != nil || len(page.Messages) != 1 {
				t.Fatalf("channel thread: %+v %v", page, err)
			}
			if posted, err := c.PostMessage(ctx, s, id, "1.000001", "reply"); err != nil || posted.TS != "2.000001" || posted.User != "U123" {
				t.Fatalf("channel send: %+v %v", posted, err)
			}
		})
	}
}

func TestDeltaUsesOldestForHistoryAndReplies(t *testing.T) {
	for _, root := range []string{"", "1.000001"} {
		call := 0
		slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			call++
			expectedPath := "/api/conversations.history"
			if root != "" {
				expectedPath = "/api/conversations.replies"
			}
			q := r.URL.Query()
			if r.URL.Path != expectedPath || q.Get("oldest") != "2.000001" || q.Get("ts") != root {
				t.Errorf("missing incremental boundary: %s", r.URL)
			}
			if call == 1 {
				fmt.Fprint(w, `{"ok":true,"messages":[],"response_metadata":{"next_cursor":"p2"}}`)
			} else {
				if q.Get("cursor") != "p2" {
					t.Errorf("missing next cursor: %s", r.URL)
				}
				fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"3.000001","text":"new"}]}`)
			}
		}))
		c := New()
		c.base = slack.URL
		ctx := context.Background()
		s := Session{token: "xoxp-fixture"}
		first, err := c.DeltaPage(ctx, s, "D1", root, "2.000001", "")
		if err != nil || first.Cursor != "p2" {
			t.Fatalf("delta: %+v %v", first, err)
		}
		second, err := c.DeltaPage(ctx, s, "D1", root, "2.000001", first.Cursor)
		slack.Close()
		if err != nil || second.Cursor != "" || len(second.Messages) != 1 {
			t.Fatalf("delta continuation: %+v %v", second, err)
		}
	}
}
