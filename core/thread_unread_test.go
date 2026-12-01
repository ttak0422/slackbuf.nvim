package core

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestSessionHistoryUsesBoundedThreadSnapshot(t *testing.T) {
	pages := 0
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/conversations.history":
			fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"6.000001","reply_count":4},{"ts":"5.000001","reply_count":2},{"ts":"4.000001","reply_count":3}]}`)
		case "/api/subscriptions.thread.getView":
			pages++
			if r.Method != http.MethodPost || r.ParseForm() != nil ||
				r.Form.Get("limit") != "100" || r.Form.Get("fetch_threads_state") != "true" || r.Form.Get("priority_mode") != "all" {
				t.Error("incorrect snapshot request")
			}
			switch pages {
			case 1:
				if r.Form.Get("current_ts") != "" {
					t.Error("expected first page")
				}
				fmt.Fprint(w, `{"ok":true,"has_more":true,"max_ts":"99.000000","threads":[
					{"root_msg":{"channel":"D1","ts":"6.000001","latest_reply":"9.000001"},"unread_replies":2},
					{"root_msg":{"channel":"D2","ts":"6.000001","latest_reply":"8.000001"},"unread_replies":7}]}`)
			case 2:
				if r.Form.Get("current_ts") != "8.000001" {
					t.Error("expected the latest reply of the last thread, not max_ts")
				}
				fmt.Fprint(w, `{"ok":true,"threads":[
					{"root_msg":{"channel":"D1","ts":"5.000001","latest_reply":"7.000001","last_read":"7.000000"}},
					{"root_msg":{"channel":"D1","ts":"4.000001","latest_reply":"6.000001"}}]}`)
			default:
				t.Error("should reuse the workspace snapshot")
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	})
	session := fixtureSession
	session.threadUnreads = &threadUnreadState{}
	ctx := context.Background()
	read := func(channel string) []Message {
		t.Helper()
		page, err := c.HistoryPage(ctx, session, channel, "")
		if err != nil || len(page.Messages) != 3 {
			t.Fatalf("expected usable history, got %+v, %v", page, err)
		}
		return page.Messages
	}
	first := read("D1")
	a, b := first[0].UnreadCount, first[1].UnreadCount
	if a == nil || *a != 2 || b == nil || *b != 1 || first[2].UnreadCount != nil {
		t.Fatalf("incorrect snapshot enrichment: %+v", first)
	}
	second := read("D2")
	if a := second[0].UnreadCount; a == nil || *a != 7 || second[1].UnreadCount != nil || pages != 2 {
		t.Fatalf("snapshot was not shared correctly across the workspace: %+v; pages=%d", second, pages)
	}
}

func TestThreadSnapshotFailureLeavesHistoryUsableAndBacksOff(t *testing.T) {
	calls := 0
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/conversations.history":
			fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"6.000001","reply_count":4}]}`)
		case "/api/subscriptions.thread.getView":
			calls++
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
		}
	})
	session := fixtureSession
	session.threadUnreads = &threadUnreadState{}
	for range 2 {
		p, err := c.HistoryPage(context.Background(), session, "D1", "")
		if err != nil || len(p.Messages) != 1 || p.Messages[0].UnreadCount != nil {
			t.Fatalf("expected ordinary history without unread evidence, got %+v, %v", p, err)
		}
	}
	if calls != 1 || time.Until(session.threadUnreads.next) < 119*time.Second {
		t.Fatalf("did not back off: calls=%d", calls)
	}
	oauth := session
	oauth.oauth = &oauthSession{}
	oauth.threadUnreads = &threadUnreadState{}
	count := 2
	messages := []Message{{TS: "6.000001", Replies: &count}}
	c.enrichThreadUnreads(context.Background(), oauth, "D1", messages)
	if calls != 1 || !oauth.threadUnreads.next.IsZero() || messages[0].UnreadCount != nil {
		t.Fatal("OAuth must not query or update the session-only snapshot")
	}
}
