package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Shougo/goda.vim/host"
	"github.com/Shougo/goda.vim/sdk"
	"github.com/ttak0422/slackbuf.nvim/core"
)

type listRequest struct{ cancel context.CancelFunc }

type adapter struct {
	client     *core.Client
	vault      credentialVault
	authMode   string
	account    string
	mu         sync.Mutex
	session    core.Session
	generation uint64
	stopLogin  context.CancelFunc
	lists      map[int]*listRequest
}

func (*adapter) Name() string       { return "slackbuf" }
func (*adapter) ScriptVersion() int { return 19 }

func (a *adapter) reset() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	account := a.account
	a.generation++
	if a.stopLogin != nil {
		a.stopLogin()
		a.stopLogin = nil
	}
	for _, request := range a.lists {
		request.cancel()
	}
	clear(a.lists)
	a.session, a.account = core.Session{}, ""
	return account
}

// Closing Neovim clears memory, not the saved session.
func (a *adapter) Close(_ context.Context) error { a.reset(); return nil }

func (a *adapter) Handlers() map[string]sdk.Handler {
	handlers := map[string]sdk.Handler{
		"login_oauth":          a.loginOAuth,
		"browser_workspaces":   a.browserWorkspaces,
		"desktop_workspaces":   a.desktopWorkspaces,
		"login_desktop":        a.loginDesktop,
		"login_profile":        a.loginProfile,
		"history":              a.history,
		"delta":                a.delta,
		"avatars":              a.avatars,
		"thread":               a.thread,
		"post":                 a.post,
		"conversations":        a.conversations,
		"conversations_all":    a.allConversations,
		"dm_people":            a.dmPeople,
		"open_dm":              a.openDM,
		"cancel_conversations": a.cancelConversations,
		"logout":               a.logout,
	}
	// Environment policy applies in the Go process as well as the picker.
	if a.authMode == "oauth" {
		for _, method := range []string{"browser_workspaces", "desktop_workspaces", "login_desktop", "login_profile"} {
			delete(handlers, method)
		}
	} else if a.authMode == "session" {
		delete(handlers, "login_oauth")
	}
	return handlers
}

func (a *adapter) logout(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	account := a.reset()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if a.vault != nil && account != "" {
			if err := a.vault.withLock(ctx, account, func(entry credentialEntry) error {
				if err := entry.remove(ctx); err != nil {
					return err
				}
				return removeProfileIndex(strings.TrimPrefix(account, "browser-"))
			}); err != nil {
				_ = h.Notify(context.Background(), "slackbuf#event", id, "logout_error", err.Error())
				return
			}
		}
		_ = h.Notify(context.Background(), "slackbuf#event", id, "logged_out", "")
	}()
	return nil, nil
}

func (a *adapter) loginOAuth(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var clientID string
	if err := sdk.DecodeArgs(args, &id, &clientID); err != nil || !core.ValidOAuthClientID(clientID) {
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_error", "Set the public Slack app client ID before authorizing")
	}
	return a.beginLogin(h, id, 3*time.Minute, func(ctx context.Context) (core.Session, bool, error) {
		s, err := a.client.LoginOAuth(ctx, clientID, func(authorizationURL string) error {
			return h.Notify(ctx, "slackbuf#event", id, "oauth_url", authorizationURL)
		})
		return s, false, err
	})
}

func (a *adapter) beginBrowserLogin(h sdk.Host, id int, connect func(context.Context) (core.Session, bool, error)) (any, error) {
	return a.beginLogin(h, id, browserLoginTimeout, connect)
}

func (a *adapter) beginLogin(h sdk.Host, id int, timeout time.Duration, connect func(context.Context) (core.Session, bool, error)) (any, error) {
	a.mu.Lock()
	if a.stopLogin != nil {
		a.mu.Unlock()
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_error", "Login is already open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	a.stopLogin = cancel
	for _, request := range a.lists {
		request.cancel()
	}
	clear(a.lists)
	a.session, a.account = core.Session{}, ""
	a.generation++
	generation := a.generation
	a.mu.Unlock()
	go func() {
		defer cancel()
		session, saved, err := connect(ctx)
		if err == nil {
			if root, stateErr := stateRoot(); stateErr == nil {
				session.EnableCatalogCache(root)
			}
		}
		a.mu.Lock()
		if generation != a.generation {
			a.mu.Unlock()
			return
		}
		a.stopLogin = nil
		if err == nil {
			a.session = session
			if saved {
				a.account = profileAccount(session.Workspace.ID)
			}
		}
		a.mu.Unlock()
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "login_error", err.Error())
		} else {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "logged_in", session.Workspace)
		}
	}()
	return nil, nil
}

