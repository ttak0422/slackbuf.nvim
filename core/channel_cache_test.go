package core

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestCatalogSnapshotWarmsOnceAndReconcilesMembership(t *testing.T) {
	state := t.TempDir()
	ctx := context.Background()
	restart := func(team, user string) Session {
		s := fixtureSession
		s.Workspace.ID, s.Workspace.UserID = team, user
		s.EnableCatalogCache(state)
		return s
	}
	phase, requests := 0, 0
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/api/users.list" {
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"UPEER","real_name":"Peer"}]}`)
			return
		}
		if r.URL.Path != "/api/users.conversations" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		switch r.URL.Query().Get("types") {
		case "im":
			fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","is_im":true,"user":"UPEER","last_read":"1.000001"}]}`)
		case "public_channel":
			switch {
			case phase == 0 && r.URL.Query().Get("cursor") == "":
				fmt.Fprint(w, `{"ok":true,"channels":[
					{"id":"C1","name":"old","is_channel":true,"unread_count":2,"latest":{"ts":"2.000001","text":"DO_NOT_CACHE"}},
					{"id":"C0","name":"not-joined","is_channel":true,"is_member":false}
				],"response_metadata":{"next_cursor":"next"}}`)
			case phase == 0:
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C2","name":"left-later","is_channel":true}]}`)
			default:
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C1","name":"renamed","is_channel":true,"unread_count":3}]}`)
			}
		case "private_channel":
			if phase == 2 {
				fmt.Fprint(w, `{"ok":false,"error":"internal_error"}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"G1","name":"private","is_group":true}]}`)
			}
		}
	})
	initial := restart("TWORK", "USELF")
	fresh, err := c.SnapshotConversations(ctx, initial, func(ConversationList) {
		t.Fatal("cold start must not publish partial network pages")
	})
	if err != nil || len(fresh.Items) != 4 || requests != 5 {
		t.Fatalf("cold start: %+v, %v, %d requests", fresh, err, requests)
	}
	raw, err := os.ReadFile(initial.channelCache)
	if err != nil || string(raw) != `[{"id":"C1","name":"old","kind":"public_channel"},{"id":"C2","name":"left-later","kind":"public_channel"},{"id":"G1","name":"private","kind":"private_channel"}]` {
		t.Fatalf("unexpected on-disk metadata: %q; %v", raw, err)
	}
	if mode, err := os.Stat(initial.channelCache); err != nil || mode.Mode().Perm() != 0600 {
		t.Fatalf("channel metadata should be private: %v, %v", mode, err)
	}
	for _, other := range []Session{restart("TOTHER", "USELF"), restart("TWORK", "UOTHER")} {
		if len(other.cachedChannels()) != 0 {
			t.Fatal("cache crossed account or workspace")
		}
	}
	phase, requests = 1, 0
	warmed := restart("TWORK", "USELF")
	var snapshots int
	fresh, err = c.SnapshotConversations(ctx, warmed, func(list ConversationList) {
		snapshots++
		if requests != 0 || len(list.Items) != 4 {
			t.Fatalf("warm list must arrive in one pre-network snapshot: %+v after %d requests", list, requests)
		}
		for _, row := range list.Items {
			if row.HasUnread {
				t.Fatal("unread must not come from disk")
			}
		}
	})
	if err != nil || snapshots != 1 || requests != 4 || len(fresh.Items) != 3 ||
		fresh.Items[1].ID != "C1" || fresh.Items[1].Name != "renamed" || !fresh.Items[1].HasUnread {
		t.Fatalf("reconciling: %+v, %v, %d snapshots, %d requests", fresh, err, snapshots, requests)
	}
	phase = 2
	if _, err := c.SnapshotConversations(ctx, warmed, nil); err == nil {
		t.Fatal("incomplete refresh returned success")
	}
	raw, err = os.ReadFile(warmed.channelCache)
	if err != nil || strings.Contains(string(raw), "left-later") ||
		!strings.Contains(string(raw), "renamed") || !strings.Contains(string(raw), "G1") {
		t.Fatalf("failed refresh changed the last successful membership: %q; %v", raw, err)
	}
}
