# Authentication

## Slack desktop (macOS)

Run `:SlackBuf`, discover signed-in workspaces, and choose one. macOS may
request Keychain access. The desktop session stays in memory. Previously saved
browser sessions are read from Keychain and can be removed with `:SlackBufLogout`.
SlackBuf does not prompt for a browser token or session cookie. On other
platforms, use OAuth for new connections.

## Slack OAuth

1. Use an approved Slack app. Enable [PKCE](https://docs.slack.dev/authentication/using-pkce/)
   and register `http://localhost:9876/slack/callback` as the redirect URL.
2. Set **user token scopes**: `im:read`, `im:history`, `channels:read`,
   `channels:history`, `groups:read`, `groups:history`, `users:read`,
   `chat:write`, and `files:write`. No bot scopes are needed.
3. Set the public Client ID in `vim.g.slackbuf_oauth_client_id` or
   `SLACKBUF_OAUTH_CLIENT_ID`. Run `:SlackBuf` to authorize in your browser.

Set `SLACKBUF_AUTH_MODE=oauth` before launching Neovim to disable desktop
and browser-session authentication in both the editor and the CLI. The
environment variable takes precedence over `vim.g.slackbuf_auth_mode`.

OAuth tokens stay in the CLI's memory. Authorize again after restarting
Neovim. `:SlackBufLogout` clears local state; revoke the grant in Slack to
remove the app's authorization. App-authored metadata can affect whether
downstream automations react to an OAuth post.

For either method, SlackBuf refuses to start if HTTP/2 header tracing is
enabled in `GODEBUG`.
