package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBrowserThreadProbesBeyondUnmarkedFullPage(t *testing.T) {
	c := New()
	calls := 0
	c.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/api/conversations.replies" {
			t.Fatal("unexpected endpoint")
		}
		q := r.URL.Query()
		var messages []Message
		switch q.Get("oldest") {
		case "":
			for i := 1; i <= threadLimit; i++ {
				messages = append(messages, Message{TS: fmt.Sprintf("%d.000001", i)})
			}
			messages[4], messages[len(messages)-1] = messages[len(messages)-1], messages[4]
		case "50.000001":
			messages = []Message{{TS: "51.000001"}}
		default:
			t.Fatal("unexpected page boundary")
		}
		raw, err := json.Marshal(map[string]any{"ok": true, "messages": messages})
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	ctx := context.Background()
	s := Session{token: "xoxc-fixture", cookie: "fixture"}
	first, err := c.Thread(ctx, s, "D123", "1.000001", "")
	if err != nil || first.Cursor != "ts:50.000001" || len(first.Messages) != 50 {
		t.Fatalf("truncated page not detected: %s, %v", first.Cursor, err)
	}
	next, err := c.Thread(ctx, s, "D123", "1.000001", first.Cursor)
	if err != nil || len(next.Messages) != 1 || next.Messages[0].TS != "51.000001" || next.Cursor != "" || calls != 2 {
		t.Fatalf("tail did not load: %v, %v", next, err)
	}
}
