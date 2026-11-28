package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const threadLimit = 50

var tsPattern = regexp.MustCompile(`^[0-9]{1,16}\.[0-9]{6}$`)
var ErrPostUncertain = errors.New("delivery is unknown; check Slack before sending again")

type MessagePage struct {
	Messages []Message `json:"messages"`
	Cursor   string    `json:"cursor"`
}

const timeCursorPrefix = "ts:"

func (c *Client) History(ctx context.Context, s Session, dm string) ([]Message, error) {
	page, err := c.HistoryPage(ctx, s, dm, "")
	return page.Messages, err
}

func (c *Client) HistoryPage(ctx context.Context, s Session, dm, cursor string) (MessagePage, error) {
	if !validConversationID(dm) {
		return MessagePage{}, errors.New("invalid Slack conversation ID")
	}
	q := url.Values{"channel": {dm}, "limit": {"30"}}
	return c.messagePage(ctx, s, "/api/conversations.history", q, cursor, "latest")
}

func (c *Client) Thread(ctx context.Context, s Session, dm, root, cursor string) (MessagePage, error) {
	if !validConversationID(dm) || !tsPattern.MatchString(root) {
		return MessagePage{}, errors.New("invalid Slack thread")
	}
	q := url.Values{"channel": {dm}, "ts": {root}, "limit": {fmt.Sprint(threadLimit)}}
	return c.messagePage(ctx, s, "/api/conversations.replies", q, cursor, "oldest")
}

// DeltaPage reads only messages strictly newer than an already displayed message.
func (c *Client) DeltaPage(ctx context.Context, s Session, id, root, oldest, cursor string) (MessagePage, error) {
	if !validConversationID(id) || !tsPattern.MatchString(oldest) || (root != "" && !tsPattern.MatchString(root)) {
		return MessagePage{}, errors.New("invalid Slack refresh boundary")
	}
	q := url.Values{"channel": {id}, "oldest": {oldest}, "limit": {"30"}}
	path, boundary := "/api/conversations.history", "latest"
	if root != "" {
		q.Set("ts", root)
		path, boundary = "/api/conversations.replies", "oldest"
	}
	return c.messagePage(ctx, s, path, q, cursor, boundary)
}

func (c *Client) messagePage(ctx context.Context, s Session, path string, q url.Values, cursor, boundary string) (MessagePage, error) {
	if !s.LoggedIn() {
		return MessagePage{}, errors.New("login first with :SlackBufWorkspace")
	}
	if len(cursor) > 2048 {
		return MessagePage{}, errors.New("invalid Slack message cursor")
	}
	if ts, ok := strings.CutPrefix(cursor, timeCursorPrefix); ok {
		if !tsPattern.MatchString(ts) {
			return MessagePage{}, errors.New("invalid Slack message boundary")
		}
		q.Set(boundary, ts)
	} else if cursor != "" {
		q.Set("cursor", cursor)
	}
	out, err := c.requestSession(ctx, http.MethodGet, path+"?"+q.Encode(), "", s)
	if err != nil {
		var api apiError
		if errors.As(err, &api) && api == "missing_scope" && !dmPattern.MatchString(q.Get("channel")) {
			return MessagePage{}, errors.New("add channels:history for public channels or groups:history for private channels, then run :SlackBufWorkspace")
		}
		return MessagePage{}, err
	}
	if out.Messages == nil {
		out.Messages = []Message{}
	}
	next := strings.TrimSpace(out.Metadata.NextCursor)
	// Some browser-session replies stop at the requested limit without
	// either pagination marker. Probe once beyond a full page; an empty
	// page ends the scan. OAuth follows Slack's documented markers.
	probeFullThread := s.BrowserSession() && path == "/api/conversations.replies" &&
		q.Get("limit") == fmt.Sprint(threadLimit) && len(out.Messages) >= threadLimit
	if next == "" && (out.HasMore || probeFullThread) {
		// A page may mix older and newer messages. Derive the continuation
		// from its actual boundary, not the final row in the response.
		var edge string
		for _, m := range out.Messages {
			if !tsPattern.MatchString(m.TS) {
				continue
			}
			if edge == "" || (boundary == "oldest" && tsBefore(edge, m.TS)) ||
				(boundary == "latest" && tsBefore(m.TS, edge)) {
				edge = m.TS
			}
		}
		if edge == "" {
			return MessagePage{}, errors.New("Slack reported an incomplete page without a usable boundary")
		}
		next = timeCursorPrefix + edge
	}
	if next != "" && (next == cursor || len(next) > 2048) {
		return MessagePage{}, errors.New("Slack did not advance the message cursor")
	}
	return MessagePage{Messages: out.Messages, Cursor: next}, nil
}

