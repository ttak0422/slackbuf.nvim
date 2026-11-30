local M = {}
local uv = vim.uv

local function location()
  local root = vim.env.XDG_STATE_HOME
  if not root or not vim.startswith(root, "/") then
    local home = uv.os_homedir()
    if not home then
      return
    end
    root = vim.fs.joinpath(home, ".local", "state")
  end
  local dir = vim.fs.joinpath(root, "slackbuf")
  return vim.fs.joinpath(dir, "last-desktop-workspace.json"), dir
end

local function valid(row)
  return type(row) == "table"
    and type(row.team) == "string"
    and #row.team <= 51
    and row.team:match("^T[A-Z0-9]+$")
    and type(row.user) == "string"
    and #row.user <= 51
    and row.user:match("^[UW][A-Z0-9]+$")
    and (row.profile == "Slack Desktop" or row.profile == "Mac App Store")
end

function M.load()
  local path = location()
  local st = path and uv.fs_lstat(path)
  if not st or st.type ~= "file" or st.size > 512 then
    return
  end
  local fd = uv.fs_open(path, "r", 0)
  if not fd then
    return
  end
  local data = uv.fs_read(fd, 513, 0)
  uv.fs_close(fd)
  if not data or #data > 512 then
    return
  end
  local ok, row = pcall(vim.json.decode, data)
  if ok and valid(row) then
    return row
  end
end

function M.save(team, profile, user)
  local row = { team = team, profile = profile, user = user }
  local path, dir = location()
  if not path or not valid(row) then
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
  local data = vim.json.encode(row)
  local written = uv.fs_write(fd, data, 0)
  local closed = uv.fs_close(fd)
  if written ~= #data or not closed or not uv.fs_rename(tmp, path) then
    uv.fs_unlink(tmp)
  end
end

function M.clear()
  local path = location()
  if path then
    uv.fs_unlink(path)
  end
end

return M
