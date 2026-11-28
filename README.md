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
  conversation or thread, `-` to go back, and `:SlackBufSelect` to
  search conversations (optionally with Telescope).
- Type below the message divider and use `:w` or `:SlackBufSend` to
  send. To opt out of the prompt, set `vim.g.slackbuf_confirm_send = false`.
  Bulk saves do not send drafts with confirmation off.
- On macOS, use Insert-mode `<C-v>` below the divider to attach a copied
  image or file. Attachments appear as numbered labels in the draft. Delete
  a label to remove its attachment. Files are only sent on write.
- `R` refreshes the view. The focused conversation checks for new
  messages without rewriting an active draft. Set
  `vim.g.slackbuf_poll_interval = 0` to turn off automatic refresh.

Reactions appear next to the message time. Common names have built-in
glyphs, others display as `:name:`, and counts are shown only above one.
Override or add a glyph by Slack reaction name:

```lua
require("slackbuf").setup({ reactions = { ["+1"] = ":+1:", team_stamp = "★" } })
```

### Authentication

`:SlackBufWorkspace` opens the workspace picker again. This unofficial
authentication can stop working after changes to Slack desktop or its API.
Never put browser credentials in configuration or chat. For memory-only entry, run
`:SlackBufWorkspace!`. The previous Slack app login is no longer supported;
choose a workspace again after updating.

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
