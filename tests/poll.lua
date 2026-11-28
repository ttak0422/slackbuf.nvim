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
local function reply(kind, payload)
  view:event(calls[#calls][2][1], kind, payload)
end
local function has(text)
  return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n"):find(text, 1, true)
end
reply("history", { messages = { { text = "initial", ts = "9.000001" } }, cursor = "older-dm" })
vim.api.nvim_exec_autocmds("FocusGained", {})
assert(calls[#calls][1] == "delta" and calls[#calls][2][4] == "9.000001")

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
  calls[#calls][1] == "delta" and calls[#calls][2][4] == "10.000002",
  "a local send must not advance the fetch cursor"
)
local len = #view.screen.messages
reply("delta", { messages = { { ts = "11.000001", text = "server version" } }, cursor = "" })
assert(has("server version") and not has("local send") and #view.screen.messages == len, "poll replaces the local echo")
view.poll_next = 0
poll.tick(view)
local late = calls[#calls][2][1]
view:close()
view:event(late, "delta", { messages = { { text = "late", ts = "10.000003" } }, cursor = "" })
assert(not view.poll_pending and not view.poll_request, "closing the view invalidates in-flight responses")
print("SlackBuf polling, Insert mode, Undo, focus and stale response checks passed")
