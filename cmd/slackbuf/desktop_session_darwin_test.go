package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/syndtr/goleveldb/leveldb"
)

func TestDesktopDiscoversFixtureWhileAppStoreIsOpen(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Local Storage", "leveldb")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := leveldb.OpenFile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data := append([]byte{1}, []byte(`{"teams":{"T123":{"name":"Development","token":"xoxc-fixture"},"T2":{"name":"Signed out","token":""}}}`)...)
	for _, entry := range []struct {
		key, value []byte
	}{
		{[]byte("_https://app.slack.com\x00\x01localConfig_v2"), data},
		{[]byte("_https://unrelated.example\x00\x01localConfig_v2"), append([]byte{1}, []byte(`{"teams":{"T999":{"token":"xoxc-other"}}}`)...)},
	} {
		if err := db.Put(entry.key, entry.value, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := scanDesktop(context.Background(), root)
	if err != nil || len(rows) != 1 || rows[0].ID != "T123" || rows[0].Name != "Development" {
		t.Fatalf("workspace discovery failed: count=%d error=%v", len(rows), err)
	}
}

func TestDesktopCookieUsesOnlySlackDomainAndCorrectKey(t *testing.T) {
	const host = ".slack.com"
	const cookie = "xoxd-fixture%2Fsession"
	password := []byte("fixture password")
	for _, hashed := range []bool{false, true} {
		data := []byte(cookie)
		if hashed {
			prefix := sha256.Sum256([]byte(host))
			data = append(prefix[:], data...)
		}
		pad := aes.BlockSize - len(data)%aes.BlockSize
		data = append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
		key, err := pbkdf2.Key(sha1.New, string(password), []byte("saltysalt"), 1003, 16)
		if err != nil {
			t.Fatal(err)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			t.Fatal(err)
		}
		cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(data, data)
		fixture := append([]byte("v10"), data...)
		if openDesktopCookie(host, password, fixture) != cookie {
			t.Fatal("fixture cookie was not decoded")
		}
		if openDesktopCookie("unrelated.example", password, fixture) != "" ||
			openDesktopCookie(host, []byte("wrong"), fixture) != "" ||
			openDesktopCookie(host, password, fixture[:len(fixture)-1]) != "" {
			t.Fatal("unexpected cookie accepted")
		}
		if hashed && openDesktopCookie("app.slack.com", password, fixture) != "" {
			t.Fatal("cookie had the wrong host hash")
		}
	}
}

func TestDesktopSelectionStaysInChosenProfile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	roots, err := officialDesktopRoots()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		path := filepath.Join(root.path, "Local Storage", "leveldb")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		db, err := leveldb.OpenFile(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		data := append([]byte{1}, []byte(`{"teams":{"T123":{"name":"Fixture","token":"xoxc-fixture"}}}`)...)
		if err := db.Put([]byte("_https://app.slack.com\x00\x01localConfig_v2"), data, nil); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	rows, err := desktopCandidates(ctx)
	if err != nil || len(rows) != 2 || rows[0].ID != rows[1].ID || rows[0].Profile == rows[1].Profile {
		t.Fatal("duplicate profile choices", rows, err)
	}
	if err := os.Rename(roots[1].path, roots[1].path+".unavailable"); err != nil {
		t.Fatal(err)
	}
	if _, err := desktopConnect(ctx, nil, "T123", roots[1].profile); err == nil || err.Error() != "cannot read Slack desktop workspace store" {
		t.Fatal("selected profile was not required", err)
	}
}
