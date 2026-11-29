package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxAttachmentSize = 25 << 20
const MaxAttachments = 5

var fileIDPattern = regexp.MustCompile(`^F[A-Z0-9]{1,63}$`)

type Attachment struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type SharedFile struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Title string `json:"title,omitempty"`
}

type uploadTarget struct {
	path string
	info os.FileInfo
	file SharedFile
	size int64
}

func uploadURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	return u, err == nil && u.Scheme == "https" && u.Host == "files.slack.com" &&
		u.User == nil && u.Fragment == "" && strings.HasPrefix(u.Path, "/upload/")
}

// UploadAttachments shares all files and the optional comment in one Slack
// completion request. Failures before completion cannot publish a message.
func (c *Client) UploadAttachments(ctx context.Context, s Session, channel, root, comment string, files []Attachment) error {
	if !s.LoggedIn() {
		return errors.New("login first with :SlackBufWorkspace")
	}
	if !validConversationID(channel) || (root != "" && !tsPattern.MatchString(root)) {
		return errors.New("invalid Slack destination")
	}
	if len(files) < 1 || len(files) > MaxAttachments {
		return errors.New("attach 1–5 files")
	}
	if !utf8.ValidString(comment) || utf8.RuneCountInString(comment) > 4000 || strings.ContainsAny(comment, "\x00\r") {
		return errors.New("enter a comment of up to 4000 characters")
	}

	targets := make([]uploadTarget, len(files))
	for i, file := range files {
		if !utf8.ValidString(file.Name) || len(file.Name) == 0 || len(file.Name) > 255 ||
			strings.ContainsAny(file.Name, "/\\\x00\r\n") {
			return errors.New("invalid attachment name")
		}
		info, err := os.Lstat(file.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxAttachmentSize {
			return errors.New("attachment is unavailable or exceeds 25 MiB")
		}
		targets[i] = uploadTarget{path: file.Path, info: info, file: SharedFile{Title: file.Name}, size: info.Size()}
	}

	completed := make([]SharedFile, 0, len(files))
	for _, target := range targets {
		shared, err := c.upload(ctx, s, target)
		if err != nil {
			return err
		}
		completed = append(completed, shared)
	}
	body, err := json.Marshal(struct {
		Files   []SharedFile `json:"files"`
		Channel string       `json:"channel_id"`
		Root    string       `json:"thread_ts,omitempty"`
		Comment string       `json:"initial_comment,omitempty"`
	}{completed, channel, root, strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(comment)})
	if err != nil {
		return err
	}
	out, err := c.requestAuthenticated(ctx, http.MethodPost, "/api/files.completeUploadExternal", string(body), s, "application/json")
	if err != nil {
		var api apiError
		var limited rateLimited
		if errors.Is(err, errBrowserReauthorize) || errors.Is(err, errOAuthReauthorize) || errors.As(err, &limited) {
			return err
		}
		if errors.As(err, &api) {
			switch api {
			case "missing_scope", "channel_not_found", "not_in_channel", "invalid_arguments", "missing_argument",
				"invalid_channel", "invalid_thread_ts", "thread_not_found", "is_archived", "access_denied", "posting_to_general_channel_denied":
				return err
			}
		}
		return fmt.Errorf("%w (%v)", ErrPostUncertain, err)
	}
	ids := make(map[string]bool, len(out.Files))
	for _, f := range out.Files {
		ids[f.ID] = true
	}
	for _, f := range completed {
		if !ids[f.ID] {
			return ErrPostUncertain
		}
	}
	s.observeDM(channel)
	return nil
}

func (c *Client) upload(ctx context.Context, s Session, target uploadTarget) (SharedFile, error) {
	input, err := os.Open(target.path)
	if err != nil {
		return SharedFile{}, errors.New("attachment no longer available")
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !os.SameFile(info, target.info) || info.Size() != target.size {
		return SharedFile{}, errors.New("attachment changed before upload")
	}
	form := url.Values{"filename": {target.file.Title}, "length": {strconv.FormatInt(target.size, 10)}}
	out, err := c.requestSession(ctx, http.MethodPost, "/api/files.getUploadURLExternal", form.Encode(), s)
	if err != nil {
		var api apiError
		if errors.As(err, &api) && api == "missing_scope" {
			return SharedFile{}, errors.New("Slack did not permit uploads with this session; try reconnecting with :SlackBufWorkspace")
		}
		return SharedFile{}, err
	}
	u, ok := uploadURL(out.UploadURL)
	if !ok || !fileIDPattern.MatchString(out.FileID) {
		return SharedFile{}, errors.New("Slack returned an invalid upload destination")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), input)
	if err != nil {
		return SharedFile{}, errors.New("could not prepare attachment upload")
	}
	req.ContentLength = target.size
	req.Header.Set("Content-Type", "application/octet-stream")
	// No bearer token on the signed upload URL; never follow its redirects.
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return SharedFile{}, errors.New("attachment upload failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return SharedFile{}, fmt.Errorf("attachment upload HTTP %d", res.StatusCode)
	}
	return SharedFile{ID: out.FileID, Title: target.file.Title}, nil
}
