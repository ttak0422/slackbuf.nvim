# Authentication

## Slack desktop (macOS)

Run `:SlackBuf`, discover signed-in workspaces, and choose one. macOS may
request Keychain access. The desktop session stays in memory. SlackBuf remembers
only the last selected workspace, account, and desktop profile to reconnect on
the next launch. Press `W` in the conversation list or run `:SlackBufWorkspace`
to choose again. `:SlackBufLogout` forgets the selection. Previously saved
browser sessions are read from Keychain and can be removed with `:SlackBufLogout`.
SlackBuf does not prompt for a browser token or session cookie. On other
platforms, use OAuth for new connections.

## Slack OAuth

Set the approved Slack app's public Client ID in
`vim.g.slackbuf_oauth_client_id` or `SLACKBUF_OAUTH_CLIENT_ID`. Run
`:SlackBuf`, choose OAuth if prompted, and approve access in your browser.
SlackBuf handles the redirect automatically. Return to Neovim after approval.

Set `SLACKBUF_AUTH_MODE=oauth` before launching Neovim to disable desktop
and browser-session authentication in both the editor and the CLI. The
environment variable takes precedence over `vim.g.slackbuf_auth_mode`.

OAuth tokens stay in the CLI's memory. Authorize again after restarting
Neovim. `:SlackBufLogout` clears local state; revoke the grant in Slack to
remove the app's authorization. App-authored metadata can affect whether
downstream automations react to an OAuth post.

For either method, SlackBuf refuses to start if HTTP/2 header tracing is
enabled in `GODEBUG`.

## Registering a Slack app for OAuth

Skip this if you already have an approved app. In your Slack app settings,
enable [PKCE](https://docs.slack.dev/authentication/using-pkce/) and register
the redirect URL defined by `OAuthRedirect` in [the OAuth implementation](../core/oauth.go).
Give the app the user token scopes listed in `OAuthUserScopes`. No bot scopes
or client secret are needed. Opening a DM from the directory uses `im:write`;
if your existing app did not have it, add the scope and reconnect.
