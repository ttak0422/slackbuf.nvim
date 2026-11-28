package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Shougo/goda.vim/host"
	"github.com/Shougo/goda.vim/sdk"
	"github.com/ttak0422/slackbuf.nvim/core"
)

// Distributors may set this public OAuth client identifier at build time.
var oauthClientID string

const browserAccount = "browser-session" // Not an OAuth Keychain account.

func clientID() string {
	if value := strings.TrimSpace(os.Getenv("SLACKBUF_CLIENT_ID")); value != "" {
		return value
	}
	return oauthClientID
}

type adapter struct {
	client     *core.Client
	vault      credentialVault
	account    string
	persisted  bool
	mu         sync.Mutex
	session    core.Session
	generation uint64
	stopLogin  context.CancelFunc
	listID     int
	stopList   context.CancelFunc
}

func (*adapter) Name() string       { return "slackbuf" }
func (*adapter) ScriptVersion() int { return 14 }

func (a *adapter) reset() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	account := a.account
	a.generation++
	if a.stopLogin != nil {
		a.stopLogin()
		a.stopLogin = nil
	}
	if a.stopList != nil {
		a.stopList()
		a.listID, a.stopList = 0, nil
	}
	a.session, a.account, a.persisted = core.Session{}, "", false
	return account
}

// Closing Neovim clears memory, not the saved session.
func (a *adapter) Close(_ context.Context) error { a.reset(); return nil }

func (a *adapter) Handlers() map[string]sdk.Handler {
	return map[string]sdk.Handler{
		"login":                a.login,
		"login_browser":        a.loginBrowser,
		"browser_workspaces":   a.browserWorkspaces,
		"desktop_workspaces":   a.desktopWorkspaces,
		"login_desktop":        a.loginDesktop,
		"login_profile":        a.loginProfile,
		"resume":               a.resume,
		"setup":                a.setup,
		"history":              a.history,
		"delta":                a.delta,
		"avatars":              a.avatars,
		"thread":               a.thread,
		"post":                 a.post,
		"conversations":        a.conversations,
		"cancel_conversations": a.cancelConversations,
		"logout":               a.logout,
	}
}

func (a *adapter) logout(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var configuredID string
	if err := sdk.DecodeArgs(args, &id, &configuredID); err != nil {
		return nil, err
	}
	account := a.reset()
	if account == "" {
		account = configuredID
	}
	if account == "" {
		account = clientID()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if a.vault != nil && (core.ValidClientID(account) || strings.HasPrefix(account, "browser-T")) {
			if err := a.vault.withLock(ctx, account, func(entry credentialEntry) error { return entry.remove(ctx) }); err != nil {
				_ = h.Notify(context.Background(), "slackbuf#event", id, "logout_error", err.Error())
				return
			}
		}
		_ = h.Notify(context.Background(), "slackbuf#event", id, "logged_out", "")
	}()
	return nil, nil
}

func (a *adapter) setup(ctx context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	return nil, h.Notify(ctx, "slackbuf#event", id, "setup_required", core.AppManifest())
}

func (a *adapter) login(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var configuredID string
	if err := sdk.DecodeArgs(args, &id, &configuredID); err != nil {
		return nil, err
	}

	if configuredID == "" {
		configuredID = clientID()
	}
	if configuredID == "" {
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "setup_required", core.AppManifest())
	}

	a.mu.Lock()
	if a.stopLogin != nil {
		a.mu.Unlock()
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_error", "Login is already open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	a.stopLogin = cancel
	a.session, a.account, a.persisted = core.Session{}, configuredID, false
	a.generation++
	generation := a.generation
	a.mu.Unlock()

	go func() {
		defer cancel()
		session, err := a.client.Login(ctx, configuredID, func(u string) error {
			return h.Notify(ctx, "slackbuf#event", id, "authorize", u)
		})
		var saveErr error
		if err == nil && a.vault != nil {
			saveErr = a.vault.withLock(ctx, configuredID, func(entry credentialEntry) error {
				if !a.isCurrent(generation) {
					return context.Canceled
				}
				return entry.save(ctx, session)
			})
		}
		a.mu.Lock()
		if generation != a.generation {
			a.mu.Unlock()
			return
		}
		a.stopLogin = nil
		if err == nil {
			a.session, a.persisted = session, a.vault != nil && saveErr == nil
		}
		a.mu.Unlock()
		if err != nil {
			_ = h.Notify(context.Background(), "slackbuf#event", id, "login_error", err.Error())
		} else {
			if saveErr != nil {
				_ = h.Notify(context.Background(), "slackbuf#event", id, "login_warning", "Signed in, but could not save the session to Keychain.")
			}
			_ = h.Notify(context.Background(), "slackbuf#event", id, "logged_in", session.Workspace)
		}
	}()
	return nil, nil
}

func (a *adapter) loginBrowser(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var token, cookie string
	var save bool
	if err := sdk.DecodeArgs(args, &id, &token, &cookie, &save); err != nil {
		return nil, errors.New("invalid browser login request")
	}
	return a.beginBrowserLogin(h, id, func(ctx context.Context) (core.Session, bool, error) {
		session, err := a.client.LoginBrowser(ctx, token, cookie)
		if err != nil || !save || a.vault == nil {
			if err == nil && save && a.vault == nil {
				_ = h.Notify(ctx, "slackbuf#event", id, "login_warning", "No credential vault is available; this session will not be saved.")
			}
			return session, false, err
		}
		root, saveErr := profileRoot()
		if saveErr == nil {
			saveErr = a.vault.withLock(ctx, profileAccount(session.Workspace.ID), func(entry credentialEntry) error {
				if err := recordProfile(root, session.Workspace.ID); err != nil {
					return err
				}
				return entry.save(ctx, session)
			})
		}
		if saveErr != nil {
			_ = h.Notify(ctx, "slackbuf#event", id, "login_warning", "Signed in, but could not save the browser session to Keychain.")
		}
		return session, saveErr == nil, nil
	})
}

