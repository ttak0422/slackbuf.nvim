local M = {}
local catalog = require("slackbuf.catalog")
local workspace_state = require("slackbuf.workspace_state")
local thread_read = require("slackbuf.thread_read_state")
local spinner = require("slackbuf.spinner")
local seq, login_id, picker_id = 0, nil, nil
local picker_origin, picker_pane, login_origin
local desktop_login
local waiting_picker
local picker_data, picker_cache, people_cache, dm_open
local panes, homes = {}, {}
local picker_keys = vim.api.nvim_create_namespace("slackbuf-picker-wait")
local workspace, logout_id, read_account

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
local View = require("slackbuf.view")
local api = vim.api
local function pane_for(origin)
  local win = origin and origin.win or api.nvim_get_current_win()
  if not api.nvim_win_is_valid(win) or api.nvim_win_get_config(win).relative ~= "" then
    return
  end
  local pane = panes[win]
  if pane then
    return pane
  end

  -- A dirty hidden buffer can be reattached explicitly after closing its
  -- window. A split copied from a still-open SlackBuf gets its own view.
  local buf = api.nvim_win_get_buf(win)
  for old_win, other in pairs(panes) do
    if other.view.buf == buf and not api.nvim_win_is_valid(old_win) then
      panes[old_win], panes[win] = nil, other
      other.win = win
      return other
    end
  end

  pane = { win = win }
  pane.view = View.new({
    send = send,
    tell = tell,
    next = next_id,
    read_account = function()
      return read_account
    end,
    home = function()
      M.home(nil, pane)
    end,
    leave_home = function()
      M.cancel_home(pane)
    end,
    new_dm = function()
      M.new_dm(nil, pane)
    end,
    change_workspace = function()
      M.workspace()
    end,
    open_conversation = function(item)
      M.open_conversation(item, nil, nil, pane)
    end,
  })
  panes[win] = pane
  return pane
end

local function pane_origin(pane, preferred)
  if preferred then
    return preferred
  end
  local origin = pane.view:capture_origin(pane.win)
  if not origin then
    return
  end
  for _, other in pairs(panes) do
    if other ~= pane and other.view.buf == origin.buf then
      local source = other.view.origin
      return { win = pane.win, buf = source and source.buf, position = source and source.position }
    end
  end
  return origin
end

api.nvim_create_autocmd("WinClosed", {
  callback = function(ev)
    local win = tonumber(ev.match)
    local pane = panes[win]
    if not pane then
      return
    end
    M.cancel_home(pane)
    M.cancel_dm(pane)
    vim.schedule(function()
      if panes[win] == pane and not pane.view:busy() then
        panes[win] = nil
        pane.view:reset()
      end
    end)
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
  picker_id, picker_origin, picker_pane, picker_data = nil, nil, nil, nil
  if data and data.fetching then
    pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { id })
  end
  if data and data.ui then
    data.ui.close()
  end
end

local function wait_for_picker(id, people)
  local what = people and "people" or "conversations"
  local command = people and ":SlackBufNewDM" or ":SlackBufSelect"
  local request = {}
  waiting_picker = request
  local function cancel()
    if waiting_picker ~= request or picker_id ~= id then
      return
    end
    picker_id, picker_origin, picker_pane, picker_data = nil, nil, nil, nil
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
    vim.api.nvim_echo({ { frame .. " SlackBuf: loading " .. what .. "… (any key cancels)", "ModeMsg" } }, false, {})
  end)
  vim.defer_fn(function()
    if picker_id ~= id or waiting_picker ~= request then
      return
    end
    clear_picker()
    tell("Slack did not respond. Retry with " .. command .. ".", vim.log.levels.WARN)
  end, people and 182000 or 22000)
end

local function clear_view()
  clear_picker()
  M.cancel_dm()
  workspace, picker_cache, people_cache, read_account = nil, nil, nil, nil
  for win, pane in pairs(panes) do
    M.cancel_home(pane)
    pane.view:reset()
    panes[win] = nil
  end
end

local function browsing_only(pane)
  if pane and pane.view:busy() then
    tell("Finish or discard the current Slack draft first", vim.log.levels.WARN)
    return false
  end
  return true
end

