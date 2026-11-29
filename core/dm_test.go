package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestActiveDMRequiresActivity(t *testing.T) {
	s := fixtureSession
	s.initDMActivity()
	for _, test := range []struct {
		fields string
		want   bool
	}{
		{`"is_open":true, "latest":null, "last_read":"0.000000"`, false},
		{`"is_open":true`, false},
		{`"is_open":false, "latest":{"ts":"7.000001","text":"do not include in picker"}`, true},
		{`"latest":"3.000001"`, true},
		{`"latest":"0.000000", "last_read":"0000000000.000000"`, false},
		{`"last_read":"5.000001"`, true},
		{`"unread_count_display":1`, true},
	} {
		var im Conversation
		if err := json.Unmarshal([]byte(`{"id":"D1",`+test.fields+`}`), &im); err != nil {
			t.Fatal(err)
		}
		if got := s.activeDM(im); got != test.want {
			t.Errorf("activity for %s = %v; want %v", test.fields, got, test.want)
		}
	}
	s.observeDM("D1")
	if !s.activeDM(Conversation{ID: "D1"}) {
		t.Fatal("history observed on one call must count for this login")
	}
	other := fixtureSession
	other.initDMActivity()
	if other.activeDM(Conversation{ID: "D1"}) {
		t.Fatal("DM activity crossed sessions")
	}
}

func TestNewDMDirectoryPaginatesAndOpensOnlySelectedUser(t *testing.T) {
	s := fixtureSession
	s.Workspace.UserID = "USELF"
	var pages, opens int
	var emitted int
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users.list":
			if r.Method != http.MethodGet || r.URL.Query().Get("limit") != "200" {
				t.Fatalf("wrong directory request: %s %s", r.Method, r.URL)
			}
			pages++
			if cursor := r.URL.Query().Get("cursor"); cursor != "" && cursor != fmt.Sprint(pages-1) {
				t.Fatalf("wrong cursor %q", cursor)
			}
			// Past the old 40-page boundary; pages may be sparse.
			out := result{OK: true}
			if pages <= 40 {
				out.Metadata.NextCursor = fmt.Sprint(pages)
			}
			if pages == 1 {
				out.Members = []Member{{ID: "USELF"}, {ID: "UDEAD", Deleted: true}, {ID: "UONE", Name: "one"}}
			} else if pages == 41 {
				out.Members = []Member{{ID: "UONE"}, {ID: "ULAST", Name: "last", RealName: "最後の人"}}
			}
			if err := json.NewEncoder(w).Encode(out); err != nil {
				t.Fatal(err)
			}
		case "/api/conversations.open":
			opens++
			if err := r.ParseForm(); err != nil || r.Method != http.MethodPost || r.Form.Get("users") != "ULAST" {
				t.Fatalf("wrong selected recipient: %v %v", r.Form, err)
			}
			fmt.Fprint(w, `{"ok":true,"channel":{"id":"D42","user":"ULAST"}}`)
		default:
			t.Fatalf("unexpected request (must not post or inspect conversations): %s", r.URL)
		}
	})
	list, err := c.StreamPeople(context.Background(), s, func(delta ConversationList) {
		emitted += len(delta.Items)
	})
	if err != nil || pages != 41 || emitted != 2 || opens != 0 || len(list.Items) != 2 ||
		list.Items[1].Name != "最後の人" || list.Items[1].Handle != "last" {
		t.Fatalf("directory result: %+v; pages=%d, emitted=%d, opens=%d, error=%v", list, pages, emitted, opens, err)
	}
	for _, invalid := range []string{"USELF", "UONE,ULAST", "D42"} {
		if _, err := c.OpenDM(context.Background(), s, invalid); err == nil {
			t.Fatalf("invalid recipient accepted: %s", invalid)
		}
	}
	dm, err := c.OpenDM(context.Background(), s, "ULAST")
	if err != nil || opens != 1 || dm.ID != "D42" || dm.User != "ULAST" || dm.Kind != "im" || s.activeDM(dm) {
		t.Fatalf("opening a DM must not mark the empty conversation active: %+v %v", dm, err)
	}
}

