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

Use your approved Slack app's public Client ID, then run `:SlackBuf` to sign in. The sample does not load your usual
Neovim configuration and keeps its SlackBuf state separate. From a checkout,
use `nix run .#sample`. The sample defaults to OAuth; on macOS you can
explicitly choose `SLACKBUF_AUTH_MODE=session` to use the existing desktop
session flow, which can access SlackBuf's macOS Keychain entries.

## Use

Run `:SlackBuf` to connect and open the conversation list in the current
window. Run it again to hide the view, or in another window to open a
separate view. See [authentication setup](docs/authentication.md) for sign-in.

- **Browse:** `Enter` opens a conversation, thread, or link. `-` goes back,
  `n` loads older conversation messages, and `R` refreshes.
- **Find:** `:SlackBufSelect` searches conversations. In the conversation
  list, `N` starts a DM and `W` switches workspaces.
- **Send:** Type below the divider and use `:w`. On macOS, press `<C-v>`
  in Insert mode to attach a copied image or file.

See [usage details](docs/usage.md) for unread indicators, draft behavior,
and configuration.

## Develop

See [the architecture decision records](docs/adr) for design rationale.

`nix develop` sets up the local Git hook. Run `prek run --all-files` for
lint and formatting, or `nix flake check -L` to include Go and Neovim
tests. For a checkout with untracked files, use `nix flake check -L path:.`.

The tests use synthetic Slack data and do not contact a real workspace.

## License

[MIT](LICENSE)