local function session_can_change()
  for _, pane in pairs(panes) do
    if pane.view:has_pending_drafts() then
      tell("Finish or discard Slack drafts in all windows first", vim.log.levels.WARN)
      return false
    end
  end
  return true
end

local function auth_mode()
  local env = vim.env.SLACKBUF_AUTH_MODE
  if env ~= nil and env ~= "" then
    return env
  end
  return vim.g.slackbuf_auth_mode or "both"
end

local function oauth_client_id()
  return vim.g.slackbuf_oauth_client_id or vim.env.SLACKBUF_OAUTH_CLIENT_ID
end

local function login_oauth(origin)
  local mode = auth_mode()
  if mode ~= "oauth" and mode ~= "both" then
    tell("OAuth is disabled for this SlackBuf profile", vim.log.levels.WARN)
    return
  end
  if not session_can_change() or logout_id or login_id then
    return
  end
  local client = oauth_client_id()
  if type(client) ~= "string" or #client > 80 or not client:match("^%d+%.%d+$") then
    tell("Set vim.g.slackbuf_oauth_client_id to the public Slack app Client ID", vim.log.levels.ERROR)
    return
  end
  local pane = pane_for(origin)
  if not pane then
    return
  end
  origin = pane_origin(pane, origin)
  clear_view()
  login_id, login_origin = next_id(), origin
  if not send("login_oauth", { login_id, client }) then
    login_id, login_origin = nil, nil
  end
end

function M.workspace(origin, restore)
  local mode = auth_mode()
  if mode == "oauth" then
    login_oauth(origin)
    return
  end
  if mode ~= "both" and mode ~= "session" then
    tell("SlackBuf auth mode must be both, oauth or session", vim.log.levels.ERROR)
    return
  end
  if not session_can_change() or logout_id or login_id then
    return
  end
  local pane = pane_for(origin)
  if not pane then
    return
  end
  login_id = next_id()
  login_origin = pane_origin(pane, origin)
  local last = restore and vim.fn.has("mac") == 1 and workspace_state.load()
  if last then
    desktop_login = { team = last.team, profile = last.profile, user = last.user, restoring = true }
    if send("login_desktop", { login_id, last.team, last.profile }) then
      return
    end
    desktop_login = nil
  end
  if not send("browser_workspaces", { login_id }) then
    login_id, login_origin = nil, nil
  end
end

local function choose_browser_workspace(id, rows, desktop)
  local choices = {}
  for _, team in ipairs(rows) do
    if type(team) == "table" and type(team.id) == "string" and team.id:match("^T[A-Z0-9]+$") then
      local name = plain(team.name)
      local workspace_label = name ~= "" and name or team.id
      choices[#choices + 1] = {
        team = team.id,
        profile = team.profile,
        label = desktop and (workspace_label .. " · " .. plain(team.profile)) or workspace_label,
      }
    end
  end
  if not desktop then
    if auth_mode() == "both" and oauth_client_id() then
      choices[#choices + 1] = { label = "Authorize with official Slack OAuth", oauth = true }
    end
    if vim.fn.has("mac") == 1 then
      choices[#choices + 1] = { label = "Discover signed-in Slack desktop workspaces", discover = true }
    end
  end
  if #choices == 0 then
    login_id, login_origin = nil, nil
    local message = desktop and "No signed-in Slack desktop workspaces found"
      or "No saved Slack workspaces. Desktop session discovery requires macOS"
    if not desktop and auth_mode() == "both" then
      message = message .. "; configure Slack OAuth to connect"
    end
    tell(message, vim.log.levels.WARN)
    return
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
    elseif choice.oauth then
      login_oauth(origin)
    elseif choice.team then
      if not session_can_change() then
        return
      end
      clear_view()
      login_id, login_origin = next_id(), origin
      local method = desktop and "login_desktop" or "login_profile"
      if desktop then
        desktop_login = { team = choice.team, profile = choice.profile }
      end
      if not send(method, { login_id, choice.team, choice.profile }) then
        login_id, login_origin, desktop_login = nil, nil, nil
      end
    end
  end)
end

function M.start(toggle)
  local pane = pane_for()
  if not pane then
    return
  end
  if toggle and pane.view:visible() then
    M.cancel_dm(pane)
    pane.view:close()
    return
  end
  if workspace then
    if toggle or not pane.selected then
      M.home(nil, pane)
    else
      M.open(nil, pane)
    end
    return
  end
  if not logout_id and not login_id then
    M.workspace(nil, true)
  end
end

function M.cancel_home(pane)
  local id = pane.home_id
  pane.home_id, pane.home_data = nil, nil
  if id then
    homes[id] = nil
    pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { id })
  end
