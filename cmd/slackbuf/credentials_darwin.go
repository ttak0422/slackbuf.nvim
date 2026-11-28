package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ttak0422/slackbuf.nvim/core"
)

const keychainService = "io.github.ttak0422.slackbuf.oauth"

type macVault struct {
	security string
	lockRoot string
}

func defaultVault() credentialVault {
	return macVault{security: "/usr/bin/security"}
}

func (v macVault) withLock(ctx context.Context, id string, fn func(credentialEntry) error) error {
	if !core.ValidClientID(id) && !(strings.HasPrefix(id, "browser-") && profileID.MatchString(strings.TrimPrefix(id, "browser-"))) {
		return errors.New("invalid Slack app Client ID")
	}
	root := v.lockRoot
	if root == "" {
		root = os.Getenv("XDG_STATE_HOME")
		if !filepath.IsAbs(root) {
			home, err := os.UserHomeDir()
			if err != nil {
				return errors.New("cannot locate the SlackBuf lock directory")
			}
			root = filepath.Join(home, ".local", "state")
		}
		root = filepath.Join(root, "slackbuf")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return errors.New("cannot create the SlackBuf lock directory")
	}
	lockName := "oauth-" + id
	if strings.HasPrefix(id, "browser-") {
		lockName = id
	}
	f, err := os.OpenFile(filepath.Join(root, lockName+".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errors.New("cannot open the SlackBuf session lock")
	}
	defer f.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			return errors.New("cannot lock the SlackBuf session")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	// Closing f releases the lock, including on cancellation or panic.
	return fn(macEntry{security: v.security, id: id})
}

type macEntry struct{ security, id string }

func (e macEntry) service() string {
	if strings.HasPrefix(e.id, "browser-") {
		return "io.github.ttak0422.slackbuf.browser"
	}
	return keychainService
}

func (e macEntry) loadRaw(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, e.security, "find-generic-password", "-s", e.service(), "-a", e.id, "-w").Output()
	if err != nil {
		// errSecItemNotFound (-25300) is exposed as CLI exit code 44.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 44 {
			return "", errNoCredential
		}
		return "", errors.New("could not read SlackBuf credentials from macOS Keychain")
	}
	return strings.TrimSpace(string(out)), nil
}

func (e macEntry) load(ctx context.Context) (core.Session, error) {
	raw, err := e.loadRaw(ctx)
	if err != nil {
		return core.Session{}, err
	}
	if len(raw) > 4095 {
		return core.Session{}, errors.New("invalid SlackBuf Keychain entry")
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return core.Session{}, errors.New("invalid SlackBuf Keychain entry")
	}
	if e.service() != keychainService {
		return core.DecodeBrowserCredential(payload)
	}
	return core.DecodeCredential(payload)
}

func (e macEntry) save(ctx context.Context, s core.Session) error {
	var payload []byte
	var err error
	if e.service() == keychainService {
		payload, err = s.EncodeCredential()
	} else {
		payload, err = s.EncodeBrowserCredential()
	}
	if err != nil || len(payload) > 16384 {
		return errors.New("could not encode SlackBuf credentials")
	}
	value := base64.RawURLEncoding.EncodeToString(payload)
	// security -i reads the command via a pipe, so credentials are neither
	// process arguments nor environment variables. All tokens in this command
	// are fixed strings or restricted to safe ASCII. Never expose CLI output.
	line := "add-generic-password -U -s " + e.service() + " -a " + e.id + " -w " + value + "\n"
	// Apple's interactive reader uses a fixed 4096-byte input buffer.
	if len(line) >= 4096 {
		return errors.New("SlackBuf credential exceeds the Keychain CLI input limit")
	}
	cmd := exec.CommandContext(ctx, e.security, "-i")
	cmd.Stdin = strings.NewReader(line)
	if err := cmd.Run(); err != nil {
		return errors.New("could not save SlackBuf credentials in macOS Keychain")
	}
	// Interactive security may exit 0 even if the individual command failed.
	got, err := e.loadRaw(ctx)
	if err != nil || got != value {
		return errors.New("could not verify SlackBuf credentials in macOS Keychain")
	}
	return nil
}

func (e macEntry) remove(ctx context.Context) error {
	err := exec.CommandContext(ctx, e.security, "delete-generic-password", "-s", e.service(), "-a", e.id).Run()
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 44 {
		return nil
	}
	return errors.New("could not remove saved SlackBuf credentials from macOS Keychain")
}
