package core

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

var dmCacheTeam = regexp.MustCompile(`^T[A-Z0-9]{1,50}$`)

type dmCacheRow struct {
	User string `json:"user"`
	Name string `json:"name,omitempty"`
}

// EnableDMCache must be called after authentication and before sharing the
// session. The cache is best-effort and scoped to the authenticated identity.
func (s *Session) EnableDMCache(root string) {
	if !filepath.IsAbs(root) || !dmCacheTeam.MatchString(s.Workspace.ID) ||
		!userPattern.MatchString(s.Workspace.UserID) {
		return
	}
	s.initDMActivity()
	s.dmCache = filepath.Join(root, "dm", s.Workspace.ID, s.Workspace.UserID)
}

func readDMCacheRow(path string) (dmCacheRow, bool) {
	var row dmCacheRow
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return row, false
	}
	f, err := os.Open(path)
	if err != nil {
		return row, false
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(buf) > 4096 {
		return row, false
	}
	if len(buf) == 0 {
		// A message was observed before we knew the peer's display metadata.
		return row, true
	}
	if json.Unmarshal(buf, &row) != nil || !userPattern.MatchString(row.User) {
		return dmCacheRow{}, false
	}
	return row, true
}

func (s Session) cachedDMs(emit func(ConversationList)) map[string]dmCacheRow {
	if s.dmCache == "" {
		return nil
	}
	entries, err := os.ReadDir(s.dmCache)
	if err != nil {
		return nil
	}
	rows := make(map[string]dmCacheRow)
	items := make([]Conversation, 0, 100)
	for _, entry := range entries {
		id := entry.Name()
		if !dmPattern.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		row, ok := readDMCacheRow(filepath.Join(s.dmCache, id))
		if !ok {
			continue
		}
		s.dmActivity.Store(id, struct{}{})
		if row.User == "" {
			continue
		}
		rows[id] = row
		if emit != nil {
			items = append(items, Conversation{ID: id, User: row.User, Name: row.Name, Kind: "im", IsIM: true})
			if len(items) == cap(items) {
				emit(ConversationList{Items: items})
				items = make([]Conversation, 0, 100)
			}
		}
	}
	if emit != nil && len(items) != 0 {
		emit(ConversationList{Items: items})
	}
	return rows
}

func (s Session) markDM(id string) {
	if s.dmCache == "" || os.MkdirAll(s.dmCache, 0700) != nil {
		return
	}
	// An observation can never overwrite metadata written by another instance.
	f, err := os.OpenFile(filepath.Join(s.dmCache, id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_ = f.Close()
	}
}

func (s Session) saveDM(item Conversation) {
	if s.dmCache == "" || !dmPattern.MatchString(item.ID) || !userPattern.MatchString(item.User) {
		return
	}
	path := filepath.Join(s.dmCache, item.ID)
	row := dmCacheRow{User: item.User, Name: item.Name}
	if old, ok := readDMCacheRow(path); ok && old.User == row.User && (old == row || row.Name == "") {
		return
	}
	buf, err := json.Marshal(row)
	if err != nil || len(buf) > 4096 || os.MkdirAll(s.dmCache, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(s.dmCache, ".dm-")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(buf)
	if f.Close() == nil && writeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
}