end

function M.home(preferred, pane)
  pane = pane or pane_for(preferred)
  if not workspace or not pane or not browsing_only(pane) or not api.nvim_win_is_valid(pane.win) then
    return
  end
  M.cancel_dm(pane)
  if picker_pane == pane then
    clear_picker()
  end
  local view = pane.view
  if pane.home_id then
    return
  end
  local id, data = next_id(), catalog.new()
  pane.home_id, pane.home_data, homes[id] = id, data, pane
  if picker_cache then
    catalog.merge(data, picker_cache, false)
  end
  view:show_home(
    catalog.rows(data),
    next(data.items) == nil and "Loading conversations…" or nil,
    workspace,
    pane_origin(pane, preferred),
    pane.selected and pane.selected.id
  )
  if not send("conversations", { id }) then
    view:paint_home(catalog.rows(data), "Could not load conversations · R to retry")
    M.cancel_home(pane)
    return
  end
  vim.defer_fn(function()
    if pane.home_id ~= id then
      return
    end
    view:paint_home(catalog.rows(data), "Slack did not respond · R to retry")
    M.cancel_home(pane)
  end, 22000)
end

function M.open_conversation(item, preferred, directory, pane)
  pane = pane or pane_for(preferred)
  if not pane or not browsing_only(pane) or not api.nvim_win_is_valid(pane.win) then
    return
  end
  M.cancel_dm(pane)
  pane.names = directory
    or (pane.home_data and pane.home_data.names)
    or (picker_cache and picker_cache.names)
    or pane.names
  M.cancel_home(pane)
  pane.selected = item
  M.open(preferred, pane)
end

function M.cancel_dm(pane)
  if dm_open and (not pane or pane == dm_open.pane) then
    pcall(vim.fn["slackbuf#notify"], "cancel_conversations", { dm_open.id })
    dm_open = nil
  end
end

local function open_dm(pane, preferred, person)
  M.cancel_dm()
  local id = next_id()
  local pending = {
    id = id,
    pane = pane,
    preferred = preferred,
    person = person,
    buf = api.nvim_win_get_buf(pane.win),
  }
  dm_open = pending
  tell("Opening DM with " .. label(person) .. "…")
  if not send("open_dm", { id, person.id }) then
    M.cancel_dm()
    return
  end
  vim.defer_fn(function()
    if dm_open == pending then
      M.cancel_dm()
      tell("Slack did not respond. Retry with :SlackBufNewDM.", vim.log.levels.WARN)
    end
  end, 17000)
end

local function select_done(id, item)
  if id ~= picker_id then
    return
  end
  local preferred, directory, pane, people = picker_origin, picker_data.names, picker_pane, picker_data.people
  clear_picker()
  if not item then
    return
  end
  vim.schedule(function()
    if
      picker_id
      or login_id
      or logout_id
      or not workspace
      or panes[pane.win] ~= pane
      or not api.nvim_win_is_valid(pane.win)
      or not browsing_only(pane)
    then
      return
    end
    if people then
      open_dm(pane, preferred, item)
    else
      M.open_conversation(item, preferred, directory, pane)
    end
  end)
end

