# slackbuf.nvim

Read Slack channels and DMs, follow threads, and reply from a Neovim buffer.
SlackBuf is in development.

![SlackBuf thread view with a reply draft](assets/slackbuf.png)

## Try it with Nix

The sample launches Neovim with its own configuration and SlackBuf state.

1. Replace `YOUR_CLIENT_ID` with your approved Slack app's public Client ID.
   See [OAuth app setup](docs/authentication.md#registering-a-slack-app-for-oauth) if you need one.

   ```sh
   SLACKBUF_OAUTH_CLIENT_ID=YOUR_CLIENT_ID nix run github:ttak0422/slackbuf.nvim#sample
   ```

2. Run `:SlackBuf` in Neovim and approve access in your browser.
3. Return to Neovim and press `Enter` on a channel or DM to read it.
   To reply, type below the divider and run `:w`.

<details>
<summary>Try the sample with Slack desktop on macOS</summary>

If you're signed in to Slack desktop, launch the sample in session mode.
Run `:SlackBuf` and choose a workspace. macOS may prompt for access to
SlackBuf's Keychain entries.

```sh
SLACKBUF_AUTH_MODE=session nix run github:ttak0422/slackbuf.nvim#sample
```

</details>

## Install in your Neovim configuration

SlackBuf requires Neovim 0.11+.

- **With Nix**, add this flake's default package to your Neovim plugins.
  It includes the `slackbuf` binary and pulls in goda.vim.
- **With a plugin manager**, install `ttak0422/slackbuf.nvim` and
  [goda.vim v0.12.0](https://github.com/Shougo/goda.vim). From the SlackBuf
  checkout, build the binary with `go install ./cmd/slackbuf` (Go 1.26+).
  Put `slackbuf` on your `PATH` or set `vim.g.slackbuf_binary` to its full path.

Follow the [authentication guide](docs/authentication.md) to connect via
OAuth or Slack desktop (macOS). See the [usage guide](docs/usage.md) for
drafts, unread indicators, and configuration.

## Development

Run `nix develop` to set up the local Git hook. To try local changes, use
`nix run .#sample` in the sample command above.

- `prek run --all-files` checks lint and formatting.
- `nix flake check -L` also runs Go and Neovim tests with synthetic Slack data.
  Use `nix flake check -L path:.` to include untracked files.

Run `./scripts/deslop` for an optional Go check with a Nix-pinned
[deslop-please](https://github.com/deterministic-machines/deslop-please).
Run `./scripts/deslop --all` to include known findings in `.deslop-please.allow`.
Remove entries as you fix them. The existing hooks cover Lua.

See the [architecture decision records](docs/adr) for design rationale.

## License

[MIT](LICENSE)
