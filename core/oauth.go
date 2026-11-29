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
	"sync"
	"sync/atomic"
	"time"
)

const OAuthRedirect = "http://localhost:9876/slack/callback"
const OAuthUserScopes = "im:history,im:read,im:write,users:read,chat:write,channels:read,channels:history,groups:read,groups:history,files:write"

var oauthClientID = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
var oauthAccess = regexp.MustCompile(`^(xoxe\.)?xoxp-[A-Za-z0-9-]+$`)
var oauthRefresh = regexp.MustCompile(`^xoxe-[A-Za-z0-9-]+$`)
var errOAuthReauthorize = errors.New("Slack OAuth session expired or was revoked; run :SlackBufWorkspace")

type oauthGrant struct {
	Token   string `json:"access_token"`
	Type    string `json:"token_type"`
	ID      string `json:"id"`
	Scope   string `json:"scope"`
	Refresh string `json:"refresh_token"`
	Expires int64  `json:"expires_in"`
}
type oauthResponse struct {
	oauthGrant
	OK    bool       `json:"ok"`
	Error string     `json:"error"`
	User  oauthGrant `json:"authed_user"`
	Team  Workspace  `json:"team"`
}
type oauthSession struct {
	mu       sync.Mutex
	clientID string
	token    oauthGrant
	expires  time.Time
}

func ValidOAuthClientID(id string) bool { return len(id) <= 80 && oauthClientID.MatchString(id) }

func randomURLToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("could not generate OAuth randomness")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (c *Client) LoginOAuth(ctx context.Context, clientID string, showURL func(string) error) (Session, error) {
	if !ValidOAuthClientID(clientID) {
		return Session{}, errors.New("SlackBuf has no registered Slack app configured; see README")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:9876")
	if err != nil {
		return Session{}, errors.New("loopback port 9876 is unavailable")
	}
	defer ln.Close()
	return c.login(ctx, clientID, OAuthRedirect, ln, showURL)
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
		"client_id": {clientID}, "scope": {""}, "user_scope": {OAuthUserScopes},
		"redirect_uri": {redirect}, "state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	type callback struct {
		code   string
		denied bool
	}
	done := make(chan callback, 1)
	var used atomic.Bool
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
		if !used.CompareAndSwap(false, true) {
			http.Error(w, "Already received.", http.StatusConflict)
			return
		}
		fmt.Fprintln(w, "Callback received. Return to Neovim for the login result.")
		done <- v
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
		return Session{}, errors.New("could not open Slack authorization in the browser")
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
		return c.completeOAuth(ctx, clientID, form)
	}
}

func (c *Client) exchangeOAuth(ctx context.Context, form url.Values) (oauthResponse, error) {
	var out oauthResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/oauth.v2.access", strings.NewReader(form.Encode()))
	if err != nil || !slackAPI(req.URL) {
		return out, errors.New("could not form Slack OAuth request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return out, errors.New("Slack OAuth request failed or timed out")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("Slack OAuth HTTP %d", res.StatusCode)
	}
	const max = 64 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(data) > max || json.Unmarshal(data, &out) != nil {
		return oauthResponse{}, errors.New("Slack returned an invalid OAuth response")
	}
	if !out.OK {
		switch out.Error {
		case "invalid_refresh_token", "invalid_grant", "token_revoked", "token_expired":
			return oauthResponse{}, errOAuthReauthorize
		default:
			if errorPattern.MatchString(out.Error) {
				return oauthResponse{}, apiError(out.Error)
			}
			return oauthResponse{}, errors.New("Slack rejected the OAuth request")
		}
	}
	return out, nil
}

func grantExpiry(t oauthGrant) (time.Time, error) {
	if len(t.Token) > 4096 || t.Type != "user" || !oauthAccess.MatchString(t.Token) {
		return time.Time{}, errors.New("Slack did not grant a user OAuth token")
	}
	if t.Refresh == "" && t.Expires == 0 {
		return time.Time{}, nil
	}
	if len(t.Refresh) > 4096 || !oauthRefresh.MatchString(t.Refresh) || t.Expires <= 0 || t.Expires > 86400*30 {
		return time.Time{}, errors.New("Slack returned invalid OAuth rotation data")
	}
	return time.Now().Add(time.Duration(t.Expires) * time.Second), nil
}

func (c *Client) completeOAuth(ctx context.Context, id string, form url.Values) (Session, error) {
	out, err := c.exchangeOAuth(ctx, form)
	if err != nil {
		return Session{}, err
	}
	grant := out.User
	expires, err := grantExpiry(grant)
	if err != nil {
		return Session{}, err
	}
	granted := make(map[string]bool)
	for _, scope := range strings.Split(grant.Scope, ",") {
		granted[strings.TrimSpace(scope)] = true
	}
	for _, scope := range strings.Split(OAuthUserScopes, ",") {
		if !granted[scope] {
			return Session{}, fmt.Errorf("Slack did not grant the %s user scope", scope)
		}
	}
	if !teamPattern.MatchString(out.Team.ID) || !userPattern.MatchString(grant.ID) {
		return Session{}, errors.New("Slack did not return a verified OAuth workspace and user")
	}
	s := Session{Workspace: out.Team, oauth: &oauthSession{clientID: id, token: grant, expires: expires}}
	s.initDMActivity()
	auth, err := c.requestSession(ctx, http.MethodPost, "/api/auth.test", "", s)
	if err != nil {
		return Session{}, err
	}
	if auth.Team.ID != s.Workspace.ID || auth.AuthUser != grant.ID {
		return Session{}, errors.New("Slack returned a different account during OAuth verification")
	}
	s.Workspace = auth.Team
	s.Workspace.UserID = auth.AuthUser
	return s, nil
}

func (c *Client) oauthBearer(ctx context.Context, s Session) (string, error) {
	p := s.oauth
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.expires.IsZero() || time.Now().Add(30*time.Second).Before(p.expires) {
		return p.token.Token, nil
	}
	out, err := c.exchangeOAuth(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {p.clientID}, "refresh_token": {p.token.Refresh}})
	if err != nil {
		return "", err
	}
	grant := out.User
	if grant.Token == "" {
		grant = out.oauthGrant
	}
	if (out.Team.ID != "" && out.Team.ID != s.Workspace.ID) ||
		(grant.ID != "" && grant.ID != p.token.ID) {
		return "", errors.New("Slack returned a different account during OAuth refresh")
	}
	expires, err := grantExpiry(grant)
	if err != nil || expires.IsZero() {
		return "", errOAuthReauthorize
	}
	grant.ID = p.token.ID
	p.token, p.expires = grant, expires
	return grant.Token, nil
}
