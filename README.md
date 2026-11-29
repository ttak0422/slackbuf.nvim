# slackbuf.nvim

**In development.** A Neovim Slack client for DMs, channels, and threads,
with a built-in workspace picker.

![SlackBuf thread view with a reply draft](assets/slackbuf.png)

## Requirements

- Neovim 0.11+
- [goda.vim](https://github.com/Shougo/goda.vim) v0.12.0
- The SlackBuf binary

## Install

With Nix, add this flake's default package to your Neovim plugins. It
uses the packaged SlackBuf binary and declares goda.vim as a dependency.

Without Nix, install SlackBuf and goda.vim with your plugin manager.
Put the SlackBuf binary on your PATH or set `vim.g.slackbuf_binary` to its path.
To build the binary from source, run `go install ./cmd/slackbuf` with Go 1.26+.

## Use

- On macOS, sign in to Slack desktop, then run `:SlackBuf` → **Discover
  signed-in Slack desktop workspaces**. Choose a workspace and allow the
  macOS Keychain prompt if shown. No Slack app registration or token entry is
  needed. The import reads the desktop session locally and keeps it in memory.
- `:SlackBuf` toggles SlackBuf in the current window. Run it in another
  window to open an independent conversation or thread. Use `Enter` to open a
  conversation, thread, or link under the cursor. Use `-` to go back and
  `:SlackBufSelect` to search conversations (optionally with Telescope).
- Type below the message divider and use `:w` or `:SlackBufSend` to
  send. To opt out of the prompt, set `vim.g.slackbuf_confirm_send = false`.
  Bulk saves do not send drafts with confirmation off.
- On macOS, use Insert-mode `<C-v>` below the divider to attach a copied
  image or file. Attachments appear as numbered labels in the draft. Delete
  a label to remove its attachment. Files are only sent on write.
- `R` refreshes the view. The focused conversation checks for new
  messages without rewriting an active draft. Set
  `vim.g.slackbuf_poll_interval = 0` to turn off automatic refresh.

Reactions appear next to the message time as `:name:`, with counts shown
only above one. Set a custom glyph by Slack reaction name:

```lua
require("slackbuf").setup({ reactions = { ["+1"] = "👍", team_stamp = "★" } })
```

### Authentication

`:SlackBufWorkspace` switches workspaces or authentication methods. Choose
the desktop session for personal use, or **Authorize with official Slack OAuth**
for an approved Slack app. The unofficial session route can stop working after
Slack updates. Never put browser credentials in configuration or chat.
`:SlackBufWorkspace!` enters an existing session for memory-only use.

#### Official OAuth

1. Create or use an approved Slack app. Enable
   [PKCE](https://docs.slack.dev/authentication/using-pkce/) and register
   `http://localhost:9876/slack/callback` as an OAuth redirect URL.
2. Add these **user token scopes** (no bot scopes):
   `im:read`, `im:history`, `channels:read`, `channels:history`, `groups:read`,
   `groups:history`, `users:read`, `chat:write`, `files:write`.
3. Set `vim.g.slackbuf_oauth_client_id` or `SLACKBUF_OAUTH_CLIENT_ID` to the
   public Client ID. Run `:SlackBuf` and authorize in your browser. In
   OAuth-only mode, the browser opens directly when you are signed out.

Set `vim.g.slackbuf_auth_mode` to `"session"` or `"oauth"` to choose only that
flow in the editor. The default is `"both"`. To disable session authentication
in both the editor and the CLI, launch Neovim with `SLACKBUF_AUTH_MODE=oauth`
in its environment. This setting takes precedence over the editor setting.
OAuth needs no client secret and sends no desktop cookie; access and refresh
tokens stay in the CLI's memory. After restarting Neovim, authorize again.
Slack controls app approval, access, rate limits and how OAuth posts are
identified. To revoke the Slack app's grant, use Slack's app settings;
`:SlackBufLogout` only clears local state.

On macOS the desktop picker shows the installation for each workspace. After
connecting, the workspace title includes the user ID verified by Slack.
Previously saved browser sessions appear by workspace ID. Selecting one reads
its Keychain entry; logging out of that session removes the entry.
SlackBuf exits at startup when Go HTTP/2 header tracing is enabled. Disable
the HTTP/2 debug setting in `GODEBUG` and restart Neovim to connect.

## Develop

See [the architecture decision records](docs/adr) for design rationale.

`nix develop` sets up the local Git hook. Run `prek run --all-files` for
lint and formatting, or `nix flake check -L` to include Go and Neovim
tests. For a checkout with untracked files, use `nix flake check -L path:.`.

The tests use synthetic Slack data and do not contact a real workspace.

## License

[MIT](LICENSE)
