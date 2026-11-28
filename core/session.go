package core

import (
	"encoding/json"
	"errors"
)

type apiError string

func (e apiError) Error() string { return "Slack: " + string(e) }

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
