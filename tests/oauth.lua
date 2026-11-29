vim.opt.rtp:prepend(vim.fn.getcwd())
vim.env.SLACKBUF_AUTH_MODE = "oauth"
vim.g.slackbuf_auth_mode = "session"
vim.g.slackbuf_oauth_client_id = "123.456"
vim.cmd.runtime("plugin/slackbuf.lua")
assert(vim.fn.exists(":SlackBufOAuth") == 0)
local calls, open_urls = {}, {}
vim.fn["slackbuf#notify"] = function(method, args)
  table.insert(calls, { method = method, args = args })
  return 1
end
vim.fn.inputsecret = function()
  error("OAuth mode opened a secret prompt")
end
vim.ui.open = function(url)
  open_urls[#open_urls + 1] = url
  return {}
end
vim.notify = function() end
vim.cmd("SlackBufWorkspace!")
assert(#calls == 0)
vim.cmd.SlackBuf()
assert(calls[1].method == "login_oauth" and calls[1].args[2] == "123.456")
local auth = require("slackbuf")
local id = calls[1].args[1]
auth.event(id, "oauth_url", "https://slack.com/oauth/v2/authorize?fixture")
assert(vim.wait(1000, function()
  return #open_urls == 1
end))
auth.event(id, "logged_in", { id = "T123", user_id = "U123", name = "Fixture" })
assert(calls[2].method == "conversations")
vim.cmd.SlackBufLogout()
auth.event(calls[#calls].args[1], "logged_out", "")
vim.env.SLACKBUF_AUTH_MODE = nil
vim.cmd.SlackBuf()
assert(calls[#calls].method == "browser_workspaces")
local selection
vim.ui.select = function(items, _, cb)
  selection = { items = items, callback = cb }
end
auth.event(calls[#calls].args[1], "browser_workspaces", {})
assert(vim.wait(1000, function()
  return selection ~= nil
end))
for _, item in ipairs(selection.items) do
  assert(not item.oauth, "session mode must not offer OAuth")
end
selection.callback(nil)
selection = nil
vim.g.slackbuf_auth_mode = "both"
vim.cmd.SlackBuf()
auth.event(calls[#calls].args[1], "browser_workspaces", {})
assert(vim.wait(1000, function()
  return selection ~= nil
end))
local official
for _, item in ipairs(selection.items) do
  if item.oauth then
    official = item
  end
end
selection.callback(assert(official, "mixed mode must offer OAuth"))
assert(calls[#calls].method == "login_oauth")
