package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

func TestUnreadUsesSlackEvidence(t *testing.T) {
	for _, test := range []struct {
		input string
		want  bool
	}{
		{`{}`, false},
		{`{"unread_count_display":2}`, true},
		{`{"unread_count_display":0,"unread_count":5}`, false},
		{`{"unread_count":2}`, true},
		{`{"unread_count":0,"latest":"9.000001","last_read":"8.000001"}`, false},
		{`{"latest":{"ts":"9.000001","user":"UOTHER"},"last_read":"0000000000.000000"}`, true},
		{`{"latest":"1000000000.000000","last_read":"999999999.999999"}`, true},
		{`{"latest":"1000000000.000000","last_read":"01000000000.000000"}`, false},
		{`{"latest":"1000000000.000000","last_read":"1000000001.000000"}`, false},
		{`{"latest":{"ts":"9.000001","user":"USELF"},"last_read":"8.000001"}`, false},
		{`{"latest":"9.000001"}`, false},
		{`{"latest":"no_latest","last_read":"8.000001"}`, false},
	} {
		var item Conversation
		if err := json.Unmarshal([]byte(test.input), &item); err != nil {
			t.Fatal(err)
		}
		if got := item.hasUnread("USELF"); got != test.want {
			t.Errorf("%s: unread=%v want %v", test.input, got, test.want)
		}
	}
}

func TestJoinedCatalogStreamsUnreadWithoutExtraRequests(t *testing.T) {
	n := 0
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		switch r.URL.Path {
		case "/api/users.conversations":
			switch r.URL.Query().Get("types") {
			case "im":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"D1","is_im":true,"user":"U1","unread_count_display":1}]}`)
			case "public_channel":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C1","is_channel":true,"name":"joined","unread_count":2},{"id":"C2","is_channel":true,"name":"not-joined","is_member":false,"unread_count":3},{"id":"C3","is_channel":true,"name":"unknown"}]}`)
			case "private_channel":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"G1","is_group":true,"name":"private","is_member":true,"last_read":"1.000001","latest":{"ts":"2.000001","text":"not part of the catalog"}}]}`)
			default:
				t.Fatalf("unexpected catalog query %s", r.URL)
			}
		case "/api/users.list":
			fmt.Fprint(w, `{"ok":true,"members":[{"id":"U1","name":"direct"}]}`)
		default:
			t.Fatalf("must not probe or change read state: %s", r.URL)
		}
	})
	updates := make(map[string]bool)
	result, err := c.StreamConversations(context.Background(), fixtureSession, func(page ConversationList) {
		for _, item := range page.Items {
			updates[item.ID] = item.HasUnread
			if len(item.Latest) != 0 || item.LastRead != "" || item.Unread != nil || item.UnreadDisplay != nil {
				t.Fatalf("raw metadata crossed the catalog boundary: %+v", item)
			}
		}
	})
	if err != nil || n != 4 || len(result.Items) != 4 {
		t.Fatalf("wrong catalog / request count: %+v, %d, %v", result, n, err)
	}
	if !updates["D1"] || !updates["C1"] || !updates["G1"] || updates["C3"] {
		t.Fatalf("wrong unread indicators: %+v", updates)
	}
	if _, exists := updates["C2"]; exists {
		t.Fatal("explicit nonmember channel appeared")
	}
}
