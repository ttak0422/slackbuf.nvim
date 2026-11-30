package core

import (
	"context"
	"errors"
	"net/http"
	"regexp"
)

var browserTokenPattern = regexp.MustCompile(`^xoxc-[A-Za-z0-9-]+$`)
var browserCookiePattern = regexp.MustCompile(`^[A-Za-z0-9%._~+/=:-]+$`)
var errBrowserReauthorize = errors.New("Slack browser session expired or was revoked; run :SlackBufWorkspace")

// LoginBrowser verifies credentials explicitly supplied by the user. Slack
// does not document this session authentication for third-party clients.
func (c *Client) LoginBrowser(ctx context.Context, token, cookie string) (Session, error) {
	if len(token) > 4096 || len(cookie) > 8192 || !browserTokenPattern.MatchString(token) || !browserCookiePattern.MatchString(cookie) {
		return Session{}, errors.New("invalid Slack browser session credentials")
	}
	return c.VerifyBrowser(ctx, Session{token: token, cookie: cookie})
}

func (s Session) BrowserSession() bool { return s.cookie != "" }

func (c *Client) VerifyBrowser(ctx context.Context, s Session) (Session, error) {
	if !s.BrowserSession() {
		return Session{}, errors.New("invalid Slack browser session")
	}
	out, err := c.requestSession(ctx, http.MethodPost, "/api/auth.test", "", s)
	if err != nil {
		return Session{}, err
	}
	if !teamPattern.MatchString(out.Team.ID) || !userPattern.MatchString(out.AuthUser) {
		return Session{}, errors.New("Slack did not verify a browser user and workspace")
	}
	s.Workspace = out.Team
	s.Workspace.UserID = out.AuthUser
	s.initDMActivity()
	s.threadUnreads = &threadUnreadState{}
	return s, nil
}
