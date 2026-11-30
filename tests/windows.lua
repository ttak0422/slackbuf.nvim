vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
vim.g.slackbuf_poll_interval = 0
vim.cmd.runtime("plugin/slackbuf.lua")

local api = vim.api
local calls, notices = {}, {}
local slack = require("slackbuf")
vim.fn["slackbuf#notify"] = function(method, args)
  calls[#calls + 1] = { method = method, args = args }
  return 1
end
vim.notify = function(msg)
  notices[#notices + 1] = msg
end

local function last(method)
  for i = #calls, 1, -1 do
    if calls[i].method == method then
      return calls[i].args
    end
  end
  error("No request: " .. method)
end

local function body(buf)
  return table.concat(api.nvim_buf_get_lines(buf, 0, -1, false), "\n")
end

local function message(ts, text)
  return { ts = ts, text = text, user = "U1" }
end

local function enter_row(buf, text)
  for i, line in ipairs(api.nvim_buf_get_lines(buf, 0, -1, false)) do
    if line:find(text, 1, true) then
      api.nvim_win_set_cursor(0, { i, 0 })
      for _, map in ipairs(api.nvim_buf_get_keymap(buf, "n")) do
        if map.lhs == "<CR>" then
          map.callback()
          return
        end
      end
    end
  end
  error("No row for " .. text)
end

local win_a, editor_a = api.nvim_get_current_win(), api.nvim_get_current_buf()
vim.cmd.SlackBuf()
slack.event(last("browser_workspaces")[1], "logged_in", { id = "T1", name = "Workspace", user_id = "USELF" })
local home_a, buf_a = last("conversations")[1], api.nvim_get_current_buf()
assert(api.nvim_buf_get_lines(buf_a, 0, 1, false)[1] == "Workspace · Conversations")
vim.cmd.vnew()
local win_b, editor_b = api.nvim_get_current_win(), api.nvim_get_current_buf()
vim.cmd.SlackBuf()
local home_b, buf_b = last("conversations")[1], api.nvim_get_current_buf()
assert(home_a ~= home_b and buf_a ~= buf_b)

local convo_a = { id = "C1", name = "first", kind = "public_channel" }
local convo_b = { id = "C2", name = "second", kind = "public_channel" }
slack.event(home_a, "conversations", { items = { convo_a } })
assert(api.nvim_get_current_win() == win_b, "a background response must not steal focus")
assert(body(buf_b):find("Loading conversations", 1, true))
slack.event(home_b, "conversations_page", { items = { convo_b } })
assert(not body(buf_b):find("Loading conversations", 1, true), "warm list must not reserve temporary rows")
local warm = body(buf_b)
slack.event(home_b, "conversations", { items = { convo_b } })
assert(body(buf_b) == warm, "an unchanged snapshot must not shift the warm list")
assert(body(buf_a):find("#first", 1, true) and not body(buf_a):find("#second", 1, true))
assert(body(buf_b):find("#second", 1, true) and not body(buf_b):find("#first", 1, true))

enter_row(buf_b, "#second")
local history_b = last("history")
api.nvim_set_current_win(win_a)
enter_row(buf_a, "#first")
local history_a = last("history")
assert(history_a[2] == "C1" and history_b[2] == "C2")
slack.event(history_b[1], "history", { messages = { message("2.000001", "second root") } })
slack.event(history_a[1], "history", { messages = { message("1.000001", "first root") } })
assert(api.nvim_buf_get_lines(buf_a, 0, 1, false)[1] == "Workspace / #first")
enter_row(buf_a, "first root")
local thread_a = last("thread")
api.nvim_set_current_win(win_b)
enter_row(buf_b, "second root")
local thread_b = last("thread")
assert(thread_a[2] == "C1" and thread_a[3] == "1.000001")
assert(thread_b[2] == "C2" and thread_b[3] == "2.000001")
slack.event(thread_b[1], "thread", {
  messages = { message("2.000001", "second root"), message("2.000002", "second reply") },
})
slack.event(thread_a[1], "thread", {
  messages = { message("1.000001", "first root"), message("1.000002", "first reply") },
})
assert(api.nvim_buf_get_lines(buf_a, 0, 1, false)[1]:match("^Workspace / #first › Thread"))
assert(body(buf_a):find("first reply", 1, true) and not body(buf_a):find("second reply", 1, true))
assert(body(buf_b):find("second reply", 1, true) and not body(buf_b):find("first reply", 1, true))
api.nvim_buf_set_lines(buf_b, -2, -1, false, { "unsent second draft" })
local previous_confirm = vim.fn.confirm
vim.fn.confirm = function()
  error("Switching between a thread and history should not ask to discard")
end
vim.api.nvim_feedkeys("-", "xt", false)
assert(not body(buf_b):find("unsent second draft", 1, true), "thread draft leaked to the channel composer")
assert(body(buf_b):find("↳ Draft", 1, true), "a draft alone must have a thread row")
assert(not body(buf_a):find("↳ Draft", 1, true), "thread draft marker crossed windows")
api.nvim_buf_set_lines(buf_b, -2, -1, false, { "separate parent draft" })
enter_row(buf_b, "second root")
local resumed = last("thread")
assert(resumed[1] ~= thread_b[1] and resumed[2] == "C2" and resumed[3] == "2.000001")
slack.event(thread_b[1], "thread", { messages = { message("2.000003", "stale reply") } })
slack.event(resumed[1], "thread", { messages = { message("2.000001", "second root") } })
assert(body(buf_b):find("unsent second draft", 1, true), "same thread must restore its draft after reload")
assert(not body(buf_b):find("separate parent draft", 1, true) and not body(buf_b):find("stale reply", 1, true))
assert(vim.bo[buf_b].modified and not body(buf_a):find("unsent second draft", 1, true))
vim.api.nvim_feedkeys("-", "xt", false)
assert(body(buf_b):find("separate parent draft", 1, true), "parent has its own independent draft")
api.nvim_buf_set_lines(buf_b, -2, -1, false, { "" })
-- The parked thread draft, not a current edit, must block logout.
vim.cmd.SlackBufLogout()
assert(notices[#notices] == "Finish or discard Slack drafts in all windows first")
vim.api.nvim_feedkeys("-", "xt", false)
slack.event(last("conversations")[1], "conversations", { items = { convo_b } })
enter_row(buf_b, "#second")
local second_root = message("2.000001", "second root")
second_root.reply_count = 1
slack.event(last("history")[1], "history", { messages = { second_root } })
assert(body(buf_b):find("↳ 1 reply (Draft)", 1, true), "draft augments the server count")
enter_row(buf_b, "1 reply (Draft)")
slack.event(last("thread")[1], "thread", { messages = { message("2.000001", "second root") } })
assert(body(buf_b):find("unsent second draft", 1, true))
for _, call in ipairs(calls) do
  assert(call.method ~= "post", "navigating drafts must never send")
end
vim.fn.confirm = previous_confirm

api.nvim_set_current_win(win_a)
vim.cmd.SlackBufLogout()
assert(notices[#notices] == "Finish or discard Slack drafts in all windows first")
vim.cmd.SlackBuf()
assert(api.nvim_get_current_buf() == editor_a)
assert(api.nvim_win_get_buf(win_b) == buf_b and body(buf_b):find("unsent second draft", 1, true))
vim.cmd.SlackBuf()
assert(api.nvim_win_get_buf(win_a) == buf_a)
local pending_a = last("conversations")[1]
vim.cmd.SlackBuf()
assert(last("cancel_conversations")[1] == pending_a and api.nvim_get_current_buf() == editor_a)
slack.event(pending_a, "conversations", { items = { convo_a } })
assert(api.nvim_win_get_buf(win_b) == buf_b and body(buf_b):find("unsent second draft", 1, true))
api.nvim_set_current_win(win_b)
api.nvim_buf_set_lines(buf_b, -2, -1, false, { "" })
vim.api.nvim_feedkeys("-", "xt", false)
assert(body(buf_b):find("↳ 1 reply", 1, true))
assert(not body(buf_b):find("(Draft)", 1, true), "clearing the draft removes the marker, not the reply count")
vim.cmd.SlackBuf()
assert(api.nvim_get_current_buf() == editor_b)
assert(api.nvim_win_get_buf(win_a) == editor_a)
-- :split copies the visible buffer initially. The new window still owns a
-- new SlackBuf if invoked there, and toggling it must not move the original.
api.nvim_set_current_win(win_a)
vim.cmd.SlackBuf()
local original_request = last("conversations")[1]
vim.cmd.split()
local win_c = api.nvim_get_current_win()
assert(api.nvim_get_current_buf() == buf_a and win_c ~= win_a)
vim.cmd.SlackBuf()
local copy_request, buf_c = last("conversations")[1], api.nvim_get_current_buf()
assert(copy_request ~= original_request and buf_c ~= buf_a)
vim.cmd.close()
assert(last("cancel_conversations")[1] == copy_request)
slack.event(copy_request, "conversations", { items = { convo_b } })
slack.event(original_request, "conversations", { items = { convo_a } })
assert(api.nvim_win_get_buf(win_a) == buf_a and body(buf_a):find("#first", 1, true))
assert(
  vim.wait(1000, function()
    return not api.nvim_buf_is_valid(buf_c)
  end),
  "closed window left an idle Slack buffer"
)
print("SlackBuf independent windows, thread responses and drafts checks passed")
