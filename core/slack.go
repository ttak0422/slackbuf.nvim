package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const readScopes = "im:history,im:read,users:read"
const userScopes = readScopes + ",chat:write,channels:read,channels:history,groups:read,groups:history,files:write"
const Redirect = "http://localhost:9876/slack/callback"

var clientIDPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
var teamPattern = regexp.MustCompile(`^T[A-Z0-9]+$`)
var userPattern = regexp.MustCompile(`^[UW][A-Z0-9]+$`)
var dmPattern = regexp.MustCompile(`^D[A-Z0-9]+$`)
var channelPattern = regexp.MustCompile(`^[CG][A-Z0-9]+$`)

func validConversationID(id string) bool {
	return dmPattern.MatchString(id) || channelPattern.MatchString(id)
}

var tokenPattern = regexp.MustCompile(`^(xoxe\.)?xoxp-[A-Za-z0-9-]+$`)
var errorPattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

type Client struct {
	http   *http.Client
	images *http.Client
	base   string
}

type Session struct {
	token     string
	cookie    string // Browser session only; never persisted.
	refresh   string
	expiresAt time.Time
	Workspace Workspace
}

type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Conversation struct {
	ID         string `json:"id"`
	User       string `json:"user,omitempty"`
	Name       string `json:"name,omitempty"`
	Kind       string `json:"kind"`
	IsIM       bool   `json:"is_im,omitempty"`
	IsOpen     *bool  `json:"is_open,omitempty"`
	IsMPIM     bool   `json:"is_mpim,omitempty"`
	IsChannel  bool   `json:"is_channel,omitempty"`
	IsGroup    bool   `json:"is_group,omitempty"`
	IsPrivate  bool   `json:"is_private,omitempty"`
	IsArchived bool   `json:"is_archived,omitempty"`
}

type ConversationList struct {
	Items         []Conversation    `json:"items"`
	Names         map[string]string `json:"names,omitempty"`
	MissingScopes []string          `json:"missing_scopes,omitempty"`
}

type Member struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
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
}

type oauthToken struct {
	Token   string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int64  `json:"expires_in"`
	Scope   string `json:"scope"`
}

type result struct {
	UploadURL string       `json:"upload_url"`
	FileID    string       `json:"file_id"`
	Files     []SharedFile `json:"files"`
	oauthToken
	HasMore  bool           `json:"has_more"`
	OK       bool           `json:"ok"`
	Error    string         `json:"error"`
	User     oauthToken     `json:"authed_user"`
	Team     Workspace      `json:"team"`
	AuthUser string         `json:"user_id"`
	Messages []Message      `json:"messages"`
	Channel  string         `json:"channel"`
	TS       string         `json:"ts"`
	Posted   Posted         `json:"message"`
	Channels []Conversation `json:"channels"`
	Members  []Member       `json:"members"`
	Member   Member         `json:"user"`
	Bot      struct {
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

// AppManifest configures only the permissions used by this read-only client.
func AppManifest() string {
	manifest, _ := json.MarshalIndent(map[string]any{
		"display_information": map[string]any{
			"name":        "SlackBuf",
			"description": "Read Slack direct messages in Neovim",
		},
		"oauth_config": map[string]any{
			"redirect_urls": []string{Redirect},
			"scopes":        map[string]any{"user": strings.Split(userScopes, ",")},
			"pkce_enabled":  true,
		},
		"settings": map[string]any{
			"org_deploy_enabled":  false,
			"socket_mode_enabled": false,
		},
	}, "", "  ")
	return string(manifest)
}

func randomURLToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("could not generate OAuth randomness")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (c *Client) Login(ctx context.Context, clientID string, showURL func(string) error) (Session, error) {
	if !ValidClientID(clientID) {
		return Session{}, errors.New("SlackBuf has no registered Slack app configured; see README")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:9876")
	if err != nil {
		return Session{}, errors.New("loopback port 9876 is unavailable")
	}
	defer ln.Close()
	return c.login(ctx, clientID, Redirect, ln, showURL)
}

func (c *Client) login(ctx context.Context, clientID, redirect string, ln net.Listener, showURL func(string) error) (Session, error) {
	state, err := randomURLToken()
	if err != nil {
		return Session{}, err
	}
	verifier, err := randomURLToken()
	if err != nil {
		return Session{}, err
	}
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {clientID}, "scope": {""}, "user_scope": {userScopes},
		"redirect_uri": {redirect}, "state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	type callback struct {
		code   string
		denied bool
	}
	done := make(chan callback, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, MaxHeaderBytes: 8192}
	mux := http.NewServeMux()
	srv.Handler = mux
	mux.HandleFunc("/slack/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.Host != strings.TrimPrefix(strings.TrimSuffix(redirect, "/slack/callback"), "http://") ||
			len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid callback.", http.StatusBadRequest)
			return
		}
		v := callback{denied: q.Get("error") != "", code: q.Get("code")}
		if !v.denied && (len(q["code"]) != 1 || v.code == "" || len(v.code) > 4096) {
			http.Error(w, "Missing authorization code.", http.StatusBadRequest)
			return
		}
		select {
		case done <- v:
			fmt.Fprintln(w, "Callback received. Return to Neovim for the login result.")
		default:
			http.Error(w, "Already received.", http.StatusConflict)
		}
	})
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if srv.Shutdown(shutdown) != nil {
			_ = srv.Close()
		}
	}()
	if err := showURL(c.base + "/oauth/v2/authorize?" + query.Encode()); err != nil {
		return Session{}, errors.New("could not open the authorization page")
	}
	select {
	case <-ctx.Done():
		return Session{}, errors.New("Slack login canceled or timed out")
	case <-serveErr:
		return Session{}, errors.New("OAuth callback listener stopped")
	case cb := <-done:
		if cb.denied {
			return Session{}, errors.New("Slack authorization was declined")
		}
		form := url.Values{"client_id": {clientID}, "code": {cb.code}, "code_verifier": {verifier}, "redirect_uri": {redirect}}
		out, err := c.request(ctx, http.MethodPost, "/api/oauth.v2.access", form.Encode(), "")
		if err != nil {
			return Session{}, err
		}
		if !teamPattern.MatchString(out.Team.ID) {
			return Session{}, errors.New("Slack did not return a valid workspace")
		}
		if !tokenPattern.MatchString(out.User.Token) {
			return Session{}, errors.New("Slack did not grant a user token")
		}
		for scope := range strings.SplitSeq(readScopes, ",") {
			if !hasScope(out.User.Scope, scope) {
				return Session{}, fmt.Errorf("Slack did not grant %s; authorize again with the required scopes", scope)
			}
		}
		return sessionFromToken(out.Team, out.User, time.Now())
	}
}

