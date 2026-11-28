package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Shougo/goda.vim/sdk"
	"github.com/ttak0422/slackbuf.nvim/core"
)

func TestBrowserProfileIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspaces")
	if got, err := profileIDs(root); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing index: %v %v", got, err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"T2", "T1", "other"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "T1"), filepath.Join(root, "T3")); err != nil {
		t.Fatal(err)
	}
	got, err := profileIDs(root)
	if err != nil || !reflect.DeepEqual(got, []string{"T1", "T2"}) {
		t.Fatalf("profile index: %v %v", got, err)
	}
}

type indexTestHost struct {
	sdk.Host
	events chan []any
}

func (h indexTestHost) Notify(_ context.Context, _ string, args ...any) error {
	h.events <- args
	return nil
}

type unopenedVault struct{}

func (unopenedVault) withLock(context.Context, string, func(credentialEntry) error) error {
	panic("workspace listing accessed the credential vault")
}

func TestWorkspaceListingUsesOnlyProfileIndex(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := profileRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "T123"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a := adapter{vault: unopenedVault{}}
	h := indexTestHost{events: make(chan []any, 1)}
	if _, err := a.browserWorkspaces(context.Background(), h, []any{int64(1)}); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-h.events:
		if event[1] != "browser_workspaces" || !reflect.DeepEqual(event[2], []core.Workspace{{ID: "T123"}}) {
			t.Fatal("unexpected workspace list", event)
		}
	case <-time.After(time.Second):
		t.Fatal("workspace list timed out")
	}
}
