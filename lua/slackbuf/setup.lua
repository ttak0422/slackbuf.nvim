local M = {}
local uv = vim.uv
local apps_url = "https://api.slack.com/apps"

local function config_file()
  local root = vim.env.XDG_CONFIG_HOME
  if not root or root == "" then
    root = vim.fn.expand("~/.config")
  end
  return vim.fs.joinpath(root, "slackbuf", "oauth.json")
end

local function client_id(v)
  if type(v) ~= "string" then
    return nil
  end
  v = vim.trim(v)
  if v:match("^%d+%.%d+$") and #v <= 80 then
    return v
  end
end

local function read_client_id(path)
  local ok, lines = pcall(vim.fn.readfile, path, "", 1)
  if not ok or not lines[1] or #lines[1] > 256 then
    return nil
  end
  local decoded, value = pcall(vim.json.decode, lines[1])
  if decoded and type(value) == "table" then
    return client_id(value.client_id)
  end
end

function M.load()
  local path = config_file()
  local _, _, err = uv.fs_lstat(path)
  if err ~= "ENOENT" then
    return read_client_id(path), false
  end
  local legacy = vim.fs.joinpath(vim.fn.stdpath("state"), "slackbuf", "oauth.json")
  local id = read_client_id(legacy)
  return id, id ~= nil
end

function M.save(id)
  id = client_id(id)
  if not id then
    return false
  end
  local path = config_file()
  if not pcall(vim.fn.mkdir, vim.fs.dirname(path), "p", 448) then
    return false
  end
  local fd, tmp = uv.fs_mkstemp(path .. ".XXXXXX")
  if not fd then
    return false
  end
  local content = vim.json.encode({ client_id = id }) .. "\n"
  local size = uv.fs_write(fd, content, 0)
  local closed = uv.fs_close(fd)
  if size == #content and closed and uv.fs_rename(tmp, path) then
    return true
  end
  uv.fs_unlink(tmp)
  return false
end

local function show_manifest(manifest, proceed, cancel)
  local buf = vim.api.nvim_create_buf(false, true)
  vim.bo[buf].bufhidden = "wipe"
  vim.bo[buf].swapfile = false
  vim.bo[buf].modeline = false
  vim.bo[buf].filetype = "json"
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, vim.split(manifest, "\n", { plain = true }))
  vim.bo[buf].modifiable = false
  local proceeding = false
  vim.api.nvim_create_autocmd("BufWipeout", {
    buffer = buf,
    once = true,
    callback = function()
      if not proceeding then
        vim.schedule(cancel)
      end
    end,
  })
  local function close_then(callback)
    return function()
      proceeding = true
      vim.api.nvim_buf_delete(buf, { force = true })
      vim.schedule(callback)
    end
  end
  vim.keymap.set("n", "<CR>", close_then(proceed), { buffer = buf, desc = "Enter the Slack Client ID" })
  vim.keymap.set("n", "q", close_then(cancel), { buffer = buf, desc = "Cancel Slack setup" })
  vim.cmd("botright split")
  vim.api.nvim_win_set_buf(0, buf)
end

function M.prompt(manifest, active, done, tell)
  local function ask()
    if not active() then
      return
    end
    vim.ui.input({ prompt = "SlackBuf · Basic Information → Client ID (not a token): " }, function(value)
      if not active() then
        return
      end
      if value == nil then
        done()
        return
      end
      local id = client_id(value)
      if not id then
        tell(
          "Enter the Client ID from Slack App Credentials (for example 123.456), not an App ID or token.",
          vim.log.levels.WARN
        )
        vim.schedule(ask)
        return
      end
      done(id)
    end)
  end
  vim.ui.select({ "Create a Slack app from a manifest", "Use an existing Slack app" }, {
    prompt = "SlackBuf · Set up browser login",
  }, function(_, choice)
    if not active() then
      return
    end
    if not choice then
      done()
      return
    end
    if choice == 1 then
      local copied = false
      if vim.fn.has("clipboard") == 1 then
        local ok, result = pcall(vim.fn.setreg, "+", manifest, "v")
        copied = ok and result == 0
      end
      local proc, err = vim.ui.open(apps_url)
      if not proc or err then
        tell("Open " .. apps_url .. " in your browser.", vim.log.levels.WARN)
      end
      tell(
        (copied and "Manifest copied. " or "Manifest shown in a buffer. ")
          .. "In Slack: Create New App → From a manifest → choose workspace → paste JSON. "
          .. "Then copy Basic Information → Client ID."
          .. (copied and "" or " Return here and press Enter.")
      )
      if not copied then
        show_manifest(manifest, ask, function()
          if active() then
            done()
          end
        end)
        return
      end
    end
    ask()
  end)
end

return M
