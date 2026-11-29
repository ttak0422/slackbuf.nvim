vim.opt.rtp:prepend(vim.fn.getcwd())
vim.cmd.runtime("plugin/slackbuf.lua")
assert(vim.fn.exists(":SlackBufWorkspace") == 2)
assert(vim.fn.exists(":SlackBufLogin") == 0 and vim.fn.exists(":SlackBufBrowserLogin") == 0)

local calls, notices = {}, {}
vim.fn["slackbuf#notify"] = function(method, args)
  calls[#calls + 1] = { method = method, args = args }
  return 1
end
vim.fn.inputsecret = function()
  error("unexpected secret prompt")
end
vim.notify = function(message)
  notices[#notices + 1] = message
end
vim.g.slackbuf_auth_mode = "session"
local ok, err = pcall(vim.cmd, "SlackBufWorkspace!")
assert(not ok and tostring(err):find("E477", 1, true) and #calls == 0, "manual command must be rejected")

local real_has = vim.fn.has
vim.fn.has = function(feature)
  return feature == "mac" and 1 or real_has(feature)
end
local select_cb, rows
vim.ui.select = function(choices, opts, cb)
  assert(opts.prompt == "SlackBuf · Choose a workspace")
  rows = choices
  select_cb = function(idx)
    cb(idx and choices[idx] or nil)
  end
end
local function pick(kind, workspaces, index)
  local pending = calls[#calls]
  require("slackbuf").event(pending.args[1], kind, workspaces)
  assert(vim.wait(1000, function()
    return select_cb ~= nil
  end))
  local cb = select_cb
  select_cb = nil
  if index then
    assert(rows[index], "expected choice is missing")
  end
  cb(index)
end

vim.cmd.SlackBuf()
assert(calls[#calls].method == "browser_workspaces")
pick("browser_workspaces", {}, nil)
assert(#calls == 1, "cancelling started discovery")
vim.cmd.SlackBuf()
pick("browser_workspaces", {}, 1)
assert(calls[#calls].method == "desktop_workspaces")
assert(#calls[#calls].args == 1)
pick("desktop_workspaces", {
  { id = "T2", name = "Personal", profile = "Slack Desktop" },
  { id = "T2", name = "Personal", profile = "Mac App Store" },
}, 2)
local login = calls[#calls]
assert(login.method == "login_desktop" and #login.args == 3)
assert(login.args[2] == "T2" and login.args[3] == "Mac App Store")
assert(rows[1].label == "Personal · Slack Desktop" and rows[2].label == "Personal · Mac App Store")
require("slackbuf").event(calls[#calls].args[1], "logged_in", { id = "T2", name = "Personal", user_id = "U123" })
assert(calls[#calls].method == "conversations", "selected workspace did not open")

vim.cmd.SlackBufLogout()
assert(calls[#calls].method == "logout")
require("slackbuf").event(calls[#calls].args[1], "logged_out", "")
vim.fn.has = function(feature)
  return feature == "mac" and 0 or real_has(feature)
end
vim.cmd.SlackBuf()
local before = #calls
assert(calls[before].method == "browser_workspaces")
require("slackbuf").event(calls[before].args[1], "browser_workspaces", {})
assert(vim.wait(1000, function()
  return notices[#notices] and notices[#notices]:find("requires macOS", 1, true) ~= nil
end))
assert(select_cb == nil and #calls == before, "empty session list must not offer manual sign-in")
vim.cmd.SlackBufWorkspace()
pick("browser_workspaces", { { id = "T3", name = "Saved" } }, 1)
assert(calls[#calls].method == "login_profile", "legacy saved workspace did not connect")
