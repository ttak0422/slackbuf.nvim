local M = {}
local catalog = require("slackbuf.catalog")
local setup = require("slackbuf.setup")
local spinner = require("slackbuf.spinner")
local seq, login_id, picker_id = 0, nil, nil
local picker_origin, login_origin
local waiting_picker
local picker_data, picker_cache
local home_id, home_data
local picker_keys = vim.api.nvim_create_namespace("slackbuf-picker-wait")
local selected, workspace, candidate_id, logout_id
local names

local function next_id()
  seq = seq + 1
  return seq
end

local function tell(msg, level)
  vim.notify(msg, level or vim.log.levels.INFO, { title = "SlackBuf" })
end

local function send(method, args)
  local ok, result = pcall(vim.fn["slackbuf#notify"], method, args)
  ok = ok and result ~= 0 and result ~= false
  if not ok then
    tell("Cannot start slackbuf; check the binary and goda.vim runtime path", vim.log.levels.ERROR)
  end
  return ok
end

local render = require("slackbuf.render")
local plain, label = render.plain, render.label
local view = require("slackbuf.view").new({
  send = send,
  tell = tell,
  next = next_id,
  home = function()
    M.home()
  end,
  leave_home = function()
    M.cancel_home()
  end,
  open_conversation = function(item)
    M.open_conversation(item)
  end,
})

local function stop_waiting(request)
  if not request or waiting_picker ~= request then
    return
  end
  waiting_picker = nil
  if request.stop_spinner then
    request.stop_spinner()
  end
  vim.on_key(nil, picker_keys)
  if request.autocmd then
    pcall(vim.api.nvim_del_autocmd, request.autocmd)
  end
end

local function clear_picker()
  if waiting_picker then
    stop_waiting(waiting_picker)
  end
  local id, data = picker_id, picker_data
  picker_id, picker_origin, picker_data = nil, nil, nil
  if data and data.fetching then
    pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { id })
  end
  if data and data.ui then
    data.ui.close()
  end
end

local function wait_for_picker(id)
  local request = {}
  waiting_picker = request
  local function cancel()
    if waiting_picker ~= request or picker_id ~= id then
      return
    end
    picker_id, picker_origin, picker_data = nil, nil, nil
    -- Don't mutate vim.on_key's callbacks while it is dispatching a key.
    vim.schedule(function()
      stop_waiting(request)
      pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { id })
    end)
  end
  vim.on_key(function(_, typed)
    if typed and typed ~= "" then
      cancel()
    end
  end, picker_keys)
  request.autocmd = vim.api.nvim_create_autocmd({ "BufLeave", "WinLeave", "InsertEnter" }, { callback = cancel })
  request.stop_spinner = spinner.start(function()
    return waiting_picker == request and picker_id == id
  end, function(frame)
    vim.api.nvim_echo({ { frame .. " SlackBuf: loading conversations… (any key cancels)", "ModeMsg" } }, false, {})
  end)
  vim.defer_fn(function()
    if picker_id ~= id or waiting_picker ~= request then
      return
    end
    clear_picker()
    tell("Slack did not respond. Retry with :SlackBufSelect.", vim.log.levels.WARN)
  end, 22000)
end

local function clear_view()
  clear_picker()
  M.cancel_home()
  selected, workspace = nil, nil
  names, picker_cache = nil, nil
  view:reset()
end

local function browsing_only()
  if not view:busy() then
    return true
  end
  tell("Finish or discard the current Slack draft first", vim.log.levels.WARN)
  return false
end

local function begin_login(client, save, origin)
  login_id = next_id()
  login_origin = origin or view:capture_origin()
  candidate_id = save and client or nil
  if not send("login", { login_id, client or "" }) then
    login_id, candidate_id, login_origin = nil, nil, nil
  end
end

