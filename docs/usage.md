# Using SlackBuf

Run `:SlackBuf` to open the conversation list in the current window. Run it
again to hide the view, or run it in another window to open a separate view.
For your first connection, see the [authentication guide](authentication.md).

## Conversations

The list shows joined channels and DMs with message activity. Press `Enter`
on a conversation to read it. In the message history, press `Enter` on a
message to open its thread, or on a link to follow it.

| Action | Key or command |
| --- | --- |
| Find a conversation | `:SlackBufSelect` |
| Start a DM | `N` in the list or `:SlackBufNewDM` |
| Switch workspaces | `W` in the list or `:SlackBufWorkspace` |
| Load older messages | `n` in the conversation history |
| Refresh | `R` in the list or message history |
| Go back | `-` |
| Close the view | `q` |

If an existing DM is missing, use `:SlackBufSelect!` to include DMs with
missing activity or recipient information. The picker uses Telescope when available.

## Drafts and attachments

Type below the divider in a conversation or thread. Run `:w` or
`:SlackBufSend` and confirm to send. With confirmation disabled, a direct
`:w` sends immediately and bulk saves skip the draft.

On macOS, press `Ctrl-v` in Insert mode to attach a copied image or file.
Delete its numbered label to remove it. Files upload when you send the draft.

Go back and reopen the conversation or thread in the same view to resume
your draft. Restarting Neovim clears unsent drafts. The focused conversation
checks for new messages and preserves the text you're editing.

## Unread indicators

- **`●` beside a channel or DM** means Slack reports unread messages.
- **`● Unread` beside a reply count** means the thread has unread replies.
  When Slack omits thread read status, SlackBuf can compare the latest reply
  with the last reply you viewed locally. This read position stays on your device.

If read status is unknown, SlackBuf leaves the marker blank.

<details>
<summary>Conversation cache and thread metadata</summary>

The list opens from its local cache while SlackBuf fetches updates. Channel
and DM caches hold IDs and display names only. SlackBuf stores them alongside
separate read timestamps in `$XDG_STATE_HOME/slackbuf`
(default `~/.local/state/slackbuf`).

In session mode, SlackBuf can fetch thread metadata in batches using an
undocumented Slack method. It briefly caches this limited workspace snapshot
in memory.

</details>

## Configuration

Set these options in your Neovim configuration before opening SlackBuf.

| Option | Default | Effect |
| --- | --- | --- |
| `vim.g.slackbuf_confirm_send` | `true` | Set to `false` to skip the send prompt. |
| `vim.g.slackbuf_sticky_heading` | `true` | Set to `false` to hide the sticky heading as you scroll. |
| `vim.g.slackbuf_poll_interval` | `6` | Seconds between refreshes (minimum 6). Set to `0` to disable automatic refresh. |
| `vim.g.slackbuf_auth_mode` | `"both"` | Set to `"session"` or `"oauth"` to use a single sign-in method. |

Reactions appear beside the message time as `:name:`, with a count when
more than one person reacted. To display a custom glyph, map the Slack
reaction name in `setup`.

```lua
require("slackbuf").setup({
  reactions = {
    ["+1"] = "👍",
    team_stamp = "★",
  },
})
```
