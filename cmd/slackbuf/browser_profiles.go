package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/Shougo/goda.vim/sdk"
	"github.com/ttak0422/slackbuf.nvim/core"
)

var profileID = regexp.MustCompile(`^T[A-Z0-9]{1,50}$`)

const browserLoginTimeout = 20 * time.Second

func profileRoot() (string, error) {
	root := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("cannot locate SlackBuf profile directory")
		}
		root = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(root, "slackbuf", "workspaces"), nil
}

func profileAccount(team string) string { return "browser-" + team }

func profileIDs(root string) ([]string, error) {
	ids := []string{}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return ids, nil
	}
	if err != nil {
		return nil, errors.New("cannot read SlackBuf profiles")
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && profileID.MatchString(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids, nil
}

func recordProfile(root, id string) error {
	if !profileID.MatchString(id) {
		return errors.New("invalid Slack workspace")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return errors.New("cannot create SlackBuf profiles directory")
	}
	f, err := os.OpenFile(filepath.Join(root, id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return errors.New("cannot record SlackBuf workspace")
	}
	return f.Close()
}

func (a *adapter) browserWorkspaces(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), browserLoginTimeout)
		defer cancel()
		rows := []core.Workspace{}
		notify := func(kind string, value any) {
			_ = h.Notify(ctx, "slackbuf#event", id, kind, value)
		}
		if a.vault != nil {
			root, err := profileRoot()
			if err != nil {
				notify("login_error", err.Error())
				return
			}
			ids, err := profileIDs(root)
			if err != nil {
				notify("login_error", err.Error())
				return
			}
			for _, team := range ids {
				var session core.Session
				err := a.vault.withLock(ctx, profileAccount(team), func(entry credentialEntry) error {
					var err error
					session, err = entry.load(ctx)
					return err
				})
				if err == nil && session.BrowserSession() && session.Workspace.ID == team {
					rows = append(rows, session.Workspace)
				} else if err != nil && !errors.Is(err, errNoCredential) {
					notify("login_error", err.Error())
					return
				}
			}
		}
		slices.SortFunc(rows, func(a, b core.Workspace) int {
			if a.Name < b.Name {
				return -1
			}
			if a.Name > b.Name {
				return 1
			}
			return 0
		})
		notify("browser_workspaces", rows)
	}()
	return nil, nil
}

func (a *adapter) loginProfile(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var team string
	if err := sdk.DecodeArgs(args, &id, &team); err != nil {
		return nil, err
	}
	return a.beginBrowserLogin(h, id, func(ctx context.Context) (core.Session, bool, error) {
		if a.vault == nil || !profileID.MatchString(team) {
			return core.Session{}, false, errors.New("invalid Slack workspace selection")
		}
		var stored core.Session
		if err := a.vault.withLock(ctx, profileAccount(team), func(entry credentialEntry) error {
			var err error
			stored, err = entry.load(ctx)
			return err
		}); err != nil {
			return core.Session{}, false, err
		}
		next, err := a.client.VerifyBrowser(ctx, stored)
		if err == nil && next.Workspace.ID != team {
			return core.Session{}, false, errors.New("Slack returned a different workspace; add the workspace again")
		}
		return next, err == nil, err
	})
}
