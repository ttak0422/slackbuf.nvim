package core

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

const channelCacheLimit = 2 << 20

type cachedChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// EnableCatalogCache configures best-effort storage for an authenticated
// workspace and account. Call before sharing the session between requests.
func (s *Session) EnableCatalogCache(root string) {
	s.EnableDMCache(root)
	if s.dmCache != "" {
		s.channelCache = filepath.Join(root, "channels", s.Workspace.ID, s.Workspace.UserID, "joined.json")
	}
}

func (ch cachedChannel) valid() bool {
	return len(ch.ID) <= 64 && channelPattern.MatchString(ch.ID) &&
		(ch.Kind == "private_channel" || (ch.Kind == "public_channel" && ch.ID[0] == 'C')) &&
		len(ch.Name) <= 1024
}

func (s Session) channelCacheBytes() []byte {
	if s.channelCache == "" {
		return nil
	}
	info, err := os.Lstat(s.channelCache)
	if err != nil || !info.Mode().IsRegular() || info.Size() > channelCacheLimit {
		return nil
	}
	f, err := os.Open(s.channelCache)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, channelCacheLimit+1))
	if err != nil || len(buf) > channelCacheLimit {
		return nil
	}
	return buf
}

func (s Session) cachedChannels() []Conversation {
	var rows []cachedChannel
	if data := s.channelCacheBytes(); len(data) == 0 || json.Unmarshal(data, &rows) != nil {
		return nil
	}
	items := make([]Conversation, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.valid() && !seen[row.ID] {
			items = append(items, Conversation{ID: row.ID, Name: row.Name, Kind: row.Kind})
			seen[row.ID] = true
		}
	}
	return items
}

func (s Session) saveChannels(items []Conversation) {
	if s.channelCache == "" {
		return
	}
	rows := []cachedChannel{}
	for _, item := range items {
		row := cachedChannel{ID: item.ID, Name: item.Name, Kind: item.Kind}
		if row.valid() {
			rows = append(rows, row)
		}
	}
	data, err := json.Marshal(rows)
	dir := filepath.Dir(s.channelCache)
	if err != nil || len(data) > channelCacheLimit || bytes.Equal(data, s.channelCacheBytes()) ||
		os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".joined-")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if f.Close() == nil && writeErr == nil {
		_ = os.Rename(f.Name(), s.channelCache)
	}
}