func (a *adapter) isCurrent(generation uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return generation == a.generation
}

func (a *adapter) resolveSession(generation uint64) (core.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if generation != a.generation {
		return core.Session{}, context.Canceled
	}
	return a.session, nil
}

func (a *adapter) history(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var dm, cursor string
	if err := sdk.DecodeArgs(args, &id, &dm, &cursor); err != nil {
		return nil, err
	}
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		session, err := a.resolveSession(generation)
		var page core.MessagePage
		if err == nil {
			page, err = a.client.HistoryPage(ctx, session, dm, cursor)
		}
		a.mu.Lock()
		current := generation == a.generation
		a.mu.Unlock()
		if !current {
			return
		}
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "history_error", err.Error())
		} else {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "history", page)
		}
	}()
	return nil, nil
}

func (a *adapter) cancelConversations(_ context.Context, _ sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if request := a.lists[id]; request != nil {
		request.cancel()
		delete(a.lists, id)
	}
	return nil, nil
}

type streamCatalog func(context.Context, core.Session, func(core.ConversationList)) (core.ConversationList, error)

func (a *adapter) conversations(_ context.Context, h sdk.Host, args []any) (any, error) {
	return a.catalog(h, args, 20*time.Second, a.client.SnapshotConversations, false)
}

func (a *adapter) allConversations(_ context.Context, h sdk.Host, args []any) (any, error) {
	return a.catalog(h, args, 20*time.Second, a.client.StreamAllConversations, false)
}

func (a *adapter) dmPeople(_ context.Context, h sdk.Host, args []any) (any, error) {
	return a.catalog(h, args, 3*time.Minute, a.client.StreamPeople, true)
}

func (a *adapter) catalog(h sdk.Host, args []any, timeout time.Duration, stream streamCatalog, pagesOnly bool) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	return a.browse(id, timeout, func(ctx context.Context, session core.Session, err error, active func() bool) {
		var list core.ConversationList
		if err == nil {
			list, err = stream(ctx, session, func(delta core.ConversationList) {
				if active() {
					_ = h.Notify(context.Background(), "slackbuf#event", id, "conversations_page", delta)
				}
			})
		}
		if !active() {
			return
		}
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "conversations_error", err.Error())
		} else {
			if pagesOnly {
				// Directory pages are already delivered; never resend a huge
				// workspace in a single RPC frame.
				list = core.ConversationList{Items: []core.Conversation{}}
			}
			_ = h.Notify(context.Background(), "slackbuf#event", id, "conversations", list)
		}
	})
}

func (a *adapter) openDM(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var user string
	if err := sdk.DecodeArgs(args, &id, &user); err != nil {
		return nil, err
	}
	return a.browse(id, 15*time.Second, func(ctx context.Context, session core.Session, err error, active func() bool) {
		var dm core.Conversation
		if err == nil {
			dm, err = a.client.OpenDM(ctx, session, user)
		}
		if !active() {
			return
		}
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "dm_open_error", err.Error())
		} else {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "dm_opened", dm)
		}
	})
}

func (a *adapter) browse(id int, timeout time.Duration, run func(context.Context, core.Session, error, func() bool)) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	a.mu.Lock()
	if a.lists == nil {
		a.lists = make(map[int]*listRequest)
	}
	if a.lists[id] != nil {
		a.mu.Unlock()
		cancel()
		return nil, errors.New("duplicate Slack browsing request ID")
	}
	generation := a.generation
	request := &listRequest{cancel: cancel}
	a.lists[id] = request
	a.mu.Unlock()
	go func() {
		defer cancel()
		defer func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.lists[id] == request {
				delete(a.lists, id)
			}
		}()
		active := func() bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			return generation == a.generation && a.lists[id] == request
		}
		session, err := a.resolveSession(generation)
		run(ctx, session, err, active)
	}()
	return nil, nil
}

