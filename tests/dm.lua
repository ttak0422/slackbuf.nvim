vim.opt.rtp:prepend(vim.fn.getcwd())
for _, path in ipairs(vim.split(vim.env.TELESCOPE_RTP or "", ":", { trimempty = true })) do
  vim.opt.rtp:prepend(path)
end
vim.cmd.runtime("plugin/slackbuf.lua")
vim.g.slackbuf_auth_mode = "session"
local calls = {}
vim.fn["slackbuf#notify"] = function(method, args)
  calls[#calls + 1] = { method = method, args = args }
  return 1
end
local slack = require("slackbuf")
local state = require("telescope.actions.state")
local actions = require("telescope.actions")
local function latest()
  return calls[#calls]
end
local function results(picker, count)
  assert(vim.wait(3000, function()
    return picker.manager and picker.manager:num_results() == count
  end, 10))
end
vim.cmd.SlackBuf()
slack.event(latest().args[1], "logged_in", { id = "T1", name = "Fixture", user_id = "USELF" })
assert(latest().method == "conversations")
slack.event(latest().args[1], "conversations", { items = { { id = "D1", kind = "im", name = "Known" } } })
local home = vim.api.nvim_get_current_buf()
assert(table.concat(vim.api.nvim_buf_get_lines(home, 0, -1, false), "\n"):find("N New DM", 1, true))
vim.fn.maparg("N", "n", false, true).callback()
assert(latest().method == "dm_people")
local id = latest().args[1]
local prompt = vim.api.nvim_get_current_buf()
local picker = state.get_current_picker(prompt)
assert(picker and picker.prompt_title:find("New DM", 1, true))
picker:set_prompt("targethandle")
local batch = {}
for i = 1, 1500 do
  batch[i] = { kind = "person", id = "U" .. i, name = "A contact " .. i }
end
slack.event(id, "conversations_page", { items = batch })
results(picker, 0)
local target = { kind = "person", id = "UTARGET", name = "検索相手", handle = "targethandle" }
slack.event(id, "conversations_page", { items = { target } })
results(picker, 1)
assert(picker:_get_prompt() == "targethandle" and latest().method == "dm_people", "query must not issue an API call")
slack.event(id, "conversations", { items = {} })
results(picker, 1)
actions.close(prompt)
local calls_before = #calls
vim.cmd.SlackBufNewDM()
assert(#calls == calls_before, "complete directory should be cached for this workspace")
prompt = vim.api.nvim_get_current_buf()
picker = state.get_current_picker(prompt)
picker:set_prompt("targethandle")
results(picker, 1)
assert(vim.wait(1000, function()
  return picker:get_selection() and picker:get_selection().value.id == "UTARGET"
end))
actions.select_default(prompt)
assert(vim.wait(1000, function()
  return latest().method == "open_dm"
end))
assert(latest().args[2] == "UTARGET")
slack.event(latest().args[1], "dm_opened", { id = "D2", user = "UTARGET", kind = "im" })
assert(latest().method == "history" and latest().args[2] == "D2")
for _, call in ipairs(calls) do
  assert(call.method ~= "post", "choosing a recipient must not send a message")
end
print("SlackBuf new-DM picker checked with 1,501 synthetic users")

-- The directory and normal list may both omit an existing Slack Connect DM.
-- The explicit fallback must open its known conversation directly. It must not
-- replace the filtered list's cached snapshot.
vim.cmd.SlackBufSelect()
prompt = vim.api.nvim_get_current_buf()
picker = state.get_current_picker(prompt)
assert(latest().method == "conversations")
results(picker, 1)
actions.close(prompt)
vim.cmd("SlackBufSelect!")
prompt = vim.api.nvim_get_current_buf()
picker = state.get_current_picker(prompt)
assert(latest().method == "conversations_all" and picker.prompt_title:find("All conversations", 1, true))
slack.event(latest().args[1], "conversations", { items = { { id = "DEXTERNAL", kind = "im", user = "UEXTERNAL" } } })
results(picker, 1)
assert(vim.wait(1000, function()
  return picker:get_selection() and picker:get_selection().value.id == "DEXTERNAL"
end))
actions.select_default(prompt)
assert(vim.wait(1000, function()
  return latest().method == "history" and latest().args[2] == "DEXTERNAL"
end))
vim.cmd.SlackBufSelect()
prompt = vim.api.nvim_get_current_buf()
picker = state.get_current_picker(prompt)
results(picker, 1)
assert(vim.wait(1000, function()
  return picker:get_selection() and picker:get_selection().value.id == "D1"
end))
actions.close(prompt)
