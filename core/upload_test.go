package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uploadTransport func(*http.Request) (*http.Response, error)

func (fn uploadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestAttachmentUpload(t *testing.T) {
	for _, mode := range []string{"success", "bad_url", "failed_bytes", "uncertain"} {
		t.Run(mode, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "staged")
			if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
			steps := []string{}
			client := New()
			client.http.Transport = uploadTransport(func(r *http.Request) (*http.Response, error) {
				steps = append(steps, r.URL.Path)
				response, code := "", 200
				switch r.URL.Path {
				case "/api/files.getUploadURLExternal":
					if err := r.ParseForm(); err != nil || r.Form.Get("filename") != "example.png" || r.Form.Get("length") != "4" {
						t.Fatalf("wrong upload metadata: %v", r.Form)
					}
					u := "https://files.slack.com/upload/v1/example"
					if mode == "bad_url" {
						u = "https://files.slack.com.example.invalid/upload/v1/example"
					}
					response = fmt.Sprintf(`{"ok":true,"file_id":"F123","upload_url":%q}`, u)
				case "/upload/v1/example":
					if r.Header.Get("Authorization") != "" || r.URL.Host != "files.slack.com" {
						t.Fatal("signed upload must not send credentials")
					}
					b, err := io.ReadAll(r.Body)
					if err != nil || string(b) != "data" || r.ContentLength != 4 {
						t.Fatal("invalid bytes")
					}
					if mode == "failed_bytes" {
						code = 503
					}
				case "/api/files.completeUploadExternal":
					var payload struct {
						Files   []SharedFile `json:"files"`
						Channel string       `json:"channel_id"`
						Root    string       `json:"thread_ts"`
						Comment string       `json:"initial_comment"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Channel != "D123" ||
						payload.Root != "7.000001" || payload.Comment != "hello &lt;@U123&gt;" ||
						len(payload.Files) != 1 || payload.Files[0].ID != "F123" || payload.Files[0].Title != "example.png" {
						t.Fatalf("wrong completion: %+v", payload)
					}
					response = `{"ok":true,"files":[{"id":"F123"}]}`
					if mode == "uncertain" {
						code = 503
					}
				default:
					t.Fatalf("unexpected destination %s", r.URL)
				}
				if r.URL.Host == "slack.com" && r.Header.Get("Authorization") != "Bearer xoxc-example" {
					t.Fatal("Slack API request missing authentication")
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(response))}, nil
			})
			s := Session{token: "xoxc-example", cookie: "session-fixture", Workspace: Workspace{ID: "T123"}}
			err := client.UploadAttachments(context.Background(), s, "D123", "7.000001", "hello <@U123>", []Attachment{{Name: "example.png", Path: file}})
			wantSteps := map[string]int{"success": 3, "bad_url": 1, "failed_bytes": 2, "uncertain": 3}[mode]
			if (err == nil) != (mode == "success") || errors.Is(err, ErrPostUncertain) != (mode == "uncertain") || len(steps) != wantSteps {
				t.Fatalf("steps %v, result %v", steps, err)
			}
		})
	}
}