func (a *adapter) beginBrowserLogin(h sdk.Host, id int, connect func(context.Context) (core.Session, bool, error)) (any, error) {
	a.mu.Lock()
	if a.stopLogin != nil {
		a.mu.Unlock()
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_error", "Login is already open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserLoginTimeout)
	a.stopLogin = cancel
	if a.stopList != nil {
		a.stopList()
		a.listID, a.stopList = 0, nil
	}
	a.session, a.account, a.persisted = core.Session{}, browserAccount, false
	a.generation++
	generation := a.generation
	a.mu.Unlock()
	go func() {
		defer cancel()
		session, saved, err := connect(ctx)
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

func (a *adapter) resume(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	var account string
	if err := sdk.DecodeArgs(args, &id, &account); err != nil {
		return nil, err
	}
	if account == "" {
		account = clientID()
	}
	if a.vault == nil || !core.ValidClientID(account) {
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_needed", "")
	}
	a.mu.Lock()
	if a.stopLogin != nil {
		a.mu.Unlock()
		return nil, h.Notify(context.Background(), "slackbuf#event", id, "login_error", "Login is already open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.stopLogin = cancel
	a.generation++
	generation := a.generation
	a.session, a.account, a.persisted = core.Session{}, account, true
	a.mu.Unlock()
	go func() {
		defer cancel()
		session, err := a.resolveSession(ctx, generation)
		a.mu.Lock()
		current := generation == a.generation
		if current {
			a.stopLogin = nil
		}
		a.mu.Unlock()
		if !current {
			return
		}
		kind, value := "logged_in", any(session.Workspace)
		if errors.Is(err, errNoCredential) || errors.Is(err, core.ErrReauthorize) {
			kind, value = "login_needed", ""
		} else if err != nil {
			kind, value = "login_error", err.Error()
		}
		_ = h.Notify(context.Background(), "slackbuf#event", id, kind, value)
	}()
	return nil, nil
}

// Re-read the saved entry under a cross-process lock before refreshing. Slack
// refresh tokens are single-use; never reuse an older in-memory copy.
func (a *adapter) resolveSession(ctx context.Context, generation uint64) (core.Session, error) {
	a.mu.Lock()
	if generation != a.generation {
		a.mu.Unlock()
		return core.Session{}, context.Canceled
	}
	session, account, persisted := a.session, a.account, a.persisted
	if !persisted || a.vault == nil {
		// Serialize refreshes of in-memory-only sessions as well.
		defer a.mu.Unlock()
		if session.NeedsRefresh(time.Now()) {
			refreshed, err := a.client.Refresh(ctx, account, session)
			if err != nil {
				return core.Session{}, err
			}
			session, a.session = refreshed, refreshed
		}
		return session, nil
	}
	a.mu.Unlock()
	if session.LoggedIn() && !session.NeedsRefresh(time.Now()) {
		return session, nil
	}
	err := a.vault.withLock(ctx, account, func(entry credentialEntry) error {
		if !a.isCurrent(generation) {
			return context.Canceled
		}
		saved, err := entry.load(ctx)
		if err != nil {
			return err
		}
		if saved.NeedsRefresh(time.Now()) {
			saved, err = a.client.Refresh(ctx, account, saved)
			if err != nil {
				return err
			}
			// The refresh credential has already been consumed. Finish the
			// save even if the initiating editor request just timed out.
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if err = entry.save(saveCtx, saved); err != nil {
				return err
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if generation != a.generation {
			return context.Canceled
		}
		session, a.session = saved, saved
		return nil
	})
	return session, err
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
		session, err := a.resolveSession(ctx, generation)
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
	if a.listID == id && a.stopList != nil {
		a.stopList()
		a.listID, a.stopList = 0, nil
	}
	return nil, nil
}

func (a *adapter) conversations(_ context.Context, h sdk.Host, args []any) (any, error) {
	var id int
	if err := sdk.DecodeArgs(args, &id); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.mu.Lock()
	if a.stopList != nil {
		a.stopList()
	}
	generation := a.generation
	a.listID, a.stopList = id, cancel
	a.mu.Unlock()
	go func() {
		defer cancel()
		defer func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.listID == id {
				a.listID, a.stopList = 0, nil
			}
		}()
		active := func() bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			return generation == a.generation && a.listID == id
		}
		session, err := a.resolveSession(ctx, generation)
		var list core.ConversationList
		if err == nil {
			list, err = a.client.StreamConversations(ctx, session, func(delta core.ConversationList) {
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
			_ = h.Notify(context.Background(), "slackbuf#event", id, "conversations", list)
		}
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
		session, err := a.resolveSession(ctx, generation)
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
		session, err := a.resolveSession(ctx, generation)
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
		session, err := a.resolveSession(ctx, generation)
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
		session, err := a.resolveSession(ctx, generation)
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

func main() { host.Main(&adapter{client: core.New(), vault: defaultVault()}) }
