//go:build !darwin

package main

import (
	"context"
	"errors"

	"github.com/ttak0422/slackbuf.nvim/core"
)

var errDesktopUnavailable = errors.New("Slack desktop session import is available on macOS only")

func desktopCandidates(context.Context) ([]core.Workspace, error) {
	return nil, errDesktopUnavailable
}

func desktopConnect(context.Context, *core.Client, string) (core.Session, error) {
	return core.Session{}, errDesktopUnavailable
}
