# slackbuf.nvim

**In development.** A Neovim Slack client for DMs, channels, and threads,
using the public Slack Web API.

![SlackBuf thread view with a reply draft](assets/slackbuf.png)

## Requirements

- Neovim 0.11+
- [goda.vim v0.12.0](https://github.com/Shougo/goda.vim) on Neovim's runtime path.
  SlackBuf uses it to communicate with its backend.
- The SlackBuf binary
- Go 1.26+ if building the binary without Nix

## Install

With Nix, add this flake's default package to your Neovim plugins. It
includes both goda.vim and the SlackBuf binary.

Without Nix, add SlackBuf and goda.vim to your runtime path, then run
`go install ./cmd/slackbuf`. Put the binary on your PATH or set
`vim.g.slackbuf_binary` to its path.

## Use

- Run `:SlackBuf`. On first use, follow the prompt to create a workspace
  Slack app from the supplied manifest, enter its public Client ID, and
  authorize it in your browser. macOS stores tokens in Keychain.
- `:SlackBuf` toggles the conversation list. Use `Enter` to open a
  conversation or thread, `-` to go back, and `:SlackBufSelect` to
  search conversations (optionally with Telescope).
- Type below the message divider and use `:w` or `:SlackBufSend` to
  send. To opt out of the prompt, set `vim.g.slackbuf_confirm_send = false`.
  Bulk saves do not send drafts with confirmation off.
- `R` refreshes the view. The focused conversation checks for new
  messages without rewriting an active draft. Set
  `vim.g.slackbuf_poll_interval = 0` to turn off automatic refresh.

## Develop

`nix develop` sets up the local Git hook. Run `prek run --all-files` for
lint and formatting, or `nix flake check -L` to include Go and Neovim
tests. For a checkout with untracked files, use `nix flake check -L path:.`.

The tests use synthetic Slack data and do not contact a real workspace.

## License

[MIT](LICENSE)