local function pick(origin, pane, people, all)
  pane = pane or pane_for(origin)
  if not pane or not browsing_only(pane) then
    return
  end
  if login_id or logout_id then
    tell("Finish Slack login or logout first")
    return
  end
  if picker_id then
    return
  end
  if people and not workspace then
    tell("Connect a workspace with :SlackBuf first")
    return
  end
  M.cancel_dm()
  if pane.home_id then
    pane.view:paint_home(catalog.rows(pane.home_data), nil)
    M.cancel_home(pane)
  end
  if waiting_picker then
    stop_waiting(waiting_picker)
  end
  local id = next_id()
  picker_id, picker_origin, picker_pane = id, pane_origin(pane, origin), pane
  local data = catalog.new()
  data.people, data.all = people, all
  local cache = people and people_cache or not people and not all and picker_cache
  local fresh = people and cache and vim.uv.now() - cache.at < 300000
  data.fetching = not fresh
  picker_data = data
  if fresh or (cache and not people) then
    catalog.merge(data, people and cache.payload or cache, false)
  end
  local title = (workspace or "Slack")
    .. (people and " · New DM" or all and " · All conversations" or " · Choose a conversation")
  local loading = people and "Loading people…" or "Loading conversations…"
  data.ui = require("slackbuf.picker").open(title, catalog.rows(data), label, function(item)
    select_done(id, item)
  end, loading, render.catalog_label)
  if fresh then
    return M.event(id, "conversations", { items = {} }, true)
  end
  if not data.ui then
    wait_for_picker(id, people)
  end
  if not send(people and "dm_people" or all and "conversations_all" or "conversations", { id }) then
    data.fetching = false
    if data.ui then
      data.ui.update(catalog.rows(data), people and "Could not load people" or "Could not load conversations")
    else
      clear_picker()
    end
  end
end

function M.select(origin, all)
  pick(origin, nil, false, all)
end

function M.new_dm(origin, pane)
  pick(origin, pane, true)
end

function M.open(preferred, pane)
  pane = pane or pane_for(preferred)
  if not pane or not api.nvim_win_is_valid(pane.win) then
    return
  end
  if login_id then
    tell("Finish Slack login first")
    return
  end
  if not pane.selected then
    M.home(preferred, pane)
    return
  end
  M.cancel_home(pane)
  pane.view:open(pane.selected, workspace, pane_origin(pane, preferred), pane.names)
end

function M.submit()
  local pane = pane_for()
  if pane then
    pane.view:submit()
  end
end

function M.more()
  local pane = pane_for()
  if pane then
    pane.view:more()
  end
end

function M.logout()
  if not session_can_change() then
    return
  end
  if logout_id then
    return
  end
  login_id, login_origin, desktop_login = nil, nil, nil
  if auth_mode() ~= "oauth" and vim.fn.has("mac") == 1 then
    workspace_state.clear()
  end
  clear_view()
  logout_id = next_id()
  if not send("logout", { logout_id }) then
    logout_id = nil
  end
end

