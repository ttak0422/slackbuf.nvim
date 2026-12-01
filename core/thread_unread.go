package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	threadUnreadTTL      = 30 * time.Second
	threadUnreadDeadline = 2 * time.Second
	threadUnreadMaxPages = 4
)

type threadKey struct{ channel, root string }

// Created only for a verified browser session. No disk cache or message bodies.
type threadUnreadState struct {
	mu      sync.Mutex
	next    time.Time
	pending chan struct{}
	counts  map[threadKey]int
}

type threadUnreadEntry struct {
	Root struct {
		Channel     string `json:"channel"`
		TS          string `json:"ts"`
		ThreadTS    string `json:"thread_ts"`
		LatestReply string `json:"latest_reply"`
		LastRead    string `json:"last_read"`
	} `json:"root_msg"`
	Unread *int `json:"unread_replies"`
}

func (e threadUnreadEntry) count() (int, bool) {
	if e.Unread != nil && *e.Unread >= 0 {
		return *e.Unread, true
	}
	latest, read := e.Root.LatestReply, e.Root.LastRead
	if !messageTime(latest) || !tsPattern.MatchString(read) {
		return 0, false
	}
	if tsBefore(strings.TrimLeft(read, "0"), strings.TrimLeft(latest, "0")) {
		return 1, true // Only the existence of unread replies is known.
	}
	return 0, true
}

func (c *Client) enrichThreadUnreads(ctx context.Context, s Session, channel string, messages []Message) {
	if s.oauth != nil || !s.BrowserSession() || s.threadUnreads == nil {
		return
	}
	isRoot := func(m Message) bool {
		return positiveCount(m.Replies) && messageTime(m.TS) && (m.ThreadTS == "" || m.ThreadTS == m.TS)
	}
	for _, m := range messages {
		if isRoot(m) {
			counts := c.threadUnreadSnapshot(ctx, s)
			for i := range messages {
				m := &messages[i]
				if count, ok := counts[threadKey{channel, m.TS}]; ok && m.UnreadCount == nil && isRoot(*m) {
					m.UnreadCount = &count
				}
			}
			return
		}
	}
}

func (c *Client) threadUnreadSnapshot(ctx context.Context, s Session) map[threadKey]int {
	state := s.threadUnreads
	state.mu.Lock()
	if pending := state.pending; pending != nil {
		state.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-pending:
		}
		state.mu.Lock()
		counts := state.counts
		state.mu.Unlock()
		return counts
	}
	if time.Now().Before(state.next) {
		counts := state.counts
		state.mu.Unlock()
		return counts
	}
	done := make(chan struct{})
	state.pending = done
	state.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, threadUnreadDeadline)
	defer cancel()
	counts, pause := c.fetchThreadUnreads(ctx, s)
	state.mu.Lock()
	state.counts, state.next, state.pending = counts, time.Now().Add(pause), nil
	close(done)
	state.mu.Unlock()
	return counts
}

func (c *Client) fetchThreadUnreads(ctx context.Context, s Session) (map[threadKey]int, time.Duration) {
	counts := make(map[threadKey]int)
	cursor := ""
	for range threadUnreadMaxPages {
		q := url.Values{"limit": {"100"}, "fetch_threads_state": {"true"}, "priority_mode": {"all"}}
		if cursor != "" {
			q.Set("current_ts", cursor)
		}
		// Read-only method; retain the existing bounded, same-origin session transport.
		out, err := c.requestSession(ctx, http.MethodPost, "/api/subscriptions.thread.getView", q.Encode(), s)
		if err != nil {
			var limited rateLimited
			if errors.As(err, &limited) {
				return counts, max(time.Minute, limited.after)
			}
			return counts, threadUnreadTTL
		}
		var entries []json.RawMessage
		if json.Unmarshal(out.Threads, &entries) != nil {
			break
		}
		next := ""
		for _, raw := range entries {
			var entry threadUnreadEntry
			if json.Unmarshal(raw, &entry) != nil {
				continue
			}
			root := entry.Root
			ts := root.TS
			if ts == "" {
				ts = root.ThreadTS
			}
			next = root.LatestReply
			if next == "" {
				next = ts
			}
			if count, ok := entry.count(); ok && validConversationID(root.Channel) &&
				messageTime(ts) && (root.ThreadTS == "" || root.ThreadTS == ts) {
				key := threadKey{root.Channel, ts}
				if _, seen := counts[key]; !seen {
					counts[key] = count
				}
			}
		}
		// Slack's server-clock watermark is not the pagination cursor.
		if !out.HasMore || !messageTime(next) || (cursor != "" && !tsBefore(next, cursor)) {
			break
		}
		cursor = next
	}
	return counts, threadUnreadTTL
}
