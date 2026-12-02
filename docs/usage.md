# Usage details

## Conversations

- The list shows joined channels and DMs with message activity.
  `:SlackBufSelect!` includes existing DMs even when activity or recipient
  information is missing. The picker uses Telescope when available.
- `:SlackBufNewDM` and `:SlackBufWorkspace` are command alternatives to
  `N` and `W`. `q` closes the view.
- A `●` marks an unread channel or DM when Slack provides unread state.
  `● Unread` next to a reply count marks unread replies. When Slack doesn't
  provide thread unread state, SlackBuf can compare the latest reply
  timestamp with the last one viewed locally. No marker is shown when
  unread state is unknown. Local read positions don't sync back to Slack.
- In session mode, SlackBuf can also load a bounded workspace-wide
  snapshot of thread metadata. This uses an undocumented Slack method,
  caches the results briefly in memory, and does not query each thread.
- The list opens from its local cache while SlackBuf fetches updates.
  DM and channel caches store IDs and display names, not messages or
  credentials. Local read timestamps are stored separately. These files
  live under `$XDG_STATE_HOME/slackbuf` (default `~/.local/state/slackbuf`).

## Drafts and attachments

- Unsent drafts are kept in memory when you go back and reopen a
  conversation or thread. They do not survive a Neovim restart.
- `:SlackBufSend` is an alternative to `:w`. When confirmation is
  disabled, bulk saves do not send drafts.
- On macOS, pasted attachments appear as numbered labels. Delete a label
  to remove its attachment. Files are uploaded when you send the draft.
- The focused conversation checks for new messages without rewriting an
  active draft. Press `R` to refresh manually.

## Configuration

Set these before opening SlackBuf:

- `vim.g.slackbuf_confirm_send = false` skips the send confirmation.
- `vim.g.slackbuf_sticky_heading = false` disables the heading that stays
  visible as you scroll.
- `vim.g.slackbuf_poll_interval = 0` disables automatic refresh.
- `vim.g.slackbuf_auth_mode` selects `"session"`, `"oauth"`, or `"both"`
  (default). See [authentication setup](authentication.md).

Reactions appear next to the message time as `:name:`, with counts shown
only above one. To override a reaction glyph, use its Slack name:

```lua
require("slackbuf").setup({ reactions = { ["+1"] = "👍", team_stamp = "★" } })
```