func TestOpenDMRejectsMismatchedResponseAndExplainsScope(t *testing.T) {
	for _, response := range []string{
		`{"ok":true,"channel":{"id":"D42","user":"UWRONG"}}`,
		`{"ok":true,"channel":{"id":"C42"}}`,
		`{"ok":false,"error":"missing_scope"}`,
	} {
		c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, response) })
		_, err := c.OpenDM(context.Background(), fixtureSession, "U1")
		if err == nil || (strings.Contains(response, "missing_scope") && !strings.Contains(err.Error(), "im:write")) {
			t.Fatalf("unsafe response handling: %s: %v", response, err)
		}
	}
}

func TestHistoryAndPostMarkDMActivityOnlyAfterSuccess(t *testing.T) {
	s := fixtureSession
	s.initDMActivity()
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/conversations.history":
			if r.URL.Query().Get("channel") == "D1" {
				fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"1.000001","text":"already sent"}]}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"messages":[]}`)
			}
		case "/api/chat.postMessage":
			fmt.Fprint(w, `{"ok":true,"channel":"D3","ts":"2.000001"}`)
		default:
			t.Fatalf("unexpected request: %s", r.URL)
		}
	})
	ctx := context.Background()
	for _, id := range []string{"D1", "D2"} {
		if _, err := c.History(ctx, s, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.PostMessage(ctx, s, "D3", "", "test"); err != nil {
		t.Fatal(err)
	}
	if !s.activeDM(Conversation{ID: "D1"}) || s.activeDM(Conversation{ID: "D2"}) || !s.activeDM(Conversation{ID: "D3"}) {
		t.Fatal("observed activity must reflect actual history and delivery")
	}
}

func TestDirectoryRateLimitRetriesTheSamePage(t *testing.T) {
	var hits int
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch hits {
		case 1:
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"U1"}],"response_metadata":{"next_cursor":"more"}}`)
		case 2:
			if r.URL.Query().Get("cursor") != "more" {
				t.Fatalf("wrong cursor: %s", r.URL)
			}
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			if r.URL.Query().Get("cursor") != "more" {
				t.Fatalf("retry lost cursor: %s", r.URL)
			}
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"U2"}]}`)
		default:
			t.Fatalf("unexpected retry: %s", r.URL)
		}
	})
	list, err := c.StreamPeople(context.Background(), fixtureSession, nil)
	if err != nil || hits != 3 || len(list.Items) != 2 {
		t.Fatalf("directory did not resume: %+v, %v, %d requests", list, err, hits)
	}
}

func TestExistingExternalDMCanBeOpenedWithoutDirectoryOrActivity(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users.conversations":
			if r.URL.Query().Get("types") == "im" {
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"DEXTERNAL","is_im":true,"user":"UEXTERNAL"}]}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"channels":[]}`)
			}
		case "/api/users.list":
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"ULOCAL","real_name":"Local user"}]}`)
		default:
			t.Fatalf("must not probe individual DMs or profiles: %s", r.URL)
		}
	})
	ctx := context.Background()
	regular, err := c.Conversations(ctx, fixtureSession)
	if err != nil || len(regular.Items) != 0 {
		t.Fatalf("normal list leaked an unverified DM: %+v, %v", regular, err)
	}
	people, err := c.StreamPeople(ctx, fixtureSession, nil)
	if err != nil || len(people.Items) != 1 || people.Items[0].ID != "ULOCAL" {
		t.Fatalf("external user should not be present in the directory fixture: %+v, %v", people, err)
	}
	all, err := c.StreamAllConversations(ctx, fixtureSession, nil)
	if err != nil || len(all.Items) != 1 || all.Items[0].ID != "DEXTERNAL" || all.Items[0].User != "UEXTERNAL" {
		t.Fatalf("missing existing external DM in explicit fallback: %+v, %v", all, err)
	}
}
