package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var refreshPattern = regexp.MustCompile(`^xoxe-[A-Za-z0-9-]+$`)
var ErrReauthorize = errors.New("Slack authorization expired or was revoked; run :SlackBufWorkspace")

type apiError string

func (e apiError) Error() string { return "Slack: " + string(e) }

func ValidClientID(id string) bool { return len(id) <= 80 && clientIDPattern.MatchString(id) }

func sessionFromToken(w Workspace, t oauthToken, now time.Time) (Session, error) {
	if !tokenPattern.MatchString(t.Token) || !teamPattern.MatchString(w.ID) {
		return Session{}, errors.New("Slack did not return a valid user session")
	}
	s := Session{token: t.Token, Workspace: w}
	if t.Refresh != "" || t.Expires != 0 {
		if !refreshPattern.MatchString(t.Refresh) || t.Expires <= 0 || t.Expires > 86400*30 {
			return Session{}, errors.New("Slack returned invalid token rotation data")
		}
		s.refresh, s.expiresAt = t.Refresh, now.Add(time.Duration(t.Expires)*time.Second)
	}
	return s, nil
}

type savedSession struct {
	Workspace Workspace `json:"workspace"`
	Access    string    `json:"access"`
	Refresh   string    `json:"refresh,omitempty"`
	Expires   time.Time `json:"expires,omitempty"`
}

func (s Session) EncodeCredential() ([]byte, error) {
	if s.cookie != "" {
		return nil, errors.New("Slack browser sessions are not persisted")
	}
	return json.Marshal(savedSession{s.Workspace, s.token, s.refresh, s.expiresAt})
}

func DecodeCredential(data []byte) (Session, error) {
	var x savedSession
	if len(data) > 16384 || json.Unmarshal(data, &x) != nil ||
		!teamPattern.MatchString(x.Workspace.ID) || !tokenPattern.MatchString(x.Access) ||
		(x.Refresh == "" && !x.Expires.IsZero()) ||
		(x.Refresh != "" && (!refreshPattern.MatchString(x.Refresh) || x.Expires.IsZero())) {
		return Session{}, errors.New("invalid SlackBuf credential")
	}
	return Session{token: x.Access, refresh: x.Refresh, expiresAt: x.Expires, Workspace: x.Workspace}, nil
}

// EncodeBrowserCredential is for an explicit OS-vault save only.
func (s Session) EncodeBrowserCredential() ([]byte, error) {
	if !s.BrowserSession() || !teamPattern.MatchString(s.Workspace.ID) {
		return nil, errors.New("invalid browser credential")
	}
	return json.Marshal(savedBrowser{Workspace: s.Workspace, Token: s.token, Cookie: s.cookie})
}

type savedBrowser struct {
	Workspace Workspace `json:"workspace"`
	Token     string    `json:"access"`
	Cookie    string    `json:"cookie"`
}

func DecodeBrowserCredential(raw []byte) (Session, error) {
	var x savedBrowser
	if len(raw) > 16384 || json.Unmarshal(raw, &x) != nil ||
		!teamPattern.MatchString(x.Workspace.ID) || len(x.Token) > 4096 || len(x.Cookie) > 8192 ||
		!browserTokenPattern.MatchString(x.Token) || !browserCookiePattern.MatchString(x.Cookie) {
		return Session{}, errors.New("invalid SlackBuf browser credential")
	}
	return Session{token: x.Token, cookie: x.Cookie, Workspace: x.Workspace}, nil
}

func (s Session) NeedsRefresh(now time.Time) bool {
	return !s.expiresAt.IsZero() && !now.Add(5*time.Minute).Before(s.expiresAt)
}

func (c *Client) Refresh(ctx context.Context, id string, s Session) (Session, error) {
	if !ValidClientID(id) || s.refresh == "" {
		return Session{}, ErrReauthorize
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {id}, "refresh_token": {s.refresh}}
	out, err := c.request(ctx, http.MethodPost, "/api/oauth.v2.access", form.Encode(), "")
	if err != nil {
		var e apiError
		if errors.As(err, &e) {
			switch e {
			case "invalid_refresh_token", "invalid_grant", "invalid_auth", "token_revoked", "token_expired":
				return Session{}, ErrReauthorize
			}
		}
		return Session{}, err
	}
	if out.Team.ID != "" && out.Team.ID != s.Workspace.ID {
		return Session{}, errors.New("Slack returned a different workspace during refresh")
	}
	token := out.oauthToken
	if out.User.Token != "" {
		token = out.User
	}
	next, err := sessionFromToken(s.Workspace, token, time.Now())
	if err != nil || next.refresh == "" || next.refresh == s.refresh {
		return Session{}, errors.New("Slack did not return replacement rotation credentials")
	}
	return next, nil
}
