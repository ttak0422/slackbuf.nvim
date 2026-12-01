package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var teamPattern = regexp.MustCompile(`^T[A-Z0-9]+$`)
var userPattern = regexp.MustCompile(`^[UW][A-Z0-9]+$`)
var dmPattern = regexp.MustCompile(`^D[A-Z0-9]+$`)
var channelPattern = regexp.MustCompile(`^[CG][A-Z0-9]+$`)

func validConversationID(id string) bool {
	return dmPattern.MatchString(id) || channelPattern.MatchString(id)
}

var errorPattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

type Client struct {
	http   *http.Client
	images *http.Client
	base   string
}

type Session struct {
	token         string
	cookie        string
	oauth         *oauthSession
	dmActivity    *sync.Map
	dmCache       string
	channelCache  string
	threadUnreads *threadUnreadState
	Workspace     Workspace
}

type Workspace struct {
	UserID string `json:"user_id,omitempty"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

type Conversation struct {
	ID            string          `json:"id"`
	User          string          `json:"user,omitempty"`
	Name          string          `json:"name,omitempty"`
	Handle        string          `json:"handle,omitempty"`
	Kind          string          `json:"kind"`
	IsIM          bool            `json:"is_im,omitempty"`
	IsOpen        *bool           `json:"is_open,omitempty"`
	Latest        json.RawMessage `json:"latest,omitempty"`
	LastRead      string          `json:"last_read,omitempty"`
	Unread        *int            `json:"unread_count,omitempty"`
	UnreadDisplay *int            `json:"unread_count_display,omitempty"`
	IsMember      *bool           `json:"is_member,omitempty"`
	HasUnread     bool            `json:"has_unread,omitempty"`
	IsMPIM        bool            `json:"is_mpim,omitempty"`
	IsChannel     bool            `json:"is_channel,omitempty"`
	IsGroup       bool            `json:"is_group,omitempty"`
	IsPrivate     bool            `json:"is_private,omitempty"`
	IsArchived    bool            `json:"is_archived,omitempty"`
}

type ConversationList struct {
	Items []Conversation    `json:"items"`
	Names map[string]string `json:"names,omitempty"`
}

type Member struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
	Deleted  bool   `json:"deleted"`
	Profile  struct {
		DisplayName string `json:"display_name"`
		Image48     string `json:"image_48"`
	} `json:"profile"`
}

type Reaction struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type Message struct {
	Files       []SharedFile `json:"files,omitempty"`
	BotID       string       `json:"bot_id,omitempty"`
	Username    string       `json:"username,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`
	User        string       `json:"user"`
	Text        string       `json:"text"`
	TS          string       `json:"ts"`
	ThreadTS    string       `json:"thread_ts,omitempty"`
	Replies     *int         `json:"reply_count,omitempty"`
	LatestReply string       `json:"latest_reply,omitempty"`
	UnreadCount *int         `json:"unread_count,omitempty"`
}

type result struct {
	UploadURL string          `json:"upload_url"`
	FileID    string          `json:"file_id"`
	Files     []SharedFile    `json:"files"`
	HasMore   bool            `json:"has_more"`
	OK        bool            `json:"ok"`
	Error     string          `json:"error"`
	Team      Workspace       `json:"team"`
	AuthUser  string          `json:"user_id"`
	Threads   json.RawMessage `json:"threads"`
	Messages  []Message       `json:"messages"`
	Channel   json.RawMessage `json:"channel"`
	TS        string          `json:"ts"`
	Posted    Posted          `json:"message"`
	Channels  []Conversation  `json:"channels"`
	Members   []Member        `json:"members"`
	Member    Member          `json:"user"`
	Bot       struct {
		ID    string `json:"id"`
		Icons struct {
			Image48 string `json:"image_48"`
		} `json:"icons"`
	} `json:"bot"`
	Metadata struct {
		NextCursor string `json:"next_cursor"`
	} `json:"response_metadata"`
}

