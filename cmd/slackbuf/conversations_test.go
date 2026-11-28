package main

import (
	"context"
	"testing"
)

func TestCancelConversationRequestByID(t *testing.T) {
	first, cancelFirst := context.WithCancel(context.Background())
	second, cancelSecond := context.WithCancel(context.Background())
	defer cancelFirst()
	defer cancelSecond()

	a := &adapter{lists: map[int]*listRequest{
		1: {cancel: cancelFirst},
		2: {cancel: cancelSecond},
	}}
	if _, err := a.cancelConversations(context.Background(), nil, []any{1}); err != nil {
		t.Fatal(err)
	}
	if first.Err() != context.Canceled || a.lists[1] != nil {
		t.Fatal("the requested listing was not canceled")
	}
	if second.Err() != nil || a.lists[2] == nil {
		t.Fatal("canceling a listing affected another window")
	}
	a.reset()
	if second.Err() != context.Canceled || len(a.lists) != 0 {
		t.Fatal("session reset did not cancel the remaining listing")
	}
}
