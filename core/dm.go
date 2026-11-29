package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

func (s *Session) initDMActivity() {
	if s.dmActivity == nil {
		s.dmActivity = &sync.Map{}
	}
}

func (s Session) observeDM(id string) {
	if s.dmActivity != nil && dmPattern.MatchString(id) {
		s.dmActivity.Store(id, struct{}{})
	}
}

func messageTime(ts string) bool {
	return tsPattern.MatchString(ts) && strings.Trim(ts, "0.") != ""
}

func (s Session) activeDM(im Conversation) bool {
	if s.dmActivity != nil {
		if _, ok := s.dmActivity.Load(im.ID); ok {
			return true
		}
	}
	// Opening an empty DM can set is_open. Only message activity counts.
	if im.Unread > 0 || im.UnreadDisplay > 0 || messageTime(im.LastRead) {
		return true
	}
	var ts string
	if json.Unmarshal(im.Latest, &ts) == nil {
		return messageTime(ts)
	}
	var latest struct {
		TS string `json:"ts"`
	}
	return json.Unmarshal(im.Latest, &latest) == nil && messageTime(latest.TS)
}

func (m Member) label() string {
	for _, name := range []string{m.Profile.DisplayName, m.RealName, m.Name} {
		if strings.TrimSpace(name) != "" {
			return name
		}
	}
	return m.ID
}

// StreamPeople scans the public user directory only when opening the new-DM
// picker. It emits names (not full profiles) so the picker can filter locally.
func (c *Client) StreamPeople(ctx context.Context, s Session, emit func(ConversationList)) (ConversationList, error) {
	list := ConversationList{Items: []Conversation{}}
	seen := map[string]bool{}
	err := c.paginate(ctx, "/api/users.list", url.Values{"limit": {"200"}}, s, 500, true, func(out result) bool {
		start := len(list.Items)
		for _, member := range out.Members {
			if member.Deleted || member.ID == s.Workspace.UserID || !userPattern.MatchString(member.ID) || seen[member.ID] {
				continue
			}
			seen[member.ID] = true
			list.Items = append(list.Items, Conversation{ID: member.ID, User: member.ID, Name: member.label(), Handle: member.Name, Kind: "person"})
		}
		if emit != nil && len(list.Items) > start {
			emit(ConversationList{Items: list.Items[start:]})
		}
		return false
	})
	return list, err
}

// OpenDM resolves one selected recipient without posting a message.
func (c *Client) OpenDM(ctx context.Context, s Session, user string) (Conversation, error) {
	if !userPattern.MatchString(user) || user == s.Workspace.UserID {
		return Conversation{}, errors.New("invalid Slack DM recipient")
	}
	form := url.Values{"users": {user}}
	out, err := c.requestSession(ctx, http.MethodPost, "/api/conversations.open", form.Encode(), s)
	if err != nil {
		var api apiError
		if errors.As(err, &api) && api == "missing_scope" {
			return Conversation{}, errors.New("Slack did not permit opening a DM; check im:write and reconnect with :SlackBufWorkspace")
		}
		return Conversation{}, err
	}
	var im struct {
		ID   string `json:"id"`
		User string `json:"user"`
	}
	if json.Unmarshal(out.Channel, &im) != nil || !dmPattern.MatchString(im.ID) || (im.User != "" && im.User != user) {
		return Conversation{}, errors.New("Slack did not return a valid direct-message conversation")
	}
	return Conversation{ID: im.ID, User: user, Kind: "im", IsIM: true}, nil
}