function M.event(id, kind, payload, cached)
  if id == logout_id then
    logout_id = nil
    if kind == "logout_error" then
      tell(plain(payload), vim.log.levels.ERROR)
    elseif kind == "logged_out" then
      tell("Local Slack session cleared")
    end
  elseif id == login_id then
    if kind == "oauth_url" then
      vim.schedule(function()
        if id ~= login_id then
          return
        end
        local valid = type(payload) == "string" and vim.startswith(payload, "https://slack.com/oauth/v2/authorize?")
        local ok, proc = false, nil
        if valid then
          ok, proc = pcall(vim.ui.open, payload)
        end
        if not ok or not proc then
          M.logout()
          tell("Could not open Slack authorization in the browser", vim.log.levels.ERROR)
        end
      end)
      return
    end
    if (kind == "browser_workspaces" or kind == "desktop_workspaces") and type(payload) == "table" then
      vim.schedule(function()
        if login_id == id then
          choose_browser_workspace(id, payload, kind == "desktop_workspaces")
        end
      end)
      return
    end
    if kind == "login_warning" then
      tell(plain(payload), vim.log.levels.WARN)
      return
    end
    local origin, desktop = login_origin, desktop_login
    login_id, login_origin, desktop_login = nil, nil, nil
    if desktop and desktop.restoring then
      local matches = kind == "logged_in"
        and type(payload) == "table"
        and payload.id == desktop.team
        and payload.user_id == desktop.user
      if not matches then
        vim.schedule(function()
          if not workspace and not login_id and not logout_id and origin and api.nvim_win_is_valid(origin.win) then
            M.workspace(origin)
          end
        end)
        return
      end
    end
    if kind == "logged_in" and type(payload) == "table" then
      if desktop and not desktop.restoring and payload.id == desktop.team then
        workspace_state.save(desktop.team, desktop.profile, payload.user_id)
      end
      read_account = thread_read.account(payload.id, payload.user_id)
      workspace = plain(payload.name)
      if workspace == "" then
        workspace = "Slack"
      end
      if origin and api.nvim_win_is_valid(origin.win) then
        M.home(origin)
      end
    elseif kind == "login_error" then
      tell(plain(payload), vim.log.levels.ERROR)
    end
  elseif dm_open and id == dm_open.id then
    local pending = dm_open
    dm_open = nil
    local pane = pending.pane
    if
      not workspace
      or panes[pane.win] ~= pane
      or not api.nvim_win_is_valid(pane.win)
      or api.nvim_get_current_win() ~= pane.win
      or api.nvim_win_get_buf(pane.win) ~= pending.buf
      or not browsing_only(pane)
    then
      return
    end
    if
      kind == "dm_opened"
      and type(payload) == "table"
      and payload.user == pending.person.id
      and payload.kind == "im"
      and type(payload.id) == "string"
      and payload.id:match("^D[A-Z0-9]+$")
    then
      payload.name = pending.person.name
      local directory = vim.tbl_extend("force", pane.names or {}, { [payload.user] = payload.name })
      M.open_conversation(payload, pending.preferred, directory, pane)
    elseif kind == "dm_open_error" then
      tell(plain(payload), vim.log.levels.ERROR)
    end
  elseif homes[id] then
    local pane = homes[id]
    local view, data = pane.view, pane.home_data
    if kind == "conversations_error" then
      homes[id], pane.home_id, pane.home_data = nil, nil, nil
      view:paint_home(catalog.rows(data), plain(payload) .. " · R to retry")
      return
    end
    if type(payload) ~= "table" then
      return
    end
    if kind == "conversations_page" then
      catalog.merge(data, payload, false)
      view:paint_home(catalog.rows(data), next(data.items) == nil and "Loading conversations…" or nil, true)
    elseif kind == "conversations" and type(payload.items) == "table" then
      catalog.merge(data, payload, true)
      picker_cache = payload
      homes[id], pane.home_id, pane.home_data = nil, nil, nil
      view:paint_home(catalog.rows(data))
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
      if data.ui and data.people then
        if not data.refresh_pending then
          data.refresh_pending = true
          vim.defer_fn(function()
            data.refresh_pending = false
            if picker_id == id and data.fetching then
              data.ui.update(catalog.rows(data), "Loading people…")
            end
          end, 80)
        end
      elseif data.ui then
        data.ui.update(catalog.rows(data), "Loading conversations…")
      end
      return
    end
    if kind ~= "conversations" or type(payload.items) ~= "table" then
      return
    end
    data.fetching = false
    if not data.people then
      catalog.merge(data, payload, true)
      if not data.all then
        picker_cache = payload
      end
    end
    local rows = catalog.rows(data)
    if data.people and not cached then
      people_cache = { payload = { items = rows }, at = vim.uv.now() }
    end
    local empty = data.people and "No Slack people found" or "No Slack conversations found"
    if data.ui then
      data.ui.update(rows, #rows == 0 and empty or (data.people and "People" or "Conversations"))
      return
    end
    if #rows == 0 then
      clear_picker()
      tell(empty)
      return
    end
    vim.schedule(function()
      if id ~= picker_id then
        return
      end
      if vim.api.nvim_get_mode().mode ~= "n" or not browsing_only(picker_pane) then
        clear_picker()
        return
      end
      stop_waiting(waiting_picker)
      vim.api.nvim_echo({ { "" } }, false, {})
      vim.ui.select(rows, {
        prompt = (workspace or "Slack")
          .. (data.people and " · New DM" or data.all and " · All conversations" or " · Choose a conversation"),
        format_item = render.catalog_label,
      }, function(item)
        select_done(id, item)
      end)
    end)
  else
    for _, pane in pairs(panes) do
      pane.view:event(id, kind, payload)
    end
  end
end

function M.setup(opts)
  vim.validate("opts", opts, "table", true)
  local reactions = opts and opts.reactions
  vim.validate("reactions", reactions, "table", true)
  render.set_reaction_overrides(reactions)
end

return M
