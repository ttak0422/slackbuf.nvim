package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ttak0422/slackbuf.nvim/core"
)

func TestKeychainCommandKeepsCredentialOffArgvAndRemovesIt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MOCK_KEYCHAIN", filepath.Join(dir, "fixture"))
	security := filepath.Join(dir, "security")
	script := `#!/bin/sh
case "$1" in
  -i)
    [ "$#" -eq 1 ] || exit 2
    IFS=' ' read -r operation flag serviceopt service accountopt account passwordopt payload || exit 3
    [ "$operation $flag $serviceopt $service $accountopt $account $passwordopt" = "add-generic-password -U -s io.github.ttak0422.slackbuf.oauth -a 123.456 -w" ] || exit 4
    umask 077
    printf '%s\n' "$payload" >"$MOCK_KEYCHAIN" ;;
  find-generic-password)
    [ "$*" = "find-generic-password -s io.github.ttak0422.slackbuf.oauth -a 123.456 -w" ] || exit 2
    [ -f "$MOCK_KEYCHAIN" ] || exit 44
    cat "$MOCK_KEYCHAIN" ;;
  delete-generic-password)
    [ "$*" = "delete-generic-password -s io.github.ttak0422.slackbuf.oauth -a 123.456" ] || exit 2
    [ -f "$MOCK_KEYCHAIN" ] || exit 44
    rm "$MOCK_KEYCHAIN" ;;
  *) exit 6 ;;
esac
`
	if err := os.WriteFile(security, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	session, err := core.DecodeCredential([]byte(`{"workspace":{"id":"T123"},"access":"xoxp-fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	v := macVault{security, dir}
	ctx := context.Background()
	err = v.withLock(ctx, "123.456", func(e credentialEntry) error {
		_, err := e.load(ctx)
		if !errors.Is(err, errNoCredential) {
			t.Fatalf("wanted no item, got %v", err)
		}
		if err := e.save(ctx, session); err != nil {
			return err
		}
		got, err := e.load(ctx)
		if err != nil || !got.LoggedIn() || got.Workspace.ID != "T123" {
			t.Fatal("saved session not restored", err)
		}
		if err := e.remove(ctx); err != nil {
			return err
		}
		_, err = e.load(ctx)
		if !errors.Is(err, errNoCredential) {
			t.Fatalf("item survived logout: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSameAppLockRejectsConcurrentRefreshUntilCanceled(t *testing.T) {
	dir := t.TempDir()
	v := macVault{security: "/nonexistent", lockRoot: dir}
	ctx := context.Background()
	if err := v.withLock(ctx, "123.456", func(_ credentialEntry) error {
		blocked, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
		defer cancel()
		err := v.withLock(blocked, "123.456", func(_ credentialEntry) error { t.Error("second holder acquired lock"); return nil })
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("waiting lock: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
