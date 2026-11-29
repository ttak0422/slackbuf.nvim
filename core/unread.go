package core

import (
	"encoding/json"
	"strings"
)

func positiveCount(count *int) bool {
	return count != nil && *count > 0
}

func (item Conversation) latestMessage() (ts, user string) {
	if json.Unmarshal(item.Latest, &ts) == nil {
		return ts, ""
	}
	var latest struct {
		TS   string `json:"ts"`
		User string `json:"user"`
	}
	if json.Unmarshal(item.Latest, &latest) != nil {
		return "", ""
	}
	return latest.TS, latest.User
}

func (item Conversation) hasUnread(self string) bool {
	// Slack's display count excludes messages such as join/leave notices.
	if item.UnreadDisplay != nil && *item.UnreadDisplay >= 0 {
		return positiveCount(item.UnreadDisplay)
	}
	if item.Unread != nil && *item.Unread >= 0 {
		return positiveCount(item.Unread)
	}
	latest, author := item.latestMessage()
	if !messageTime(latest) || !tsPattern.MatchString(item.LastRead) || (author != "" && author == self) {
		return false
	}
	// A zero-padded zero is a valid existing marker but not a message.
	return tsBefore(strings.TrimLeft(item.LastRead, "0"), strings.TrimLeft(latest, "0"))
}
