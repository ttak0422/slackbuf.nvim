package main

import (
	"context"
	"errors"

	"github.com/Shougo/goda.vim/sdk"
	"github.com/ttak0422/slackbuf.nvim/core"
)

func (a *adapter) desktopWorkspaces(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), browserLoginTimeout)
		defer cancel()
		rows, err := desktopCandidates(ctx)
		if err != nil {
			_ = h.Notify(ctx, "slackbuf#event", id, "login_error", err.Error())
			return
		}
		_ = h.Notify(ctx, "slackbuf#event", id, "desktop_workspaces", rows)
	}()
	return nil, nil
}

func (a *adapter) loginDesktop(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var team string
	if err := sdk.DecodeArgs(args, &id, &team); err != nil {
		return nil, err
	}
	return a.beginBrowserLogin(h, id, func(ctx context.Context) (core.Session, bool, error) {
		if !profileID.MatchString(team) {
			return core.Session{}, false, errors.New("invalid Slack workspace selection")
		}
		session, err := desktopConnect(ctx, a.client, team)
		// Desktop imports do not duplicate credentials into another vault.
		return session, false, err
	})
}
