package main

import (
	"context"
	"errors"

	"github.com/ttak0422/slackbuf.nvim/core"
)

var errNoCredential = errors.New("no saved SlackBuf session")

type credentialEntry interface {
	load(context.Context) (core.Session, error)
	save(context.Context, core.Session) error
	remove(context.Context) error
}

type credentialVault interface {
	withLock(context.Context, string, func(credentialEntry) error) error
}
