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

## Try it with Nix

```sh
SLACKBUF_OAUTH_CLIENT_ID=YOUR_CLIENT_ID nix run github:ttak0422/slackbuf.nvim#sample
```

Use your approved Slack app's public Client ID, then
run `:SlackBuf` in the sample to sign in. The sample does not load your usual
Neovim configuration and keeps its SlackBuf state separate. From a checkout,
use `nix run .#sample`. The sample defaults to OAuth; on macOS you can
explicitly choose `SLACKBUF_AUTH_MODE=session` to use the existing desktop
session flow, which can access SlackBuf's macOS Keychain entries.

## Use

- `:SlackBuf` toggles SlackBuf in the current window. Run it in another
  window to open an independent conversation or thread. Use `Enter` to open a
  conversation, thread, or link under the cursor. Use `-` to go back and
  `:SlackBufSelect` to search conversations (optionally with Telescope).
  The list shows DMs with message activity. Use `N` from the conversation
  list or `:SlackBufNewDM` to look up a person and open a draft. Use
  `:SlackBufSelect!` to include existing DMs even if Slack omits their activity
  or leaves their recipient out of the workspace directory. A `●` marks
  unread channels or DMs when Slack reports enough information. A reply
  count shows `● Unread` when Slack reports unread replies. Session mode
  can also read a bounded workspace-wide snapshot using an undocumented
  Slack method. It retains only short-lived thread metadata in memory,
  never makes a request per thread, and hides the marker when unread
  state is unknown.
  Confirmed DM IDs and display names are cached per account under
  `$XDG_STATE_HOME/slackbuf/dm` (default `~/.local/state/slackbuf/dm`).
  Joined channel names and IDs are cached under the same state directory in
  `channels`. SlackBuf shows the cached list while fetching a fresh snapshot.
  Neither cache includes message contents, unread state, or credentials.
- The conversation or thread heading stays at the top after its first line
  scrolls out of view. Set `vim.g.slackbuf_sticky_heading = false` before
  opening SlackBuf to disable it.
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

Run `:SlackBuf` to connect. Choose a signed-in Slack desktop workspace on
macOS, or use Slack’s supported OAuth flow with an approved app. Set
`vim.g.slackbuf_auth_mode` to `"session"`, `"oauth"`, or `"both"` (default).
See [authentication setup](docs/authentication.md).

## Develop

See [the architecture decision records](docs/adr) for design rationale.

`nix develop` sets up the local Git hook. Run `prek run --all-files` for
lint and formatting, or `nix flake check -L` to include Go and Neovim
tests. For a checkout with untracked files, use `nix flake check -L path:.`.

The tests use synthetic Slack data and do not contact a real workspace.

## License

[MIT](LICENSE)