func (a *adapter) delta(_ context.Context, h sdk.Host, args []any) (any, error) {
	var seq int
	var id, root, oldest, cursor string
	if err := sdk.DecodeArgs(args, &seq, &id, &root, &oldest, &cursor); err != nil {
		return nil, err
	}
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		session, err := a.resolveSession(generation)
		var page core.MessagePage
		if err == nil {
			page, err = a.client.DeltaPage(ctx, session, id, root, oldest, cursor)
		}
		if !a.isCurrent(generation) {
			return
		}
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", seq, "delta_error", err.Error())
		} else {
			_ = h.Notify(context.Background(), "slackbuf#event", seq, "delta", page)
		}
	}()
	return nil, nil
}

func (a *adapter) thread(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var dm, root, cursor string
	if err := sdk.DecodeArgs(args, &id, &dm, &root, &cursor); err != nil {
		return nil, err
	}
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		session, err := a.resolveSession(generation)
		var page core.MessagePage
		if err == nil {
			page, err = a.client.Thread(ctx, session, dm, root, cursor)
		}
		if !a.isCurrent(generation) {
			return
		}
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "thread_error", err.Error())
			return
		}
		_ = h.Notify(context.Background(), "slackbuf#event", id, "thread", page)
	}()
	return nil, nil
}

func (a *adapter) avatars(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var authors []core.AvatarAuthor
	if err := sdk.DecodeArgs(args, &id, &authors); err != nil {
		return nil, err
	}
	if len(authors) > core.AvatarBatchLimit {
		return nil, errors.New("too many Slack avatars requested")
	}
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		defer cancel()
		faces := map[string]core.Avatar{}
		session, err := a.resolveSession(generation)
		if err == nil {
			seen := map[string]bool{}
			var wg sync.WaitGroup
			var facesMu sync.Mutex
			slots := make(chan struct{}, 4)
			for _, author := range authors {
				key := author.Key()
				if key == "" || seen[key] || ctx.Err() != nil || !a.isCurrent(generation) {
					continue
				}
				seen[key] = true
				slots <- struct{}{}
				wg.Go(func() {
					defer func() { <-slots }()
					if ctx.Err() != nil || !a.isCurrent(generation) {
						return
					}
					imgCtx, done := context.WithTimeout(ctx, 6*time.Second)
					defer done()
					face, err := a.client.Avatar(imgCtx, session, author)
					if err == nil {
						facesMu.Lock()
						faces[key] = face
						facesMu.Unlock()
					}
				})
			}
			wg.Wait()
		}
		if a.isCurrent(generation) {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "avatars", faces)
		}
	}()
	return nil, nil
}

func (a *adapter) post(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var dm, root, text string
	var files []core.Attachment
	if err := sdk.DecodeArgs(args, &id, &dm, &root, &text, sdk.Optional(&files)); err != nil {
		return nil, err
	}
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	go func() {
		timeout := 25 * time.Second
		if len(files) > 0 {
			timeout = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		session, err := a.resolveSession(generation)
		var posted core.Posted
		if err == nil && a.isCurrent(generation) {
			if len(files) > 0 {
				err = a.client.UploadAttachments(ctx, session, dm, root, text, files)
			} else {
				posted, err = a.client.PostMessage(ctx, session, dm, root, text)
			}
		}
		if !a.isCurrent(generation) {
			return
		}
		if err != nil {
			kind := "post_error"
			if errors.Is(err, core.ErrPostUncertain) {
				kind = "post_uncertain"
			}
			_ = h.Notify(context.Background(), "slackbuf#event", id, kind, err.Error())
			return
		}
		if len(files) > 0 {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "attachments_posted", nil)
			return
		}
		_ = h.Notify(context.Background(), "slackbuf#event", id, "posted", posted)
	}()
	return nil, nil
}

func main() {
	// Mirror net/http's startup substring checks before accepting any session RPC.
	debug := os.Getenv("GODEBUG")
	if strings.Contains(debug, "http2debug=1") || strings.Contains(debug, "http2debug=2") {
		fmt.Fprintln(os.Stderr, "slackbuf: disable GODEBUG HTTP/2 header tracing and restart Neovim")
		os.Exit(1)
	}
	mode := os.Getenv("SLACKBUF_AUTH_MODE")
	if mode != "" && mode != "both" && mode != "oauth" && mode != "session" {
		fmt.Fprintln(os.Stderr, "slackbuf: SLACKBUF_AUTH_MODE must be both, oauth or session")
		os.Exit(1)
	}
	var vault credentialVault
	if mode != "oauth" {
		vault = defaultVault()
	}
	host.Main(&adapter{client: core.New(), vault: vault, authMode: mode})
}
