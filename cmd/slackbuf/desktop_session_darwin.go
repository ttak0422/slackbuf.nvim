package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/storage"
	"github.com/ttak0422/slackbuf.nvim/core"
)

type desktopWorkspace struct {
	core.Workspace
	token string
	root  string
}

var desktopToken = regexp.MustCompile(`^xoxc-[A-Za-z0-9-]+$`)

type desktopRoot struct{ profile, path string }

// Import only the two official Slack desktop locations, never a general browser
// profile or an arbitrary path supplied over RPC.
func officialDesktopRoots() ([]desktopRoot, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("cannot locate the Slack desktop profile")
	}
	return []desktopRoot{
		{"Slack Desktop", filepath.Join(home, "Library", "Application Support", "Slack")},
		{"Mac App Store", filepath.Join(home, "Library", "Containers", "com.tinyspeck.slackmacgap", "Data", "Library", "Application Support", "Slack")},
	}, nil
}

func desktopCandidates(ctx context.Context) ([]desktopChoice, error) {
	roots, err := officialDesktopRoots()
	if err != nil {
		return nil, err
	}
	var rows []desktopChoice
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		found, err := scanDesktop(ctx, root.path)
		if err != nil {
			continue
		}
		for _, row := range found {
			rows = append(rows, desktopChoice{Workspace: row.Workspace, Profile: root.profile})
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("no signed-in workspaces found; open the workspace in Slack desktop and retry")
	}
	slices.SortStableFunc(rows, func(a, b desktopChoice) int {
		if n := strings.Compare(a.Name, b.Name); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rows, nil
}

var levelFile = regexp.MustCompile(`^(CURRENT(?:\.[0-9]+)?|MANIFEST-[0-9]+|[0-9]+\.(?:ldb|sst|log))$`)

// Snapshot read-only files in memory so Slack can remain open and no other
// workspace's cached data is copied to a temporary file on disk.
func scanDesktop(ctx context.Context, root string) ([]desktopWorkspace, error) {
	path := filepath.Join(root, "Local Storage", "leveldb")
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) > 512 {
		return nil, errors.New("cannot read Slack desktop workspace store")
	}
	mem := storage.NewMemStorage()
	defer mem.Close()
	remaining := int64(64 << 20)
	var metadata []struct {
		name string
		data []byte
	}
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := item.Name()
		if !item.Type().IsRegular() || !levelFile.MatchString(name) {
			continue
		}
		info, err := item.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > remaining {
			return nil, errors.New("Slack desktop workspace store is unavailable or too large")
		}
		f, err := os.Open(filepath.Join(path, name))
		if err != nil {
			return nil, errors.New("Slack desktop workspace store changed; retry")
		}
		actual, statErr := f.Stat()
		if statErr != nil || !os.SameFile(info, actual) {
			f.Close()
			return nil, errors.New("Slack desktop workspace store changed; retry")
		}
		b, err := io.ReadAll(io.LimitReader(f, remaining+1))
		f.Close()
		if err != nil || int64(len(b)) > remaining {
			return nil, errors.New("could not snapshot Slack desktop workspace store")
		}
		remaining -= int64(len(b))
		if name == "CURRENT" || strings.HasPrefix(name, "CURRENT.") {
			metadata = append(metadata, struct {
				name string
				data []byte
			}{name, b})
			continue
		}
		fd, ok := desktopFileDescriptor(name)
		if !ok {
			continue
		}
		w, err := mem.Create(fd)
		if err != nil {
			return nil, err
		}
		_, err = w.Write(b)
		if closeErr := w.Close(); err != nil || closeErr != nil {
			return nil, errors.New("could not snapshot Slack desktop workspace store")
		}
	}
	var manifest storage.FileDesc
	for _, current := range metadata {
		fd, ok := desktopFileDescriptor(strings.TrimSpace(string(current.data)))
		if ok && fd.Type == storage.TypeManifest && (current.name == "CURRENT" || manifest.Zero()) {
			manifest = fd
		}
	}
	if manifest.Zero() || mem.SetMeta(manifest) != nil {
		return nil, errors.New("Slack desktop workspace manifest is unavailable")
	}
	db, err := leveldb.Open(mem, &opt.Options{ReadOnly: true, ErrorIfMissing: true})
	if err != nil {
		return nil, errors.New("Slack desktop workspace data could not be opened; retry")
	}
	defer db.Close()
	it := db.NewIterator(nil, nil)
	defer it.Release()
	seen := map[string]string{}
	var rows []desktopWorkspace
	for it.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := it.Key()
		sep := bytes.IndexByte(key, 0)
		if sep < 0 {
			continue
		}
		origin, tail := string(key[:sep]), key[sep+1:]
		if !strings.HasPrefix(origin, "_https://") || !strings.HasSuffix(origin, ".slack.com") ||
			len(tail) < 1 || tail[0] != 1 || string(tail[1:]) != "localConfig_v2" {
			continue
		}
		for _, row := range parseDesktopConfig(root, it.Value()) {
			if token, ok := seen[row.ID]; ok && token != row.token {
				return nil, errors.New("ambiguous Slack desktop account; reopen the workspace in Slack desktop")
			} else if !ok {
				seen[row.ID] = row.token
				rows = append(rows, row)
			}
		}
	}
	if it.Error() != nil {
		return nil, errors.New("could not read Slack desktop workspace data")
	}
	return rows, nil
}

