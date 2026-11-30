vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
local poll = require("slackbuf.poll")
local seq, calls = 0, {}
local view = require("slackbuf.view").new({
  next = function()
    seq = seq + 1
    return seq
  end,
  send = function(kind, args)
    calls[#calls + 1] = { kind, args }
    return true
  end,
  tell = function() end,
})
local dm = { id = "D1", kind = "im", name = "Dot", user = "U1" }
view:open(dm, "Fixture")
local before_loading = #calls
vim.api.nvim_exec_autocmds("FocusGained", {})
assert(#calls == before_loading, "poll must not race the initial history request")
local function reply(kind, payload)
  view:event(calls[#calls][2][1], kind, payload)
end
local function has(text)
  return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n"):find(text, 1, true)
end
reply("history", { messages = { { text = "initial", ts = "9.000001" } }, cursor = "older-dm" })
vim.api.nvim_exec_autocmds("FocusGained", {})
assert(calls[#calls][1] == "delta" and calls[#calls][2][4] == "0.000000")

local get_mode = vim.api.nvim_get_mode
vim.api.nvim_get_mode = function()
  return { mode = "i" }
end
local tick = vim.api.nvim_buf_get_changedtick(0)
reply("delta", { messages = { { text = "second", ts = "10.000002" } }, cursor = "second-page" })
assert(calls[#calls][2][5] == "second-page")
reply("delta", { messages = { { text = "first", ts = "10.000001" } }, cursor = "" })
assert(
  not has("second") and vim.api.nvim_buf_get_changedtick(0) == tick,
  "even an empty Insert-mode draft must be left alone"
)
vim.api.nvim_get_mode = get_mode

vim.cmd.normal({ bang = true, args = { "Gityping draft" } })
local seq_cur, pos = vim.fn.undotree().seq_cur, vim.api.nvim_win_get_cursor(0)
tick = vim.api.nvim_buf_get_changedtick(0)
poll.apply(view)
assert(has("typing draft") and not has("second") and vim.deep_equal(pos, vim.api.nvim_win_get_cursor(0)))
assert(
  vim.api.nvim_buf_get_changedtick(0) == tick and vim.fn.undotree().seq_cur == seq_cur,
  "refresh must not modify the draft or undo tree"
)
vim.cmd.undo()
assert(
  not has("typing draft") and not view:has_draft_text() and not vim.bo.modified,
  "native Undo must remain available"
)
poll.apply(view)
assert(
  has("first") < has("second") and view.screen.cursor == "older-dm",
  "merge must preserve order and older-history pagination"
)
local before = #calls
vim.api.nvim_exec_autocmds("FocusLost", {})
poll.tick(view)
assert(#calls == before, "no requests while unfocused")
view.screen.messages[#view.screen.messages + 1] = { ts = "11.000001", text = "local send", literal = true }
view.poll_next = 0
vim.api.nvim_exec_autocmds("FocusGained", {})
assert(
  calls[#calls][1] == "delta" and calls[#calls][2][4] == "0.000000",
  "a local send must not advance the conversation overlap"
)
reply("delta", { messages = {}, cursor = "" })
local dm_win = vim.api.nvim_get_current_win()
local other_buf = vim.api.nvim_create_buf(false, true)
local other_win = vim.api.nvim_open_win(other_buf, true, { split = "right" })
view.poll_next = 0
before = #calls
poll.tick(view)
assert(#calls == before, "a different split must not poll the unfocused DM")
vim.api.nvim_set_current_win(dm_win)
assert(calls[#calls][1] == "delta" and #calls == before + 1, "returning to a DM must immediately catch up")
reply("delta", { messages = {}, cursor = "" })
vim.api.nvim_win_close(other_win, true)

view:request(true)
assert(calls[#calls][1] == "history" and calls[#calls][2][3] == "older-dm")
reply("history_error", "temporary older-page failure")
view.poll_next = 0
poll.tick(view)
assert(calls[#calls][1] == "delta", "an older-page error must not stop new message polling")
reply("delta", { messages = { { text = "after older-page error", ts = "10.000003" } }, cursor = "" })
assert(has("after older-page error"), "new messages should still appear after the error")

-- Slack sends a thread reply as metadata on the existing parent; there
-- is no new top-level message and the parent's timestamp does not advance.
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = { { text = "initial", ts = "9.000001", reply_count = 1, latest_reply = "11.000002" } } })
assert(has("↳ 1 reply") and view.screen.messages[1].latest_reply == "11.000002")
local total = #view.screen.messages
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = { { text = "initial", ts = "9.000001", reply_count = 2, latest_reply = "11.000003" } } })
assert(has("↳ 2 replies") and #view.screen.messages == total, "metadata changes must not duplicate the parent")
view.poll_next = 0
poll.tick(view)
local unchanged_tick = vim.api.nvim_buf_get_changedtick(0)
reply("delta", { messages = { { text = "initial", ts = "9.000001", reply_count = 2, latest_reply = "11.000003" } } })
assert(vim.api.nvim_buf_get_changedtick(0) == unchanged_tick, "unchanged metadata must not repaint")
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = {
  { ts = "9.000001", reply_count = 2, latest_reply = "11.000003", unread_count = 1 },
} })
assert(has("↳ 2 replies  ● Unread"), "unread metadata alone must update the reply label")
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = {
  { ts = "9.000001", reply_count = 2, latest_reply = "11.000003", unread_count = 0 },
} })
assert(not has("● Unread"), "an explicit read state must clear the reply label")
vim.api.nvim_get_mode = function()
  return { mode = "i" }
end
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = { { text = "initial", ts = "9.000001", reply_count = 2, latest_reply = "11.000003" } } })
assert(not view.poll_pending, "unchanged overlap during insert must not block subsequent polling")
vim.api.nvim_get_mode = get_mode
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = { { text = "initial", ts = "9.000001" } } })
assert(not has("↳ 2 replies"), "removing the final reply must remove the label")

local history = {}
for i = 22, 1, -1 do
  history[#history + 1] = { ts = ("30.%06d"):format(i), text = "parent " .. i }
end
view:refresh()
reply("history", { messages = history, cursor = "older" })
view.poll_next = 0
poll.tick(view)
assert(calls[#calls][2][4] == "30.000012", "normal polling should overlap only the last ten parents")
reply("delta", { messages = { { text = "parent 22", ts = "30.000022", reactions = { { name = "+1", count = 2 } } } } })
assert(has(":+1: 2") and #view.screen.messages == 22, "existing messages must pick up newly added reactions")
view.poll_next = 0
poll.tick(view)
reply("delta", { messages = { { text = "parent 22", ts = "30.000022" } } })
assert(not has(":+1:"), "removing the final reaction should clear the label")

view:use_screen({ root = "30.000022", messages = {} })
view:request(false)
reply("thread", { messages = { { ts = "30.000022", text = "thread root" }, { ts = "31.000001", text = "reply" } } })
view.poll_next = 0
poll.tick(view)
assert(
  calls[#calls][1] == "delta" and calls[#calls][2][3] == "30.000022" and calls[#calls][2][4] == "0.000000",
  "thread polling must include recent existing replies"
)
reply("delta", { messages = { { ts = "31.000001", text = "reply", reactions = { { name = "custom", count = 1 } } } } })
assert(has(":custom:") and #view.screen.messages == 2, "thread replies must also pick up in-place reactions")
view.poll_next = 0
poll.tick(view)
local late = calls[#calls][2][1]
view:close()
view:event(late, "delta", { messages = { { text = "late", ts = "10.000003" } }, cursor = "" })
assert(not view.poll_pending and not view.poll_request, "closing the view invalidates in-flight responses")
print("SlackBuf polling, Insert mode, Undo, focus and stale response checks passed")
