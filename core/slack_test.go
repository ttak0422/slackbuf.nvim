package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

var fixtureSession = Session{token: "xoxc-fixture", cookie: "session-fixture"}

func fixtureClient(t *testing.T, serve http.HandlerFunc) *Client {
	t.Helper()
	c := New()
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "slack.com" || r.Header.Get("Authorization") != "Bearer "+fixtureSession.token ||
			r.Header.Get("Cookie") != "d="+fixtureSession.cookie {
			t.Fatalf("unexpected session request: %s", r.URL)
		}
		rec := httptest.NewRecorder()
		serve(rec, r)
		return rec.Result(), nil
	})
	return c
}

func TestRateLimitAndRedirect(t *testing.T) {
	var hitRedirect atomic.Bool
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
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
	})
	s := fixtureSession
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

func TestConversationSelectorData(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxc-fixture" {
			t.Error("missing user authorization")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/users.conversations":
			switch r.URL.Query().Get("types") {
			case "im":
				if r.URL.Query().Get("cursor") == "next" {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","user":"U1","is_im":true,"latest":{"ts":"1.000001"}},{"id":"D2","user":"U2","is_im":true,"is_open":false,"last_read":"2.000001"}]}`)
				} else {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","user":"U1","is_im":true,"latest":{"ts":"1.000001"}},{"id":"C1","is_im":false},{"id":"D9","user":"U9","is_im":true,"is_open":true,"latest":null},{"id":"D0","user":"U0","is_im":true}],"response_metadata":{"next_cursor":"next"}}`)
				}
			case "public_channel":
				if r.URL.Query().Get("cursor") == "public-next" {
					fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C1","name":"general","is_channel":true,"latest":{"ts":"1.000001","text":"must not cross the catalog RPC"}}]}`)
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
	})
	var batches []ConversationList
	list, err := c.StreamConversations(context.Background(), fixtureSession, func(delta ConversationList) {
		batches = append(batches, delta)
	})
	if len(batches) != 5 || batches[0].Items[0].ID != "D1" || batches[1].Items[0].ID != "D2" ||
		batches[2].Items[0].ID != "C1" || batches[4].Names["U1"] != "ドット" {
		t.Fatalf("incremental conversation updates: %+v", batches)
	}
	items := list.Items
	for _, item := range items {
		if len(item.Latest) != 0 || item.LastRead != "" || item.Unread != nil || item.UnreadDisplay != nil {
			t.Fatalf("exposed Slack activity metadata in catalog: %+v", item)
		}
	}
	if err != nil || len(items) != 5 || items[0].ID != "D1" || items[0].Name != "ドット" ||
		items[1].ID != "D2" || items[1].Name != "" || items[2].ID != "C1" || items[2].Name != "general" ||
		items[2].Kind != "public_channel" || items[3].ID != "G1" || items[4].ID != "C2" ||
		items[3].Kind != "private_channel" || items[4].Kind != "private_channel" || list.Names["U1"] != "ドット" {
		t.Fatalf("selector conversations: %v %+v", err, list)
	}
}

func TestDMThreadsAndExplicitPost(t *testing.T) {
	var posts atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxc-fixture" {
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
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("channel") != "D1" ||
				r.Form.Get("unfurl_links") != "false" || r.Form.Get("unfurl_media") != "false" || r.Form.Get("mrkdwn") != "false" {
				t.Error("wrong post request")
			}
			switch r.Form.Get("text") {
			case "返信\n二行目":
				if r.Form.Get("thread_ts") != "1.000001" {
					t.Error("reply lost its thread root")
				}
				fmt.Fprint(w, `{"ok":true,"channel":"D1","ts":"3.000001"}`)
			case "new":
				if r.Form.Has("thread_ts") {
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
	})
	s := fixtureSession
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
	if _, err := c.Post(ctx, s, "D1", "", "missing"); err == nil || !strings.Contains(err.Error(), "did not permit posting") || errors.Is(err, ErrPostUncertain) {
		t.Fatalf("missing scope must not be treated as an uncertain send: %v", err)
	}
	if _, err := c.Post(ctx, s, "D1", "", "uncertain"); !errors.Is(err, ErrPostUncertain) {
		t.Fatalf("HTTP error must be classified as uncertain: %v", err)
	}
	if _, err := c.Post(ctx, s, "U1", "", "invalid"); err == nil || posts.Load() != 4 {
		t.Fatal("invalid destination reached Slack or a post was retried")
	}
}

func TestHistoryPreservesThreadUnreadEvidence(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/conversations.history" {
			t.Errorf("unexpected request for unread evidence: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"3.000001","reply_count":2,"unread_count":1},{"ts":"2.000001","reply_count":2,"unread_count":0},{"ts":"1.000001","reply_count":2}]}`)
	})
	page, err := c.HistoryPage(context.Background(), fixtureSession, "D1", "")
	if err != nil || len(page.Messages) != 3 {
		t.Fatalf("history: %+v, %v", page, err)
	}
	a, b, missing := page.Messages[0].UnreadCount, page.Messages[1].UnreadCount, page.Messages[2].UnreadCount
	if a == nil || *a != 1 || b == nil || *b != 0 || missing != nil {
		t.Fatalf("history discarded unread evidence: %+v", page.Messages)
	}
}

func TestHistoryPageFallsBackToTimeBoundary(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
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
	})
	s := fixtureSession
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
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer xoxc-fixture" {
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
					if r.Method != "POST" || r.ParseForm() != nil ||
						r.Form.Get("channel") != id || r.Form.Get("thread_ts") != "1.000001" || r.Form.Get("text") != "reply" {
						t.Error("incorrect channel send target")
					}
					fmt.Fprintf(w, `{"ok":true,"channel":%q,"ts":"2.000001","message":{"user":"U123"}}`, id)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
			})
			ctx, s := context.Background(), fixtureSession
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
		c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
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
		})
		ctx := context.Background()
		s := fixtureSession
		first, err := c.DeltaPage(ctx, s, "D1", root, "2.000001", "")
		if err != nil || first.Cursor != "p2" {
			t.Fatalf("delta: %+v %v", first, err)
		}
		second, err := c.DeltaPage(ctx, s, "D1", root, "2.000001", first.Cursor)
		if err != nil || second.Cursor != "" || len(second.Messages) != 1 {
			t.Fatalf("delta continuation: %+v %v", second, err)
		}
	}
}