func desktopFileDescriptor(name string) (storage.FileDesc, bool) {
	typ := storage.TypeManifest
	number, ok := strings.CutPrefix(name, "MANIFEST-")
	if !ok {
		number = strings.TrimSuffix(name, filepath.Ext(name))
		switch filepath.Ext(name) {
		case ".ldb", ".sst":
			typ = storage.TypeTable
		case ".log":
			typ = storage.TypeJournal
		default:
			return storage.FileDesc{}, false
		}
	}
	n, err := strconv.ParseInt(number, 10, 64)
	return storage.FileDesc{Type: typ, Num: n}, err == nil && n >= 0
}

func parseDesktopConfig(root string, v []byte) []desktopWorkspace {
	if len(v) < 2 || len(v) > 2<<20 {
		return nil
	}
	var data []byte
	switch v[0] {
	case 1:
		data = v[1:]
	case 0:
		if (len(v)-1)%2 != 0 {
			return nil
		}
		u := make([]uint16, (len(v)-1)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(v[1+i*2:])
		}
		data = []byte(string(utf16.Decode(u)))
	default:
		return nil
	}
	var doc struct {
		Teams map[string]struct{ Name, Token string } `json:"teams"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	rows := make([]desktopWorkspace, 0, len(doc.Teams))
	for id, team := range doc.Teams {
		if profileID.MatchString(id) && len(team.Token) <= 4096 && desktopToken.MatchString(team.Token) {
			rows = append(rows, desktopWorkspace{Workspace: core.Workspace{ID: id, Name: team.Name}, token: team.Token, root: root})
		}
	}
	return rows
}

func desktopConnect(ctx context.Context, client *core.Client, team, profile string) (core.Session, error) {
	roots, err := officialDesktopRoots()
	if err != nil {
		return core.Session{}, err
	}
	var path string
	for _, root := range roots {
		if root.profile == profile {
			path = root.path
			break
		}
	}
	if path == "" {
		return core.Session{}, errors.New("invalid Slack desktop profile")
	}
	rows, err := scanDesktop(ctx, path)
	if err != nil {
		return core.Session{}, err
	}
	for _, row := range rows {
		if row.ID != team {
			continue
		}
		cookie, err := authorizedDesktopCookie(ctx, row.root)
		if err != nil {
			return core.Session{}, err
		}
		session, err := client.LoginBrowser(ctx, row.token, cookie)
		if err == nil && session.Workspace.ID != team {
			return core.Session{}, errors.New("Slack returned a different workspace; reopen it in Slack desktop")
		}
		return session, err
	}
	return core.Session{}, errors.New("workspace is no longer signed in to Slack desktop")
}

// Access to the desktop app's key remains subject to macOS Keychain's normal
// authorization prompt. Never pass a password, cookie or token in argv.
func authorizedDesktopCookie(ctx context.Context, root string) (string, error) {
	const query = "SELECT host_key,hex(encrypted_value) FROM cookies WHERE host_key IN ('.slack.com','slack.com','app.slack.com') AND name='d' AND length(encrypted_value) BETWEEN 19 AND 16384 ORDER BY last_access_utc DESC LIMIT 8"
	pass, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", "Slack Safe Storage", "-w").Output()
	if err != nil || len(pass) == 0 || len(pass) > 4096 {
		return "", errors.New("Slack desktop Keychain access was denied or unavailable")
	}
	defer clear(pass)
	for _, file := range []string{filepath.Join(root, "Network", "Cookies"), filepath.Join(root, "Cookies")} {
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out, err := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-init", "/dev/null", "-readonly", "-batch", "-noheader", file, query).Output()
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			host, hexValue, ok := strings.Cut(line, "|")
			if !ok {
				continue
			}
			encoded, err := hex.DecodeString(hexValue)
			if err != nil {
				continue
			}
			if cookie := openDesktopCookie(host, bytes.TrimRight(pass, "\r\n"), encoded); cookie != "" {
				return cookie, nil
			}
		}
	}
	return "", errors.New("no supported Slack desktop session cookie; sign in to Slack desktop again")
}

var desktopCookieValue = regexp.MustCompile(`^xoxd-[A-Za-z0-9%._~+/=:-]+$`)

func openDesktopCookie(host string, password, encrypted []byte) string {
	if (host != ".slack.com" && host != "slack.com" && host != "app.slack.com") ||
		!bytes.HasPrefix(encrypted, []byte("v10")) || len(encrypted) <= 3 || (len(encrypted)-3)%aes.BlockSize != 0 {
		return ""
	}
	key, err := pbkdf2.Key(sha1.New, string(password), []byte("saltysalt"), 1003, 16)
	if err != nil {
		return ""
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	plaintext := make([]byte, len(encrypted)-3)
	defer clear(plaintext)
	cipher.NewCBCDecrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(plaintext, encrypted[3:])
	padding := int(plaintext[len(plaintext)-1])
	if padding < 1 || padding > aes.BlockSize ||
		!bytes.Equal(plaintext[len(plaintext)-padding:], bytes.Repeat([]byte{byte(padding)}, padding)) {
		return ""
	}
	value := plaintext[:len(plaintext)-padding]
	prefix := sha256.Sum256([]byte(host))
	if bytes.HasPrefix(value, prefix[:]) {
		value = value[len(prefix):]
	}
	if !desktopCookieValue.Match(value) {
		return ""
	}
	return string(value)
}