function M.login(origin)
  if not browsing_only() then
    return
  end
  if logout_id then
    tell("Wait for SlackBuf logout to finish")
    return
  end
  if login_id then
    tell("Login is already in progress")
    return
  end
  origin = origin or view:capture_origin()
  clear_view()
  local client, legacy = setup.load()
  begin_login(client, legacy, origin)
end

local function login_manual(origin, save)
  if not browsing_only() or logout_id or login_id then
    return
  end
  -- Do not accept secrets as Ex command arguments.
  local ok, token = pcall(vim.fn.inputsecret, "Slack browser token: ")
  if not ok or token == "" then
    return
  end
  local cookie_ok, cookie = pcall(vim.fn.inputsecret, "Slack browser session cookie: ")
  if not cookie_ok or cookie == "" then
    return
  end
  origin = origin or view:capture_origin()
  clear_view()
  login_id = next_id()
  login_origin = origin
  if not send("login_browser", { login_id, token, cookie, save == true }) then
    login_id, login_origin = nil, nil
  end
end

function M.login_browser(manual, origin)
  if manual then
    login_manual(origin)
    return
  end
  if not browsing_only() or logout_id or login_id then
    return
  end
  login_id = next_id()
  login_origin = origin or view:capture_origin()
  if not send("browser_workspaces", { login_id }) then
    login_id, login_origin = nil, nil
  end
end

function M.workspace(manual)
  if not manual and vim.g.slackbuf_auth == "oauth" then
    M.login()
  else
    M.login_browser(manual)
  end
end

