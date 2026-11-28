local test_home = vim.fn.tempname()
vim.fn.mkdir(test_home, "p")
vim.env.XDG_CONFIG_HOME = vim.fs.joinpath(test_home, "config")
vim.env.XDG_STATE_HOME = vim.fs.joinpath(test_home, "state")
vim.api.nvim_create_autocmd("VimLeavePre", {
  once = true,
  callback = function()
    vim.fn.delete(test_home, "rf")
  end,
})
vim.opt.rtp:prepend(assert(vim.env.GODA_RTP))
vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
if vim.env.SLACKBUF_TEST_RTP then
  assert(vim.g.slackbuf_confirm_send == false, "dotfiles v3 must configure immediate send")
end
vim.g.slackbuf_confirm_send = nil
package.loaded["slackbuf.picker"] = {
  open = function()
    return nil
  end,
}
local notices = {}
local function normal_windows()
  local count = 0
  for _, win in ipairs(vim.api.nvim_list_wins()) do
    if vim.api.nvim_win_get_config(win).relative == "" then
      count = count + 1
    end
  end
  return count
end
local editor_windows = normal_windows()
local editor_win = vim.api.nvim_get_current_win()
local editor_tab = vim.api.nvim_get_current_tabpage()
local function assert_help_keys(...)
  local ns = vim.api.nvim_get_namespaces()["slackbuf-render"]
  local line = vim.api.nvim_buf_get_lines(0, 1, 2, false)[1]
  local keys = {}
  for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(0, ns, { 1, 0 }, { 1, -1 }, { details = true })) do
    if mark[4].hl_group == "SlackBufHelpKey" then
      keys[#keys + 1] = line:sub(mark[3] + 1, mark[4].end_col)
    end
  end
  assert(vim.deep_equal(keys, { ... }), vim.inspect(keys))
  assert(vim.api.nvim_get_hl(0, { name = "SlackBufHelpKey" }).bold)
end
local function same_editor_window()
  return normal_windows() == editor_windows
    and vim.api.nvim_get_current_win() == editor_win
    and vim.api.nvim_get_current_tabpage() == editor_tab
end
vim.notify = function(s)
  notices[#notices + 1] = s
end
vim.ui.open = function()
  error("test must never open an external URL")
end
vim.cmd.runtime("plugin/slackbuf.lua")
vim.cmd.SlackBufSelect()
assert(vim.wait(5000, function()
  return table.concat(notices, "\n"):find("login first", 1, true) ~= nil
end))
local calls, avatars = {}, {}
vim.fn["slackbuf#notify"] = function(method, args)
  if method == "cancel_conversations" then
    return
  end
  local target = method == "avatars" and avatars or calls
  target[#target + 1] = { method, args }
end
local function settle_avatars()
  if #avatars > 0 then
    vim.fn["slackbuf#event"](avatars[#avatars][2][1], "avatars", {})
  end
end
local function deliver(kind, payload)
  if kind == "history" and not payload.messages then
    payload = { messages = payload, cursor = "" }
  end
  vim.fn["slackbuf#event"](calls[#calls][2][1], kind, payload)
end
local original = vim.api.nvim_get_current_buf()
vim.api.nvim_buf_set_name(original, vim.fs.joinpath(test_home, "original.lua"))
vim.api.nvim_buf_set_lines(original, 0, -1, false, { "first", "original line", "third" })
vim.bo[original].modified = false
vim.api.nvim_win_set_cursor(0, { 2, 3 })
vim.wo.breakindent = false
vim.opt.list = true
vim.opt.listchars = "tab:> ,trail:-"
vim.wo.foldmethod, vim.wo.foldenable, vim.wo.foldcolumn = "indent", true, "1"
assert(vim.fn.exists(":SlackBufSetup") == 0)
vim.cmd.SlackBufOpen()
assert(calls[#calls][1] == "browser_workspaces" and #calls[#calls][2] == 1)
local picker
vim.ui.select = function(items, opts, callback)
  assert(#items == 4 and opts.prompt == "Workspace · U123 · Choose a conversation")
  assert(opts.format_item(items[1]) == "#general" and opts.format_item(items[2]) == "#secret (private)")
  assert(opts.format_item(items[3]) == "Slack")
  assert(opts.format_item(items[4]) == "ドット")
  picker = function(which)
    callback(items[which or 4])
  end
end
deliver("logged_in", { id = "T123", name = "Workspace", user_id = "U123" })
assert(calls[#calls][1] == "conversations")
local items = {
  names = { U1 = "ドット", U2 = "Avery" },
  items = {
    { id = "D123", kind = "im", name = "ドット", user = "U1" },
    { id = "C456", kind = "public_channel", name = "general" },
    { id = "G789", kind = "private_channel", name = "secret" },
    { id = "D999", kind = "im", user = "USLACK" },
    { id = "C999" },
  },
}
local home_items = vim.deepcopy(items)
home_items.items[#home_items.items + 1] = { id = "D998", kind = "im", name = "Closed conversation", is_open = false }
deliver("conversations", home_items)
assert(vim.api.nvim_get_current_line():find("#general", 1, true))
assert(not table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n"):find("Closed conversation", 1, true))
assert(vim.bo.buftype == "nofile" and not vim.bo.modifiable and not vim.bo.modified)
assert_help_keys("Enter", "R", "q")
assert(not picker and same_editor_window(), "login must show the home list, not open a picker")
vim.cmd.SlackBufSelect()
deliver("conversations", items)
assert(vim.wait(1000, function()
  return picker ~= nil
end))
local painted_on_enter = false
vim.api.nvim_create_autocmd("BufEnter", {
  callback = function(ev)
    if vim.bo[ev.buf].filetype ~= "slackbuf" then
      return
    end
    local head = vim.api.nvim_buf_get_lines(ev.buf, 0, 1, false)[1] or ""
    painted_on_enter = head:find("ドット", 1, true) ~= nil
  end,
})
-- A selector or unrelated editor action may show another file while
-- authorization or the DM picker is pending. It is not the return buffer.
local other = vim.api.nvim_create_buf(true, false)
vim.api.nvim_buf_set_name(other, vim.fs.joinpath(test_home, "unrelated.nix"))
vim.api.nvim_win_set_buf(0, other)
picker()
assert(vim.wait(1000, function()
  return calls[#calls][1] == "history"
end))
assert(calls[#calls][2][2] == "D123")
assert(painted_on_enter, "the DM must be drawn before BufEnter")
assert(same_editor_window(), "opening a DM must not create a window")
local buf = vim.api.nvim_get_current_buf()
assert(not vim.wo.foldenable and vim.wo.foldcolumn == "0" and vim.wo.foldmethod == "manual")
assert(not vim.wo.list, "SlackBuf must hide whitespace markers in avatar padding")
assert(vim.bo[buf].buftype == "acwrite" and vim.bo[buf].modeline == false and vim.bo[buf].swapfile == false)
local load_ns = vim.api.nvim_get_namespaces()["slackbuf-spinner"]
local function load_frame()
  local marks = vim.api.nvim_buf_get_extmarks(buf, load_ns, 0, -1, { details = true })
  return marks[1] and marks[1][4].virt_text[1][1] or nil
end
local first_frame, change = assert(load_frame()), vim.api.nvim_buf_get_changedtick(buf)
assert(
  vim.wait(500, function()
    return load_frame() and load_frame() ~= first_frame
  end),
  "loading spinner should animate"
)
assert(vim.api.nvim_buf_get_changedtick(buf) == change, "spinner must not edit the buffer")

deliver(
  "history",
  { cursor = "older", messages = { { user = "U1", text = "こんにちは\n二行目", ts = "1.000001" } } }
)
assert(not load_frame(), "history completion must remove the spinner")
local content = table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), "\n")
assert(content:find("こんにちは\n     二行目", 1, true), content)
local function use_map(lhs)
  for _, map in ipairs(vim.api.nvim_buf_get_keymap(buf, "n")) do
    if map.lhs == lhs then
      return map.callback()
    end
  end
  error("missing mapping " .. lhs)
end
local row
for i, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
  if line:find("こんにちは", 1, true) then
    row = i
  end
end
vim.api.nvim_win_set_cursor(0, { assert(row), 0 })
assert(content:find("n Older messages", 1, true))
assert_help_keys("Enter", "-", "R", "q", "n")
vim.cmd.SlackBufMore()
assert(calls[#calls][1] == "history" and calls[#calls][2][3] == "older")
deliver("history", { cursor = "", messages = { { user = "U9", text = "older page", ts = "0.000001" } } })
row = vim.api.nvim_win_get_cursor(0)[1]
assert(vim.api.nvim_get_current_line():find("こんにちは", 1, true), "older pages must preserve the selected row")
assert(table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), "\n"):find("older page", 1, true))
local toggle_calls = #calls
vim.cmd.SlackBuf()
assert(vim.api.nvim_get_current_buf() == original and #calls == toggle_calls)
assert(vim.wo.list and vim.wo.listchars:find("trail:-", 1, true), "the editor must keep its whitespace markers")
vim.cmd.SlackBuf()
assert(vim.api.nvim_get_current_buf() == buf and calls[#calls][1] == "conversations")
assert(vim.trim(vim.api.nvim_get_current_line()) == "ドット", "home must restore the selected DM")
deliver("conversations", items)
use_map("<CR>")
assert(calls[#calls][1] == "history" and calls[#calls][2][2] == "D123")
deliver(
  "history",
  { cursor = "", messages = { { user = "U1", text = "こんにちは\n二行目", ts = "1.000001" } } }
)
for i, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
  if line:find("こんにちは", 1, true) then
    row = i
    break
  end
end
vim.api.nvim_win_set_cursor(0, { row, 0 })
use_map("<CR>")
assert(calls[#calls][1] == "thread" and calls[#calls][2][3] == "1.000001")
local function read_view()
  return table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), "\n")
end
local root = { user = "U1", text = "root", ts = "1.000001" }
local first = { user = "U1", text = "first reply", ts = "2.000001", thread_ts = root.ts }
local second = { user = "U1", text = "second reply", ts = "3.000001", thread_ts = root.ts }
local last = { user = "U1", text = "last reply", ts = "4.000001", thread_ts = root.ts }
local listed_root = vim.tbl_extend("force", root, { reply_count = 3, latest_reply = last.ts })
deliver("thread", { cursor = "", messages = { listed_root, first } })
assert(vim.api.nvim_get_current_buf() == buf and same_editor_window())
assert(
  calls[#calls][1] == "thread" and calls[#calls][2][4] == "ts:" .. first.ts,
  "a missing cursor must not hide replies known from the root"
)
assert(read_view():find("first reply", 1, true) and not read_view():find("n More replies", 1, true))
assert_help_keys("Enter", "-", "R", "q")
vim.api.nvim_buf_set_lines(buf, -2, -1, false, { "下書き", "二行目" })
vim.api.nvim_win_set_cursor(0, { vim.api.nvim_buf_line_count(buf), 3 })
deliver("thread", { cursor = "third", messages = { root, last, first } })
assert(calls[#calls][2][4] == "third")
local before_end = #calls
deliver("thread", { cursor = "", messages = { last, second } })
assert(#calls == before_end and not read_view():find("Loading thread replies", 1, true))
assert(not load_frame(), "thread completion must remove the spinner")
local all = read_view()
local a, b, c = all:find("first reply", 1, true), all:find("second reply", 1, true), all:find("last reply", 1, true)
assert(a and b and c and a < b and b < c and not all:find("first reply", a + 1, true))
assert(all:find("下書き\n二行目", 1, true))
assert(vim.deep_equal(vim.api.nvim_win_get_cursor(0), { vim.api.nvim_buf_line_count(buf), 3 }))
vim.api.nvim_buf_set_lines(buf, -3, -1, false, { "" })
vim.cmd.SlackBuf()
assert(vim.api.nvim_get_current_buf() == original)
vim.cmd.SlackBuf()
assert(vim.api.nvim_get_current_buf() == buf and calls[#calls][1] == "conversations")
assert(vim.trim(vim.api.nvim_get_current_line()) == "ドット", "closing a thread must reopen home, not the thread")
deliver("conversations", items)
use_map("<CR>")
deliver("history", { cursor = "", messages = { root } })
for i, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
  if line:find("root", 1, true) then
    row = i
    break
  end
end
vim.api.nvim_win_set_cursor(0, { row, 0 })
use_map("<CR>")
deliver("thread", { cursor = "stale-page", messages = { root, first } })
local stale_page = calls[#calls][2][1]
use_map("-")
local back_calls = #calls
vim.fn["slackbuf#event"](stale_page, "thread", { cursor = "stale-next", messages = { last } })
assert(#calls == back_calls and not read_view():find("last reply", 1, true))
use_map("<CR>")
deliver("thread", { cursor = "failed-page", messages = { root, first } })
deliver("thread_error", "Slack rate limited; retry after 1m0s")
assert(read_view():find("first reply", 1, true) and read_view():find("R to retry", 1, true))
use_map("R")
assert(calls[#calls][1] == "thread" and calls[#calls][2][4] == "")
deliver("thread", { cursor = "cycle-one", messages = { root } })
deliver("thread", { cursor = "cycle-two", messages = { first } })
local before_cycle = #calls
deliver("thread", { cursor = "cycle-one", messages = { second } })
assert(#calls == before_cycle and read_view():find("repeated a reply cursor", 1, true))
use_map("R")
deliver("thread", { cursor = "", messages = { root } })
assert(vim.api.nvim_get_current_buf() == buf and vim.bo[buf].modifiable)
for _, map in ipairs(vim.api.nvim_buf_get_keymap(buf, "n")) do
  assert(map.lhs ~= "i" and map.lhs ~= "r" and map.lhs ~= "D", "standard editing keys must not be mapped")
end
assert(read_view():find("root", 1, true) and read_view():find("  ── Reply in thread ──", 1, true))
vim.cmd.normal({ bang = true, args = { "Gi返信" } })
assert(vim.api.nvim_buf_get_lines(buf, -2, -1, false)[1] == "返信", "native insert edits input without a transition")
vim.api.nvim_buf_set_lines(buf, -1, -1, false, { "二行目" })
local ns = vim.api.nvim_get_namespaces()["slackbuf-render"]
local function divider_marks(label)
  local found, virtual = false, {}
  for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(buf, ns, 0, -1, { details = true })) do
    local row = vim.api.nvim_buf_get_lines(buf, mark[2], mark[2] + 1, false)[1]
    if row == "  ── " .. label .. " ──" then
      found = found or mark[4].line_hl_group == "Comment"
      if mark[4].virt_text then
        virtual[#virtual + 1] = mark[4].virt_text[1]
      end
    end
  end
  assert(found, "composer divider must match the date separator highlight")
  return virtual
end
assert(#divider_marks("Reply in thread") == 0, "the divider must not repeat its label as virtual text")
assert(not read_view():find("G i", 1, true))
assert(
  read_view():find("- Back", 1, true)
    and not read_view():find("Choose conversation", 1, true)
    and read_view():find("R Refresh", 1, true)
    and read_view():find("q Close", 1, true)
)
-- A normal editing command that touches the history must not leak it into the message.
vim.api.nvim_buf_set_lines(buf, 0, 1, false, { "changed history" })
assert(vim.wait(1000, function()
  return not read_view():find("changed history", 1, true)
end))
assert(read_view():find("返信\n二行目", 1, true))
local no = #calls
local unexpected_file = vim.fs.joinpath(test_home, "not-a-send.txt")
pcall(vim.cmd.write, { args = { unexpected_file } })
assert(#calls == no and vim.uv.fs_stat(unexpected_file) == nil, ":w filename must neither send nor save history")
vim.fn.confirm = function(_, _, default)
  assert(default == 2)
  return 2
end
vim.cmd.write()
assert(#calls == no, "cancel must not send")
vim.fn.confirm = function()
  return 1
end
vim.cmd.write()
assert(calls[#calls][1] == "post" and calls[#calls][2][2] == "D123" and calls[#calls][2][3] == "1.000001")
assert(calls[#calls][2][4] == "返信\n二行目")
assert(vim.deep_equal(divider_marks("Reply in thread"), { { "  Sending…", "Comment" } }))
deliver("post_uncertain", "delivery unknown")
assert(vim.deep_equal(divider_marks("Reply in thread"), { { "  delivery unknown", "WarningMsg" } }))
no = #calls
vim.cmd.SlackBufSend()
assert(#calls == no and read_view():find("返信\n二行目", 1, true))
use_map("q")
assert(vim.api.nvim_get_current_buf() == original)
vim.cmd.SlackBufOpen()
deliver("thread", { cursor = "", messages = { { user = "U1", text = "root", ts = "1.000001" } } })
vim.cmd.normal({ bang = true, args = { "Gi確定した返信" } })
vim.cmd.write()
assert(calls[#calls][1] == "post" and calls[#calls][2][3] == "1.000001")
deliver("posted", "2.000001")
local reply, thread_divider =
  read_view():find("確定した返信", 1, true), read_view():find("  ── Reply in thread ──", 1, true)
assert(reply and thread_divider and reply < thread_divider and vim.bo[buf].modifiable and not vim.bo[buf].modified)
use_map("-")
assert(vim.bo[buf].modifiable and vim.api.nvim_get_current_buf() == buf)
assert(read_view():find("  ── New message ──", 1, true))
assert(#divider_marks("New message") == 0)
vim.cmd.normal({ bang = true, args = { "Gi新規DM" } })
vim.cmd.SlackBufSend()
assert(calls[#calls][1] == "post" and calls[#calls][2][3] == "")
deliver("posted", "3.000001")
assert(vim.bo[buf].modifiable and not vim.bo[buf].modified, "composer should stay open with a fresh input")
local sent, divider = read_view():find("新規DM", 1, true), read_view():find("  ── New message ──", 1, true)
assert(sent and divider and sent < divider, "sent message must appear above the composer")
vim.g.slackbuf_confirm_send = false
vim.fn.confirm = function()
  error("send confirmation must be disabled")
end
vim.cmd.normal({ bang = true, args = { "Giquick send" } })
no = #calls
vim.cmd.wall()
vim.cmd.write()
vim.api.nvim_feedkeys(":wall" .. vim.keycode("<CR>"), "xt", false)
assert(#calls == no and vim.bo[buf].modified, "bulk and scripted writes must not send when confirmation is off")
vim.api.nvim_feedkeys(":w" .. vim.keycode("<CR>"), "xt", false)
assert(
  #calls == no + 1 and calls[#calls][1] == "post" and calls[#calls][2][4] == "quick send",
  "interactive :w must send with no prompt"
)
deliver("posted", "3.000002")
vim.cmd.normal({ bang = true, args = { "Giexplicit send" } })
vim.cmd.SlackBufSend()
assert(calls[#calls][1] == "post" and calls[#calls][2][4] == "explicit send")
deliver("posted", "3.000003")
vim.g.slackbuf_confirm_send = nil
vim.fn.confirm = function()
  return 1
end
vim.cmd.normal({ bang = true, args = { "gg" } })
use_map("R")
assert(calls[#calls][1] == "history" and vim.bo[buf].modifiable)
assert(vim.api.nvim_get_current_buf() == buf and same_editor_window())
local pending = calls[#calls][2][1]
local old_buf = buf
use_map("q")
assert(vim.api.nvim_get_current_buf() == original, "restore original editor, not picker replacement")
assert(not vim.wo.breakindent, "the Slack hanging indent must not affect the editor buffer")
assert(
  vim.wo.foldenable and vim.wo.foldcolumn == "1" and vim.wo.foldmethod == "indent",
  "the Slack fold settings must not affect the editor buffer"
)
assert(vim.deep_equal(vim.api.nvim_win_get_cursor(0), { 2, 3 }), "restore original cursor")
vim.cmd.SlackBufOpen()
assert(vim.api.nvim_get_current_buf() == old_buf and same_editor_window())
assert(calls[#calls][1] == "history" and calls[#calls][2][1] ~= pending, "q must not retain the pending request")
vim.fn["slackbuf#event"](pending, "history", { { user = "U1", text = "stale response", ts = "1.000001" } })
assert(not table.concat(vim.api.nvim_buf_get_lines(old_buf, 0, -1, false), "\n"):find("stale response", 1, true))
deliver("history", { { user = "U1", text = "fresh response", ts = "2.000001" } })
assert(table.concat(vim.api.nvim_buf_get_lines(old_buf, 0, -1, false), "\n"):find("fresh response", 1, true))
vim.cmd.bdelete()
assert(not vim.api.nvim_buf_is_loaded(old_buf))
vim.cmd.SlackBufOpen()
buf = vim.api.nvim_get_current_buf()
assert(buf ~= old_buf and same_editor_window(), ":bd must recreate the Slack view in the same window")
assert(calls[#calls][1] == "history")
deliver("history", { { user = "U1", text = "after bdelete", ts = "3.000001" } })
local found = false
for _, map in ipairs(vim.api.nvim_buf_get_keymap(buf, "n")) do
  if map.lhs == "<CR>" then
    found = true
  end
end
assert(found, "buffer-local thread mappings must be reinstalled")
-- Snacks.bufdelete swaps in its alternate/MRU buffer, then deletes SlackBuf.
-- Mimic that sequence so standalone tests do not depend on Snacks.
vim.api.nvim_win_set_buf(0, other)
vim.cmd("bdelete! " .. buf)
assert(
  vim.wait(1000, function()
    return vim.api.nvim_get_current_buf() == original
  end),
  "external buffer deletion must restore the original editor"
)
vim.cmd.SlackBufOpen()
buf = vim.api.nvim_get_current_buf()
deliver("history", { { user = "U1", text = "reopened", ts = "4.000001" } })
picker = nil
local echoed = {}
local echo = vim.api.nvim_echo
vim.api.nvim_echo = function(chunks)
  echoed[#echoed + 1] = chunks[1][1]
end
vim.api.nvim_feedkeys(":SlackBufSelect" .. vim.keycode("<CR>"), "xt", false)
assert(calls[#calls][1] == "conversations" and echoed[#echoed]:find("loading conversations", 1, true))
local canceled = calls[#calls][2][1]
vim.api.nvim_feedkeys("j", "xt", false)
vim.fn["slackbuf#event"](canceled, "conversations", items)
vim.wait(30, function()
  return picker ~= nil
end)
assert(not picker, "user input must prevent a late selector")
vim.cmd.SlackBufSelect()
assert(calls[#calls][1] == "conversations" and calls[#calls][2][1] ~= canceled)
local leaving = calls[#calls][2][1]
vim.api.nvim_win_set_buf(0, other)
vim.fn["slackbuf#event"](leaving, "conversations", items)
vim.wait(30, function()
  return picker ~= nil
end)
assert(not picker, "leaving the buffer must prevent a late selector")
vim.api.nvim_win_set_buf(0, buf)
vim.cmd.SlackBufSelect()
assert(calls[#calls][1] == "conversations" and calls[#calls][2][1] ~= leaving)
deliver("conversations", items)
assert(vim.wait(1000, function()
  return picker ~= nil
end))
vim.api.nvim_echo = echo
picker(1)
assert(vim.wait(1000, function()
  return calls[#calls][1] == "history" and calls[#calls][2][2] == "C456"
end))
assert(vim.api.nvim_get_current_buf() == buf and same_editor_window())
deliver("history", {
  cursor = "older-channel",
  messages = {
    {
      user = "U2",
      text = "channel root &lt;tag&gt; &amp; &amp;lt; &quot; <@U1> &lt;@U1&gt; `next` <https://example.com/a?a=1&amp;b=2|Example link>",
      ts = "5.000001",
      reply_count = 1,
      reactions = { { name = "white_check_mark", count = 2 }, { name = "custom", count = 1 } },
    },
  },
})
local channel_layout = read_view()
assert(channel_layout:find("     Avery  ", 1, true) and channel_layout:find("↳ 1 reply", 1, true))
assert(channel_layout:find("Avery  " .. os.date("%H:%M", 5) .. "  :white_check_mark: 2  :custom:", 1, true))
local slackbuf = require("slackbuf")
local reaction_fixture = {
  messages = {
    {
      ts = "5.000001",
      user = "U2",
      text = "body",
      reactions = {
        { name = "+1", count = 14 },
        { name = "-1", count = 1 },
        { name = "team_stamp", count = 2 },
        { name = "unknown", count = 1 },
      },
    },
  },
}
local function reaction_header()
  local rows = require("slackbuf.render").rows(
    reaction_fixture,
    { id = "C1", name = "fixture", kind = "public_channel" },
    "",
    { U2 = "Avery" }
  )
  return table.concat(rows, "\n")
end
assert(reaction_header():find("  :+1: 14  :-1:  :team_stamp: 2  :unknown:", 1, true))
slackbuf.setup({ reactions = { ["+1"] = " ", team_stamp = "★" } })
assert(reaction_header():find("   14  :-1:  ★ 2  :unknown:", 1, true))
slackbuf.setup()
assert(reaction_header():find("  :+1: 14  :-1:  :team_stamp: 2  :unknown:", 1, true))
reaction_fixture.messages[1].reactions = {}
for _, name in ipairs({ "heart", "tada", "white_check_mark", "fire", "rocket", "eyes", "thumbsup", "thumbsdown" }) do
  table.insert(reaction_fixture.messages[1].reactions, { name = name, count = 1 })
end
assert(
  reaction_header():find(
    "  :heart:  :tada:  :white_check_mark:  :fire:  :rocket:  :eyes:  :thumbsup:  :thumbsdown:",
    1,
    true
  )
)

assert(channel_layout:find("channel root <tag> & &lt; &quot; @ドット <@U1> next Example link", 1, true))
assert(channel_layout:find(os.date("%Y-%m-%d", 5), 1, true))
local colored_sender, pixel_rows, highlighted_link, highlighted_code = false, 0, false, false
for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(buf, ns, 0, -1, { details = true })) do
  if mark[4].hl_group == "SlackBufAuthor" and mark[3] == 5 and mark[4].end_col == #"     Avery" then
    colored_sender = true
  end
  if mark[4].hl_group == "SlackBufLink" and mark[4].url == "https://example.com/a?a=1&b=2" then
    highlighted_link = true
  end
  if mark[4].hl_group == "SlackBufInlineCode" then
    highlighted_code = true
  end
end
local avatar_ns = vim.api.nvim_get_namespaces()["slackbuf-avatars"]
local function avatar_count(prefix)
  local count = 0
  for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(buf, avatar_ns, 0, -1, { details = true })) do
    local pixels = mark[4].virt_text
    if pixels and #pixels == 4 and pixels[1][2]:match(prefix) then
      count = count + 1
      assert(mark[3] == 0 and mark[4].virt_text_pos == "overlay")
    end
  end
  return count
end
pixel_rows = avatar_count("^SlackBufPixel")
settle_avatars()
assert(
  vim.wait(1000, function()
    return #avatars > 0 and avatars[#avatars][2][2][1].user == "U2"
  end),
  "channel avatar fetch must request the actual sender"
)
local face = {}
for i = 1, 16 do
  face[i] = i <= 4 and "ff0000ff" or "0000ffff"
end
vim.cmd.normal({ bang = true, args = { "Giavatar draft" } })
local tick, pos = vim.api.nvim_buf_get_changedtick(buf), vim.api.nvim_win_get_cursor(0)
vim.fn["slackbuf#event"](avatars[#avatars][2][1], "avatars", { U2 = face })
assert(avatar_count("^SlackBufPhoto_ff0000_0000ff") == 1 and avatar_count("^SlackBufPhoto_0000ff_0000ff") == 1)
assert(
  vim.api.nvim_buf_get_changedtick(buf) == tick and vim.deep_equal(vim.api.nvim_win_get_cursor(0), pos),
  "arriving avatars must not repaint the draft or move the cursor"
)
local theme_win = vim.api.nvim_get_current_win()
vim.cmd.new()
vim.cmd.colorscheme("default")
vim.cmd.close()
assert(vim.api.nvim_get_current_win() == theme_win)
local photo_hl = vim.api.nvim_get_hl(0, { name = "SlackBufPhoto_ff0000_0000ff", link = false })
assert(
  photo_hl.fg == 0xff0000 and photo_hl.bg == 0x0000ff,
  "avatar colors must survive a theme change in another buffer"
)
assert(avatar_count("^SlackBufPhoto_ff0000_0000ff") == 1)
assert(
  vim.api.nvim_buf_get_changedtick(buf) == tick and vim.deep_equal(vim.api.nvim_win_get_cursor(0), pos),
  "theme changes must preserve the draft and cursor"
)
vim.api.nvim_buf_set_lines(buf, -2, -1, false, { "" })
assert(
  colored_sender and pixel_rows == 2 and highlighted_link and highlighted_code,
  "message presentation marks missing"
)
assert(read_view():find("#general", 1, true))
local original_open, opened = vim.ui.open, {}
vim.ui.open = function(url)
  opened[#opened + 1] = url
  return {}
end
local function link_cursor(label)
  for i, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
    local first = line:find(label, 1, true)
    if first then
      vim.api.nvim_win_set_cursor(0, { i, first - 1 })
      return
    end
  end
  error("missing link label: " .. label)
end
local before_link = #calls
link_cursor("Example link")
use_map("<CR>")
assert(
  opened[1] == "https://example.com/a?a=1&b=2" and #calls == before_link,
  "the label must open its decoded URL rather than its thread"
)
vim.cmd.SlackBufMore()
assert(calls[#calls][2][2] == "C456" and calls[#calls][2][3] == "older-channel")
deliver("history", { cursor = "", messages = { { user = "U1", text = "older channel", ts = "4.000001" } } })
for i, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
  if line:find("channel root", 1, true) then
    vim.api.nvim_win_set_cursor(0, { i, 0 })
    break
  end
end
use_map("<CR>")
assert(calls[#calls][1] == "thread" and calls[#calls][2][2] == "C456" and calls[#calls][2][3] == "5.000001")
deliver(
  "thread",
  {
    cursor = "",
    messages = {
      {
        user = "U1",
        text = "channel root <https://example.com/thread|日本語リンク>",
        ts = "5.000001",
        reply_count = 0,
      },
    },
  }
)
before_link = #calls
link_cursor("日本語リンク")
use_map("<CR>")
assert(opened[2] == "https://example.com/thread" and #calls == before_link, "links must also work inside threads")
vim.ui.open = original_open
vim.cmd.normal({ bang = true, args = { "GiChannel reply &lt;" } })
vim.fn.confirm = function(question, _, default)
  assert(question:find("#general", 1, true) and question:find("thread reply", 1, true) and default == 2)
  return 1
end
vim.cmd.write()
assert(calls[#calls][1] == "post" and calls[#calls][2][2] == "C456" and calls[#calls][2][3] == "5.000001")
deliver("posted", { ts = "6.000001", user = "U2" })
assert(avatar_count("^SlackBufPhoto") >= 2, "confirmed posts must use the sender avatar returned by Slack")
assert(read_view():find("Channel reply &lt;", 1, true), "local drafts are already literal")
if vim.fn.has("mac") == 1 then
  local original_system = vim.system
  local source = vim.fs.joinpath(test_home, "clipboard fixture.png")
  vim.fn.writefile({ "original attachment bytes" }, source)
  local clipboard = {}
  vim.system = function(args)
    assert(args[1] == "/usr/bin/osascript", "must not invoke real clipboard in this test")
    return {
      wait = function()
        return { code = 0, stdout = vim.json.encode(clipboard) }
      end,
    }
  end
  local function paste(suffix)
    vim.api.nvim_feedkeys("Gi" .. vim.keycode("<C-v>") .. suffix .. vim.keycode("<Esc>"), "xt", false)
  end
  paste("z")
  assert(
    vim.api.nvim_buf_get_lines(buf, -2, -1, false)[1] == "z",
    "text-only clipboard must preserve native Ctrl-V: " .. vim.inspect(vim.api.nvim_buf_get_lines(buf, -2, -1, false))
  )
  vim.api.nvim_buf_set_lines(buf, -2, -1, false, { "" })
  clipboard = { source }
  local before_paste = #calls
  paste("")
  assert(#calls == before_paste, "pasting must not make a Slack request")
  local function draft_line()
    return vim.api.nvim_buf_get_lines(buf, -2, -1, false)[1]
  end
  local first = "[Attachment 1: clipboard fixture.png]"
  assert(draft_line() == first, "the label must be editable buffer text")
  vim.api.nvim_feedkeys("G0D", "xt", false)
  assert(draft_line() == "", "native D must delete the attachment label")
  vim.cmd.write()
  assert(#calls == before_paste, "a deleted label must not send its attachment")
  vim.api.nvim_feedkeys("u", "xt", false)
  assert(draft_line() == first, "native Undo must restore the attachment label: " .. vim.inspect(draft_line()))
  vim.api.nvim_feedkeys("GA " .. vim.keycode("<C-v>") .. " hello" .. vim.keycode("<Esc>"), "xt", false)
  local second = "[Attachment 2: clipboard fixture.png]"
  assert(draft_line() == first .. " " .. second .. " hello", vim.inspect(draft_line()))
  vim.cmd.normal({ bang = true, args = { "G0" .. tostring(#first + 1) .. "x" } })
  assert(draft_line() == second .. " hello", "first attachment should be removable independently")
  vim.fn.writefile({ "changed after paste" }, source)
  vim.fn.confirm = function(prompt)
    assert(prompt:find("1 attachment", 1, true) and prompt:find("thread reply", 1, true))
    return 1
  end
  vim.cmd.write()
  local method, args = unpack(calls[#calls])
  assert(method == "post" and args[2] == "C456" and args[3] == "5.000001" and args[4] == " hello")
  assert(#args[5] == 1 and args[5][1].name == "clipboard fixture.png")
  local staged = args[5][1].path
  assert(vim.fn.readfile(staged)[1] == "original attachment bytes", "stage must be independent of original file")
  deliver("post_error", "fixture upload failed")
  assert(vim.uv.fs_stat(staged), "known upload failures must preserve files for explicit retry")
  vim.cmd.write()
  deliver("attachments_posted", {})
  assert(not vim.uv.fs_stat(staged), "successful shares must clean up local staged files")
  assert(calls[#calls][1] == "thread", "refresh after posting must keep the original thread")
  deliver("thread", {
    cursor = "",
    messages = {
      { user = "U1", text = "channel root", ts = "5.000001", reply_count = 0 },
      { user = "U2", text = "", ts = "7.000001", files = { { name = "clipboard fixture.png" } } },
    },
  })
  assert(read_view():find("[Attachment: clipboard fixture.png]", 1, true))
  vim.system = original_system
end
use_map("-")
assert(read_view():find("older channel", 1, true))
use_map("-")
assert(vim.bo.buftype == "nofile" and vim.trim(vim.api.nvim_get_current_line()) == "#general")
deliver("conversations", items)
picker = nil
vim.cmd.SlackBufSelect()
deliver("conversations", items)
assert(vim.wait(1000, function()
  return picker ~= nil
end))
picker(2)
assert(vim.wait(1000, function()
  return calls[#calls][1] == "history" and calls[#calls][2][2] == "G789"
end))
deliver("history", { cursor = "", messages = {} })
assert(read_view():find("#secret (private)", 1, true))
picker = nil
vim.cmd.SlackBufSelect()
deliver("conversations", items)
assert(vim.wait(1000, function()
  return picker ~= nil
end))
vim.cmd.SlackBufLogout()
assert(calls[#calls][1] == "logout")
deliver("logged_out", "")
local after_logout = #calls
picker()
assert(#calls == after_logout and not vim.api.nvim_buf_is_valid(buf))
vim.cmd.SlackBuf()
assert(calls[#calls][1] == "browser_workspaces" and #calls[#calls][2] == 1, "reopen the workspace picker")
deliver("logged_in", { id = "T123", name = "Workspace", user_id = "U123" })
assert(calls[#calls][1] == "conversations", "login must load the home list")
print("SlackBuf RPC, selector, and Neovim buffer checks passed (no external login)")