func New() *Client {
	return &Client{
		base:   "https://slack.com",
		images: avatarClient(),
		http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (s Session) LoggedIn() bool { return s.oauth != nil || (s.token != "" && s.cookie != "") }

// Conversations lists conversations the authorized user has joined.
func (c *Client) Conversations(ctx context.Context, s Session) (ConversationList, error) {
	return c.StreamConversations(ctx, s, nil)
}

// StreamConversations emits page deltas before returning the complete snapshot.
func (c *Client) StreamConversations(ctx context.Context, s Session, emit func(ConversationList)) (ConversationList, error) {
	return c.streamConversations(ctx, s, emit, false, false)
}

// SnapshotConversations emits at most one cached catalog, before any network
// requests. The next update is the exact, complete result from Slack.
func (c *Client) SnapshotConversations(ctx context.Context, s Session, emitCached func(ConversationList)) (ConversationList, error) {
	return c.streamConversations(ctx, s, emitCached, false, true)
}

// StreamAllConversations provides an explicit recovery path for known DMs
// when Slack's directory or conversation activity metadata is incomplete.
func (c *Client) StreamAllConversations(ctx context.Context, s Session, emit func(ConversationList)) (ConversationList, error) {
	return c.streamConversations(ctx, s, emit, true, false)
}

func (c *Client) streamConversations(ctx context.Context, s Session, emit func(ConversationList), includeUnverified, snapshot bool) (ConversationList, error) {
	if !s.LoggedIn() {
		return ConversationList{}, errors.New("login first with :SlackBufWorkspace")
	}
	list := ConversationList{Items: []Conversation{}}
	seen, needed := map[string]bool{}, map[string]bool{}
	hasChannels := false
	var cached map[string]dmCacheRow
	if snapshot {
		cached = s.cachedDMs(nil)
		if emit != nil {
			items := s.cachedChannels()
			for id, row := range cached {
				items = append(items, Conversation{ID: id, User: row.User, Name: row.Name, Kind: "im", IsIM: true})
			}
			if len(items) > 0 {
				emit(ConversationList{Items: items})
			}
		}
		emit = nil
	} else {
		cached = s.cachedDMs(emit)
	}
	for _, category := range []string{"im", "public_channel", "private_channel"} {
		q := url.Values{"types": {category}, "limit": {"200"}}
		err := c.pages(ctx, "/api/users.conversations", q, s, func(out result) bool {
			start := len(list.Items)
			for _, item := range out.Channels {
				if item.IsMPIM || item.IsArchived || seen[item.ID] {
					continue
				}
				// users.conversations already scopes the list to membership.
				// It usually omits is_member, but never include an explicit nonmember.
				if category != "im" && item.IsMember != nil && !*item.IsMember {
					continue
				}
				switch category {
				case "im":
					if !item.IsIM || !dmPattern.MatchString(item.ID) || (!includeUnverified && !s.activeDM(item)) {
						continue
					}
					if s.activeDM(item) {
						s.observeDM(item.ID)
					}
					item.Name = ""
					if previous := cached[item.ID]; previous.User == item.User {
						item.Name = previous.Name
					}
					if userPattern.MatchString(item.User) {
						needed[item.User] = true
					}
				case "public_channel":
					if item.IsIM || !item.IsChannel || item.IsPrivate || !strings.HasPrefix(item.ID, "C") || !channelPattern.MatchString(item.ID) {
						continue
					}
				case "private_channel":
					if item.IsIM || (!item.IsPrivate && !item.IsGroup) || !channelPattern.MatchString(item.ID) {
						continue
					}
				}
				item.HasUnread = item.hasUnread(s.Workspace.UserID)
				// Expose only the indicator, not Slack's message body or read cursor.
				item.Latest, item.LastRead, item.Unread, item.UnreadDisplay, item.IsMember = nil, "", nil, nil, nil
				hasChannels = hasChannels || category != "im"
				item.Kind = category
				seen[item.ID] = true
				list.Items = append(list.Items, item)
			}
			if emit != nil && len(list.Items) > start {
				emit(ConversationList{Items: list.Items[start:]})
			}
			return false
		})
		if err != nil {
			return ConversationList{}, err
		}
	}
	s.saveChannels(list.Items)
	names := map[string]string{}
	if len(needed) > 0 || hasChannels {
		// Bound the optional directory work so it cannot consume the entire
		// selector timeout. Keep names in memory for messages and mentions.
		nameCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		pages := 0
		_ = c.pages(nameCtx, "/api/users.list", url.Values{"limit": {"200"}}, s, func(out result) bool {
			pages++
			pageNames := map[string]string{}
			for _, member := range out.Members {
				if !userPattern.MatchString(member.ID) || (!hasChannels && !needed[member.ID]) {
					continue
				}
				name := member.label()
				names[member.ID] = name
				pageNames[member.ID] = name
				delete(needed, member.ID)
			}
			if emit != nil && len(pageNames) > 0 {
				emit(ConversationList{Names: pageNames})
			}
			return len(needed) == 0 && (!hasChannels || pages >= 2)
		})
	}
	for i := range list.Items {
		item := &list.Items[i]
		if item.Kind == "im" {
			if name := names[item.User]; name != "" {
				item.Name = name
			}
			if s.activeDM(*item) {
				s.saveDM(*item)
			}
		}
	}
	list.Names = names
	return list, nil
}

func (c *Client) pages(ctx context.Context, path string, q url.Values, session Session, consume func(result) bool) error {
	return c.paginate(ctx, path, q, session, 40, false, consume)
}

func (c *Client) paginate(ctx context.Context, path string, q url.Values, session Session, maxPages int, waitOnLimit bool, consume func(result) bool) error {
	seen := map[string]bool{}
	for range maxPages {
		out, err := c.requestSession(ctx, http.MethodGet, path+"?"+q.Encode(), "", session)
		if waitOnLimit {
			for {
				var limited rateLimited
				if !errors.As(err, &limited) || !limited.retry {
					break
				}
				timer := time.NewTimer(max(limited.after, 250*time.Millisecond))
				select {
				case <-ctx.Done():
					timer.Stop()
					return err
				case <-timer.C:
				}
				out, err = c.requestSession(ctx, http.MethodGet, path+"?"+q.Encode(), "", session)
			}
		}
		if err != nil {
			return err
		}
		cursor := strings.TrimSpace(out.Metadata.NextCursor)
		if consume(out) || cursor == "" {
			return nil
		}
		if seen[cursor] {
			return errors.New("Slack returned a repeated pagination cursor")
		}
		seen[cursor] = true
		q.Set("cursor", cursor)
	}
	return errors.New("Slack returned too many pages")
}

type rateLimited struct {
	after time.Duration
	retry bool
}

func (e rateLimited) Error() string {
	if e.retry {
		return fmt.Sprintf("Slack rate limited; retry after %s", e.after)
	}
	return "Slack rate limited; retry later"
}

func (c *Client) requestSession(ctx context.Context, method, path, body string, s Session) (result, error) {
	return c.requestAuthenticated(ctx, method, path, body, s, "application/x-www-form-urlencoded")
}

func (c *Client) requestAuthenticated(ctx context.Context, method, path, body string, s Session, contentType string) (result, error) {
	var out result
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(body))
	if err != nil {
		return out, errors.New("could not form Slack request")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", contentType)
	}
	if !s.LoggedIn() {
		return out, errors.New("login first with :SlackBufWorkspace")
	}
	if !slackAPI(req.URL) {
		return out, errors.New("refusing to send Slack credentials outside Slack")
	}
	token := s.token
	if s.oauth != nil {
		token, err = c.oauthBearer(ctx, s)
		if err != nil {
			return out, err
		}
	} else {
		req.AddCookie(&http.Cookie{Name: "d", Value: s.cookie})
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http.Do(req)
	if err != nil {
		return out, errors.New("Slack request failed or timed out")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		if wait, err := time.ParseDuration(res.Header.Get("Retry-After") + "s"); err == nil && wait >= 0 {
			return out, rateLimited{after: wait, retry: true}
		}
		return out, rateLimited{}
	}
	if res.StatusCode != 200 {
		return out, fmt.Errorf("Slack HTTP %d", res.StatusCode)
	}
	const maxBytes = 2 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil || len(b) > maxBytes {
		return result{}, errors.New("Slack returned an incomplete or invalid response")
	}
	if req.URL.Path == "/api/auth.test" {
		var auth struct {
			OK     bool   `json:"ok"`
			Error  string `json:"error"`
			Team   string `json:"team"`
			TeamID string `json:"team_id"`
			UserID string `json:"user_id"`
			BotID  string `json:"bot_id"`
		}
		if json.Unmarshal(b, &auth) != nil {
			return result{}, errors.New("Slack returned an invalid session check")
		}
		out.OK, out.Error = auth.OK, auth.Error
		out.Team = Workspace{ID: auth.TeamID, Name: auth.Team}
		if auth.BotID == "" {
			out.AuthUser = auth.UserID
		}
	} else if json.Unmarshal(b, &out) != nil {
		return result{}, errors.New("Slack returned an incomplete or invalid response")
	}
	if !out.OK {
		if !errorPattern.MatchString(out.Error) {
			return result{}, errors.New("Slack rejected the request")
		}
		switch out.Error {
		case "invalid_auth", "token_revoked", "token_expired", "account_inactive", "not_authed":
			if s.oauth != nil {
				return result{}, errOAuthReauthorize
			}
			return result{}, errBrowserReauthorize
		}
		return result{}, apiError(out.Error)
	}
	return out, nil
}

func slackAPI(u *url.URL) bool {
	return u.Scheme == "https" && u.Host == "slack.com" && u.User == nil && strings.HasPrefix(u.Path, "/api/")
}
