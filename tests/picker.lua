vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
for _, path in ipairs(vim.split(vim.env.TELESCOPE_RTP or "", ":", { trimempty = true })) do
  vim.opt.rtp:prepend(path)
end
vim.cmd.runtime("plugin/slackbuf.lua")
local requests = {}
vim.fn["slackbuf#notify"] = function(method, args)
  requests[#requests + 1] = { method, args }
end
local function reply(id, kind, payload)
  vim.fn["slackbuf#event"](id, kind, payload)
end
local state = require("telescope.actions.state")
local actions = require("telescope.actions")
local function current_picker()
  local prompt = vim.api.nvim_get_current_buf()
  assert(vim.bo[prompt].filetype == "TelescopePrompt", "Telescope must open before Slack replies")
  return state.get_current_picker(prompt), prompt
end
local function matches(picker, n)
  return vim.wait(2000, function()
    return picker.manager and picker.manager:num_results() == n
  end)
end
vim.cmd.SlackBuf()
assert(requests[#requests][1] == "browser_workspaces")
reply(requests[#requests][2][1], "logged_in", { id = "T1", name = "Fixture", user_id = "U123" })
vim.cmd.SlackBufSelect()
local picker, prompt = current_picker()
assert(requests[#requests][1] == "conversations")
local id = requests[#requests][2][1]
assert(picker.results_title:find("Loading", 1, true))
picker:set_prompt("general")
local local_channel = { id = "C1", kind = "public_channel", name = "local" }
local general_channel = { id = "C2", kind = "public_channel", name = "general", has_unread = true }
reply(id, "conversations_page", { items = { local_channel } })
assert(matches(picker, 0))
reply(id, "conversations_page", { items = { general_channel } })
assert(matches(picker, 1) and picker:_get_prompt() == "general")
local general_other = { id = "C3", kind = "public_channel", name = "general-other" }
local originally_selected = picker:get_selection()
assert(originally_selected and originally_selected.value.id == "C2")
assert(originally_selected.display == "● #general" and originally_selected.ordinal == "#general")
reply(id, "conversations_page", { items = { general_other } })
assert(matches(picker, 2))
assert(
  vim.wait(1000, function()
    return picker:get_selection() == originally_selected
  end),
  "later results must not move selection to another conversation"
)
reply(id, "conversations", { items = { local_channel, general_channel, general_other } })
assert(picker.results_title == "Conversations" and picker:_get_prompt() == "general")
actions.close(prompt)
assert(vim.wait(1000, function()
  return not vim.api.nvim_buf_is_loaded(prompt)
end))
vim.cmd.SlackBufSelect()
local cached, other = current_picker()
assert(cached ~= picker and matches(cached, 3), "the new picker must show cached candidates immediately")
id = requests[#requests][2][1]
actions.close(other)
assert(requests[#requests][1] == "cancel_conversations" and requests[#requests][2][1] == id)
reply(id, "conversations", { items = { { id = "C4", kind = "public_channel", name = "late" } } })
vim.cmd.SlackBufSelect()
local third, third_prompt = current_picker()
assert(matches(third, 3), "late responses must not replace the last complete cache")
third:set_prompt("general")
assert(matches(third, 2))
assert(vim.wait(1000, function()
  return third:get_selection() and third:get_selection().value.id == "C2"
end))
actions.select_default(third_prompt)
assert(vim.wait(1000, function()
  return requests[#requests][1] == "history" and requests[#requests][2][2] == "C2"
end))
print("SlackBuf Telescope incremental picker checks passed")
