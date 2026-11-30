package core

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDMCacheRestoresVerifiedMetadataBeforeSlackAndReconciles(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	connect := func(team, user string) Session {
		s := fixtureSession
		s.Workspace.ID, s.Workspace.UserID = team, user
		s.EnableDMCache(root)
		return s
	}
	phase, hits := 0, 0
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/api/users.conversations":
			if r.URL.Query().Get("types") != "im" {
				fmt.Fprint(w, `{"ok":true,"channels":[]}`)
			} else if phase == 0 {
				fmt.Fprint(w, `{"ok":true,"channels":[
					{"id":"D1","is_im":true,"user":"UPEER","unread_count":2,"latest":{"ts":"2.000001","text":"SECRET_BODY"}},
					{"id":"D2","is_im":true,"user":"UOLD","last_read":"2.000001"},
					{"id":"D3","is_im":true,"user":"UEMPTY","is_open":true}
				]}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"channels":[
					{"id":"D1","is_im":true,"user":"UPEER"},
					{"id":"D3","is_im":true,"user":"UEMPTY","is_open":true}
				]}`)
			}
		case "/api/users.list":
			if phase == 0 {
				fmt.Fprint(w, `{"ok":true,"members":[{"id":"UPEER","real_name":"Peer"}]}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"members":[]}`)
			}
		default:
			t.Fatalf("catalog must not fetch individual DMs: %s", r.URL)
		}
	})

	initial := connect("TWORK", "USELF")
	all, err := c.StreamAllConversations(ctx, initial, nil)
	if err != nil || len(all.Items) != 3 {
		t.Fatalf("first sync: %+v, %v", all, err)
	}
	path := filepath.Join(root, "dm", "TWORK", "USELF", "D1")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"user":"UPEER","name":"Peer"}` || strings.Contains(string(data), "SECRET_BODY") {
		t.Fatalf("unexpected cache contents: %q, %v", data, err)
	}
	if file, err := os.Stat(path); err != nil || file.Mode().Perm() != 0600 {
		t.Fatalf("cache not private: %v, %v", file, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "D3")); !os.IsNotExist(err) {
		t.Fatalf("explicit recovery must not save an empty DM: %v", err)
	}

	phase, hits = 1, 0
	restarted := connect("TWORK", "USELF")
	var first []Conversation
	final, err := c.StreamConversations(ctx, restarted, func(delta ConversationList) {
		if hits == 0 {
			first = append(first, delta.Items...)
		}
	})
	if len(first) != 2 || first[0].Name != "Peer" || first[0].HasUnread {
		t.Fatalf("expected cached rows before HTTP, without unread: %+v", first)
	}
	if err != nil || len(final.Items) != 1 || final.Items[0].ID != "D1" ||
		final.Items[0].Name != "Peer" || final.Items[0].HasUnread || hits != 4 {
		t.Fatalf("fresh catalog: %+v, %v; %d requests", final, err, hits)
	}
	for _, other := range []Session{connect("TOTHER", "USELF"), connect("TWORK", "UOTHER")} {
		if got := other.cachedDMs(nil); len(got) != 0 || other.activeDM(Conversation{ID: "D1"}) {
			t.Fatalf("cache crossed authenticated identities: %+v", got)
		}
	}
}

func TestDMCacheRemembersMessageObservationWithoutPeer(t *testing.T) {
	root := t.TempDir()
	s := fixtureSession
	s.Workspace.ID, s.Workspace.UserID = "TWORK", "USELF"
	restarted := s
	s.EnableDMCache(root)
	s.observeDM("D4")
	s.observeDM("../D5")
	restarted.EnableDMCache(root)
	restarted.cachedDMs(func(ConversationList) {
		t.Fatal("do not emit a row without a verified peer")
	})
	if !restarted.activeDM(Conversation{ID: "D4"}) || restarted.activeDM(Conversation{ID: "D5"}) {
		t.Fatal("did not restore valid observation only")
	}
}