func tsBefore(a, b string) bool {
	return len(a) < len(b) || (len(a) == len(b) && a < b)
}

type Posted struct {
	TS   string `json:"ts"`
	User string `json:"user,omitempty"`
}

func (c *Client) Post(ctx context.Context, s Session, dm, root, text string) (string, error) {
	msg, err := c.PostMessage(ctx, s, dm, root, text)
	return msg.TS, err
}

func (c *Client) PostMessage(ctx context.Context, s Session, dm, root, text string) (Posted, error) {
	if !s.LoggedIn() {
		return Posted{}, errors.New("login first with :SlackBufWorkspace")
	}
	if !validConversationID(dm) || (root != "" && !tsPattern.MatchString(root)) {
		return Posted{}, errors.New("invalid Slack destination")
	}
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 4000 ||
		strings.ContainsAny(text, "\x00\r") {
		return Posted{}, errors.New("enter a message of 1–4000 characters")
	}
	b, err := json.Marshal(struct {
		Channel     string `json:"channel"`
		Thread      string `json:"thread_ts,omitempty"`
		Text        string `json:"text"`
		Markup      bool   `json:"mrkdwn"`
		UnfurlLinks bool   `json:"unfurl_links"`
		UnfurlMedia bool   `json:"unfurl_media"`
	}{Channel: dm, Thread: root, Text: text})
	if err != nil {
		return Posted{}, errors.New("could not encode Slack message")
	}
	var out result
	if s.cookie != "" {
		form := url.Values{"channel": {dm}, "text": {text}, "mrkdwn": {"false"}, "unfurl_links": {"false"}, "unfurl_media": {"false"}}
		if root != "" {
			form.Set("thread_ts", root)
		}
		out, err = c.requestSession(ctx, http.MethodPost, "/api/chat.postMessage", form.Encode(), s)
	} else {
		out, err = c.requestAuthenticated(ctx, http.MethodPost, "/api/chat.postMessage", string(b), s, "application/json")
	}
	if err != nil {
		var api apiError
		var limited rateLimited
		if errors.Is(err, ErrReauthorize) || errors.Is(err, errBrowserReauthorize) || errors.As(err, &limited) {
			return Posted{}, err
		}
		if errors.As(err, &api) {
			switch api {
			case "missing_scope":
				return Posted{}, errors.New("add the chat:write user scope in Slack app settings, then run :SlackBufWorkspace")
			case "not_in_channel", "channel_not_found", "thread_not_found", "is_archived", "no_text",
				"msg_too_long", "restricted_action", "not_authed", "rate_limited", "ratelimited",
				"cannot_reply_to_message", "invalid_arguments":
				return Posted{}, err
			}
		}
		return Posted{}, fmt.Errorf("%w (%v)", ErrPostUncertain, err)
	}
	if out.Channel != dm || !tsPattern.MatchString(out.TS) {
		return Posted{}, ErrPostUncertain
	}
	posted := Posted{TS: out.TS}
	if userPattern.MatchString(out.Posted.User) {
		posted.User = out.Posted.User
	}
	return posted, nil
}
