local timestamp = require("slackbuf.timestamp")
local uv = vim.uv
local M = {}

local function valid_id(id, pattern)
  return type(id) == "string" and #id <= 51 and id:match(pattern)
end

function M.account(team, user)
  if not valid_id(team, "^T[A-Z0-9]+$") or not valid_id(user, "^[UW][A-Z0-9]+$") then
    return
  end
  local state = vim.env.XDG_STATE_HOME
  if not state or not vim.startswith(state, "/") then
    local home = uv.os_homedir()
    if not home then
      return
    end
    state = vim.fs.joinpath(home, ".local", "state")
  end
  return vim.fs.joinpath(state, "slackbuf", "thread-read", team, user)
end

local function location(account, channel, root)
  if not account or not valid_id(channel, "^[CDG][A-Z0-9]+$") or not timestamp.parts(root) or #root > 32 then
    return
  end
  local dir = vim.fs.joinpath(account, channel)
  return vim.fs.joinpath(dir, root), dir
end

local function read(path)
  local st = uv.fs_lstat(path)
  if not st or st.type ~= "file" or st.size > 32 then
    return
  end
  local fd = uv.fs_open(path, "r", 0)
  if not fd then
    return
  end
  local value = uv.fs_read(fd, 33, 0)
  uv.fs_close(fd)
  return timestamp.parts(value) and #value <= 32 and value or nil
end

function M.unread(account, channel, message)
  local latest = message.latest_reply
  local root = message.ts
  if not timestamp.parts(latest) or not timestamp.parts(root) or not timestamp.before(root, latest) then
    return false
  end
  local path = location(account, channel, root)
  local seen = path and read(path)
  return seen ~= nil and not timestamp.before(seen, root) and timestamp.before(seen, latest)
end

function M.record(account, channel, root, messages)
  local path, dir = location(account, channel, root)
  if not path then
    return
  end
  local latest = root
  for _, message in ipairs(messages) do
    if
      (not message.thread_ts or message.thread_ts == root)
      and timestamp.parts(message.ts)
      and #message.ts <= 32
      and timestamp.before(latest, message.ts)
    then
      latest = message.ts
    end
  end
  local seen = read(path)
  if latest == root or (seen and not timestamp.before(seen, latest)) then
    return
  end
  local ok = pcall(vim.fn.mkdir, dir, "p", 448)
  if not ok then
    return
  end
  local fd, tmp = uv.fs_mkstemp(path .. ".XXXXXX")
  if not fd then
    return
  end
  local written = uv.fs_write(fd, latest, 0)
  local closed = uv.fs_close(fd)
  if written ~= #latest or not closed or not uv.fs_rename(tmp, path) then
    uv.fs_unlink(tmp)
  end
end

return M
