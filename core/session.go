package core

import (
	"encoding/json"
	"errors"
)

type apiError string

func (e apiError) Error() string { return "Slack: " + string(e) }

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