local function choose_browser_workspace(id, rows, desktop)
  local choices = {}
  for _, team in ipairs(rows) do
    if type(team) == "table" and type(team.id) == "string" and team.id:match("^T[A-Z0-9]+$") then
      local name = plain(team.name)
      choices[#choices + 1] = { team = team.id, label = name ~= "" and name or team.id }
    end
  end
  if not desktop then
    if vim.fn.has("mac") == 1 then
      choices[#choices + 1] = { label = "Discover signed-in Slack desktop workspaces", discover = true }
    else
      choices[#choices + 1] = { label = "Sign in for this session only", manual = true }
    end
  end
  vim.ui.select(choices, {
    prompt = "SlackBuf · Choose a workspace",
    format_item = function(item)
      return item.label
    end,
  }, function(choice)
    if login_id ~= id then
      return
    end
    local origin = login_origin
    login_id, login_origin = nil, nil
    if not choice then
      return
    end
    if choice.discover then
      login_id, login_origin = next_id(), origin
      if not send("desktop_workspaces", { login_id }) then
        login_id, login_origin = nil, nil
      end
    elseif choice.manual then
      login_manual(origin)
    elseif choice.team then
      if not browsing_only() then
        return
      end
      clear_view()
      login_id, login_origin = next_id(), origin
      local method = desktop and "login_desktop" or "login_profile"
      if not send(method, { login_id, choice.team }) then
        login_id, login_origin = nil, nil
      end
    end
  end)
end

function M.setup()
  if not browsing_only() then
    return
  end
  if logout_id then
    tell("Wait for SlackBuf logout to finish")
    return
  end
  if login_id then
    tell("Login or setup is already in progress")
    return
  end
  login_id = next_id()
  login_origin = view:capture_origin()
  if not send("setup", { login_id }) then
    login_id, login_origin = nil, nil
  end
end

function M.start(toggle)
  if toggle and view:close_if_shown() then
    return
  end
  if workspace then
    if toggle or not selected then
      M.home()
    else
      M.open()
    end
    return
  end
  if logout_id or login_id then
    return
  end
  if vim.g.slackbuf_auth ~= "oauth" then
    M.login_browser()
    return
  end
  local client = setup.load()
  login_id = next_id()
  login_origin = view:capture_origin()
  if not send("resume", { login_id, client or "" }) then
    login_id, login_origin = nil, nil
  end
end

function M.cancel_home()
  local id = home_id
  home_id, home_data = nil, nil
  if id then
    pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { id })
  end
end

function M.home(preferred)
  if not workspace or not browsing_only() then
    return
  end
  clear_picker()
  if home_id then
    return
  end
  local id = next_id()
  home_id = id
  home_data = catalog.new()
  if picker_cache then
    catalog.merge(home_data, picker_cache, false)
  end
  view:show_home(catalog.rows(home_data), "Loading conversations…", workspace, preferred, selected and selected.id)
  if not send("conversations", { id }) then
    view:paint_home(catalog.rows(home_data), "Could not load conversations · R to retry")
    home_id, home_data = nil, nil
    return
  end
  vim.defer_fn(function()
    if home_id ~= id then
      return
    end
    view:paint_home(catalog.rows(home_data), "Slack did not respond · R to retry")
    M.cancel_home()
  end, 22000)
end

function M.open_conversation(item, preferred, directory)
  names = directory or (home_data and home_data.names) or (picker_cache and picker_cache.names) or names
  M.cancel_home()
  selected = item
  M.open(preferred)
end

local function select_done(id, item)
  if id ~= picker_id then
    return
  end
  local preferred, directory = picker_origin, picker_data.names
  clear_picker()
  if not item then
    return
  end
  vim.schedule(function()
    if picker_id or login_id or logout_id or not workspace or not browsing_only() then
      return
    end
    M.open_conversation(item, preferred, directory)
  end)
end

function M.select(origin)
  if not browsing_only() then
    return
  end
  if login_id or logout_id then
    tell("Finish Slack login or logout first")
    return
  end
  if picker_id then
    return
  end
  if home_id then
    view:paint_home(catalog.rows(home_data), nil)
    M.cancel_home()
  end
  if waiting_picker then
    stop_waiting(waiting_picker)
  end
  local id = next_id()
  picker_id, picker_origin = id, origin or view:capture_origin()
  local data = catalog.new()
  data.fetching = true
  picker_data = data
  if picker_cache then
    catalog.merge(data, picker_cache, false)
  end
  local title = (workspace or "Slack") .. " · Choose a conversation"
  data.ui = require("slackbuf.picker").open(title, catalog.rows(data), label, function(item)
    select_done(id, item)
  end)
  if not data.ui then
    wait_for_picker(id)
  end
  if not send("conversations", { id }) then
    data.fetching = false
    if data.ui then
      data.ui.update(catalog.rows(data), "Could not load conversations")
    else
      clear_picker()
    end
  end
end

function M.open(preferred)
  if login_id then
    tell("Finish Slack login first")
    return
  end
  if not selected then
    M.home(preferred)
    return
  end
  M.cancel_home()
  view:open(selected, workspace, preferred, names)
end

function M.submit()
  view:submit()
end

function M.more()
  view:more()
end

function M.logout()
  if not browsing_only() then
    return
  end
  if logout_id then
    return
  end
  login_id, candidate_id, login_origin = nil, nil, nil
  clear_view()
  logout_id = next_id()
  if not send("logout", { logout_id, setup.load() or "" }) then
    logout_id = nil
  end
end

function M.event(id, kind, payload)
  if id == logout_id then
    logout_id = nil
    if kind == "logout_error" then
      tell(plain(payload), vim.log.levels.ERROR)
    elseif kind == "logged_out" then
      tell("Local Slack session cleared")
    end
  elseif id == login_id then
    if (kind == "browser_workspaces" or kind == "desktop_workspaces") and type(payload) == "table" then
      vim.schedule(function()
        if login_id == id then
          choose_browser_workspace(id, payload, kind == "desktop_workspaces")
        end
      end)
      return
    end
    if kind == "login_needed" then
      local origin = login_origin
      login_id, login_origin = nil, nil
      M.login(origin)
      return
    elseif kind == "login_warning" then
      tell(plain(payload), vim.log.levels.WARN)
      return
    end
    if kind == "authorize" then
      if type(payload) ~= "string" or not payload:match("^https://slack%.com/oauth/v2/authorize%?") then
        tell("Rejected unexpected authorization URL", vim.log.levels.ERROR)
        return
      end
      local proc, err = vim.ui.open(payload)
      if not proc or err then
        tell("Unable to open the Slack authorization page", vim.log.levels.ERROR)
      end
      return
    end
    if kind == "setup_required" and type(payload) == "string" then
      vim.schedule(function()
        local function active()
          return login_id == id
        end
        if not active() then
          return
        end
        setup.prompt(payload, active, function(client)
          local origin = login_origin
          login_id, login_origin = nil, nil
          if not client then
            return
          end
          clear_view()
          begin_login(client, true, origin)
        end, tell)
      end)
      return
    end
    local approved_id, origin = candidate_id, login_origin
    login_id, candidate_id, login_origin = nil, nil, nil
    if kind == "logged_in" and type(payload) == "table" then
      if approved_id and not setup.save(approved_id) then
        tell("Signed in, but could not save the Slack app Client ID locally.", vim.log.levels.WARN)
      end
      workspace = plain(payload.name)
      if workspace == "" then
        workspace = plain(payload.id)
      end
      M.home(origin)
    elseif kind == "login_error" then
      tell(plain(payload), vim.log.levels.ERROR)
    end
  elseif id == home_id then
    local data = home_data
    if kind == "conversations_error" then
      home_id, home_data = nil, nil
      view:paint_home(catalog.rows(data), plain(payload) .. " · R to retry")
      return
    end
    if type(payload) ~= "table" then
      return
    end
    if kind == "conversations_page" then
      catalog.merge(data, payload, false)
      view:paint_home(catalog.rows(data), "Loading conversations…", true)
    elseif kind == "conversations" and type(payload.items) == "table" then
      catalog.merge(data, payload, true)
      picker_cache = payload
      home_id, home_data = nil, nil
      local missing = type(payload.missing_scopes) == "table" and #payload.missing_scopes > 0
      view:paint_home(
        catalog.rows(data),
        missing and "Channel scopes missing · :SlackBufWorkspace after adding them" or nil
      )
    end
  elseif id == picker_id then
    local data = picker_data
    if kind == "conversations_error" then
      data.fetching = false
      if data.ui then
        data.ui.update(catalog.rows(data), "Load failed · " .. plain(payload))
      else
        clear_picker()
        tell(plain(payload), vim.log.levels.ERROR)
      end
      return
    end
    if type(payload) ~= "table" then
      return
    end
    if kind == "conversations_page" then
      catalog.merge(data, payload, false)
      if data.ui then
        data.ui.update(catalog.rows(data), "Loading conversations…")
      end
      return
    end
    if kind ~= "conversations" or type(payload.items) ~= "table" then
      return
    end
    data.fetching = false
    catalog.merge(data, payload, true)
    picker_cache = payload
    local rows = catalog.rows(data)
    local missing = type(payload.missing_scopes) == "table" and #payload.missing_scopes > 0
    if data.ui then
      local title = #rows == 0 and "No Slack conversations found" or "Conversations"
      if missing then
        title = title .. " · channel scopes missing"
      end
      data.ui.update(rows, title)
      return
    end
    if missing then
      tell(
        "To see channels, add the channel User Token Scopes in Slack app settings and run :SlackBufWorkspace",
        vim.log.levels.WARN
      )
    end
    if #rows == 0 then
      clear_picker()
      tell("No Slack conversations found")
      return
    end
    vim.schedule(function()
      if id ~= picker_id then
        return
      end
      if vim.api.nvim_get_mode().mode ~= "n" or not browsing_only() then
        clear_picker()
        return
      end
      stop_waiting(waiting_picker)
      vim.api.nvim_echo({ { "" } }, false, {})
      vim.ui.select(
        rows,
        { prompt = (workspace or "Slack") .. " · Choose a conversation", format_item = label },
        function(item)
          select_done(id, item)
        end
      )
    end)
  else
    view:event(id, kind, payload)
  end
end

return M