func hasScope(s, need string) bool {
	for scope := range strings.SplitSeq(s, ",") {
		if strings.TrimSpace(scope) == need {
			return true
		}
	}
	return false
}

func (s Session) LoggedIn() bool { return s.token != "" }

// Conversations lists conversations the authorized user has joined.
func (c *Client) Conversations(ctx context.Context, s Session) (ConversationList, error) {
	return c.StreamConversations(ctx, s, nil)
}

// StreamConversations emits page deltas before returning the complete snapshot.
func (c *Client) StreamConversations(ctx context.Context, s Session, emit func(ConversationList)) (ConversationList, error) {
	if !s.LoggedIn() {
		return ConversationList{}, errors.New("login first with :SlackBufWorkspace")
	}
	list := ConversationList{Items: []Conversation{}}
	seen, needed := map[string]bool{}, map[string]bool{}
	hasChannels := false
	for _, category := range []struct{ kind, scope string }{
		{"im", "im:read"}, {"public_channel", "channels:read"}, {"private_channel", "groups:read"},
	} {
		q := url.Values{"types": {category.kind}, "limit": {"200"}}
		err := c.pages(ctx, "/api/users.conversations", q, s, func(out result) bool {
			start := len(list.Items)
			for _, item := range out.Channels {
				if item.IsMPIM || item.IsArchived || seen[item.ID] {
					continue
				}
				switch category.kind {
				case "im":
					if !item.IsIM || !dmPattern.MatchString(item.ID) {
						continue
					}
					item.Name = ""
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
				hasChannels = hasChannels || category.kind != "im"
				item.Kind = category.kind
				seen[item.ID] = true
				list.Items = append(list.Items, item)
			}
			if emit != nil && len(list.Items) > start {
				emit(ConversationList{Items: list.Items[start:]})
			}
			return false
		})
		if err != nil {
			var api apiError
			if category.kind != "im" && errors.As(err, &api) && api == "missing_scope" {
				// A pre-channel installation must still be able to use its DMs.
				list.MissingScopes = append(list.MissingScopes, category.scope)
				continue
			}
			return ConversationList{}, err
		}
	}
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
				name := member.Profile.DisplayName
				if name == "" {
					name = member.RealName
				}
				if name == "" {
					name = member.Name
				}
				if name != "" {
					names[member.ID] = name
					pageNames[member.ID] = name
				}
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
			item.Name = names[item.User]
		}
	}
	list.Names = names
	return list, nil
}

func (c *Client) pages(ctx context.Context, path string, q url.Values, session Session, consume func(result) bool) error {
	seen := map[string]bool{}
	for range 40 {
		out, err := c.requestSession(ctx, http.MethodGet, path+"?"+q.Encode(), "", session)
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

func (c *Client) request(ctx context.Context, method, path, body, token string) (result, error) {
	return c.requestWithType(ctx, method, path, body, token, "application/x-www-form-urlencoded")
}

type rateLimited string

func (e rateLimited) Error() string { return string(e) }

func (c *Client) requestWithType(ctx context.Context, method, path, body, token, contentType string) (result, error) {
	return c.requestAuthenticated(ctx, method, path, body, Session{token: token}, contentType)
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
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	if s.cookie != "" {
		if req.URL.Scheme != "https" || req.URL.Host != "slack.com" || req.URL.User != nil ||
			!strings.HasPrefix(req.URL.Path, "/api/") {
			return out, errors.New("refusing to send browser credentials outside Slack")
		}
		req.AddCookie(&http.Cookie{Name: "d", Value: s.cookie})
	}
	res, err := c.http.Do(req)
	if err != nil {
		return out, errors.New("Slack request failed or timed out")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		if wait, err := time.ParseDuration(res.Header.Get("Retry-After") + "s"); err == nil && wait >= 0 {
			return out, rateLimited(fmt.Sprintf("Slack rate limited; retry after %s", wait))
		}
		return out, rateLimited("Slack rate limited; retry later")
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
		if s.token != "" {
			switch out.Error {
			case "invalid_auth", "token_revoked", "token_expired", "account_inactive", "not_authed":
				if s.cookie != "" {
					return result{}, errBrowserReauthorize
				}
				return result{}, ErrReauthorize
			}
		}
		return result{}, apiError(out.Error)
	}
	return out, nil
}
