local attachments = require("slackbuf.attachments")
local render = require("slackbuf.render")
local avatar = require("slackbuf.avatar")
local poll = require("slackbuf.poll")
local spinner = require("slackbuf.spinner")
local sticky = require("slackbuf.sticky")
local pages = require("slackbuf.message_pages")
local thread_read = require("slackbuf.thread_read_state")
local api = vim.api
local M = {}
local View = {}
View.__index = View
local ns = api.nvim_create_namespace("slackbuf-render")
local spinner_ns = api.nvim_create_namespace("slackbuf-spinner")
local avatar_ns = api.nvim_create_namespace("slackbuf-avatars")

function M.new(io)
  return setmetatable({ io = io, faces = {} }, View)
end

function View:valid()
  return self.buf and api.nvim_buf_is_loaded(self.buf)
end

function View:visible()
  return self:valid() and api.nvim_get_current_buf() == self.buf
end

local function normal(win)
  return win and api.nvim_win_is_valid(win) and api.nvim_win_get_config(win).relative == ""
end

function View:capture_origin(win)
  win = win or api.nvim_get_current_win()
  if not normal(win) then
    for _, candidate in ipairs(api.nvim_tabpage_list_wins(0)) do
      if normal(candidate) then
        win = candidate
        break
      end
    end
  end
  if not normal(win) then
    return
  end
  local buf = api.nvim_win_get_buf(win)
  if buf == self.buf and self.origin and self.origin.win == win then
    return self.origin
  end
  return { win = win, buf = buf, position = api.nvim_win_call(win, vim.fn.winsaveview) }
end

function View:restore_origin(origin)
  if not origin or not normal(origin.win) then
    return
  end
  local buf = origin.buf
  if not buf or not api.nvim_buf_is_valid(buf) or buf == self.buf then
    buf = api.nvim_create_buf(true, false)
  end
  api.nvim_win_set_buf(origin.win, buf)
  if buf == origin.buf and origin.position then
    api.nvim_win_call(origin.win, function()
      vim.fn.winrestview(origin.position)
    end)
  end
end

function View:watch_buffer(buf)
  api.nvim_create_autocmd("BufWinLeave", {
    buffer = buf,
    callback = function()
      local origin = self.origin
      if self.buf ~= buf or not origin or not normal(origin.win) or api.nvim_win_get_buf(origin.win) ~= buf then
        return
      end
      local departure = { buf = buf, origin = origin }
      self.departure = departure
      vim.schedule(function()
        if self.departure == departure then
          self.departure = nil
        end
      end)
    end,
  })
  api.nvim_create_autocmd("BufUnload", {
    buffer = buf,
    callback = function()
      if self.buf ~= buf or not self.origin then
        return
      end
      local origin = self.origin
      if not normal(origin.win) then
        return
      end
      local replacement = api.nvim_win_get_buf(origin.win)
      local leaving = replacement == buf or (self.departure and self.departure.buf == buf)
      if not leaving then
        return
      end
      vim.schedule(function()
        if self.buf ~= buf or self.origin ~= origin or not normal(origin.win) then
          return
        end
        local current = api.nvim_win_get_buf(origin.win)
        if replacement == buf or current == replacement then
          self:restore_origin(origin)
        end
      end)
    end,
  })
end

function View:reset()
  self:loading(false)
  attachments.clear(self.draft)
  self:clear_parked_drafts()
  poll.clear(self)
  self.poll_timer, self.poll_next, self.poll_unfocused = nil, nil, nil
  self.avatar_request, self.avatar_marks, self.faces = nil, nil, {}
  self.home_anchor = nil
  self.read_id, self.post_id, self.draft, self.screen, self.parent = nil, nil, nil, nil, nil
  local origin = self.origin
  self.origin, self.departure = nil, nil
  if self:valid() then
    if origin and normal(origin.win) and api.nvim_win_get_buf(origin.win) == self.buf then
      self:restore_origin(origin)
    end
    api.nvim_buf_delete(self.buf, { force = true })
  end
  self.buf, self.conversation, self.workspace, self.names = nil, nil, nil, nil
end

function View:busy()
  if self.post_id then
    return true
  end
  if self.draft and not self:valid() then
    attachments.clear(self.draft)
    self.draft = nil
  end
  return self:has_draft_text() or (self.draft and self.draft.uncertain) or false
end

local function draft_key(conversation, root)
  return conversation.id .. ":" .. (root or "")
end

function View:clear_parked_drafts()
  for _, draft in pairs(self.parked_drafts or {}) do
    attachments.clear(draft)
  end
  self.parked_drafts = nil
end

function View:has_pending_drafts()
  return self:busy() or next(self.parked_drafts or {}) ~= nil
end

function View:park_draft()
  if self.post_id then
    self.io.tell("Wait for the send result")
    return false
  end
  local screen, conversation = self.screen, self.conversation
  local key = screen and not screen.home and conversation and draft_key(conversation, screen.root)
  if key and self:busy() then
    local draft = self.draft
    draft.prefix, draft.hint, draft.repairing = nil, nil, nil
    self.parked_drafts = self.parked_drafts or {}
    self.parked_drafts[key] = draft
    self.draft = nil
  end
  return true
end

function View:use_screen(screen, conversation)
  self:loading(false)
  attachments.clear(self.draft)
  poll.clear(self)
  local key = conversation and not screen.home and draft_key(conversation, screen.root)
  local draft = key and self.parked_drafts and self.parked_drafts[key]
  if draft then
    self.parked_drafts[key] = nil
  end
  self.screen, self.draft = screen, draft or { lines = { "" } }
end

function View:ensure_buffer()
  if not self:valid() then
    avatar.highlights()
    local buf = api.nvim_create_buf(false, true)
    -- Highlight groups are global, even when a different buffer changes the theme.
    local theme_hook = api.nvim_create_autocmd("ColorScheme", {
      callback = function()
        avatar.highlights()
        self:draw_avatars()
      end,
    })
    api.nvim_create_autocmd("BufWipeout", {
      buffer = buf,
      once = true,
      callback = function()
        pcall(api.nvim_del_autocmd, theme_hook)
        if self.buf == buf then
          self:clear_parked_drafts()
          if not self.post_id then
            attachments.clear(self.draft)
          end
        end
      end,
    })
    -- These local window options are remembered for this buffer only.
    api.nvim_create_autocmd("BufWinEnter", {
      buffer = buf,
      callback = function()
        vim.opt_local.wrap = true
        -- Layout padding is not source whitespace; keep listchars off here.
        vim.opt_local.list = false
        vim.opt_local.linebreak = true
        vim.opt_local.breakindent = true
        vim.opt_local.breakindentopt = "min:12"
        vim.opt_local.showbreak = ""
        vim.opt_local.foldmethod = "manual"
        vim.opt_local.foldenable = false
        vim.opt_local.foldcolumn = "0"
      end,
    })
    self.buf = buf
    api.nvim_buf_set_name(buf, "slackbuf://view/" .. buf)
    vim.bo[buf].buftype = "nofile"
    vim.bo[buf].bufhidden = "hide"
    vim.bo[buf].swapfile = false
    vim.bo[buf].undofile = false
    vim.bo[buf].undolevels = -1
    vim.bo[buf].modeline = false
    local mappings = {
      ["<CR>"] = { "activate", "Open Slack conversation, thread or link" },
      ["-"] = { "back", "Back to conversation history" },
      R = { "refresh", "Refresh messages" },
      n = { "more", "Load older messages" },
      N = { "new_dm", "Start a Slack DM" },
      W = { "change_workspace", "Change Slack workspace" },
      q = { "close", "Close Slack view" },
    }
    for key, action in pairs(mappings) do
      vim.keymap.set("n", key, function()
        local row = api.nvim_win_get_cursor(0)[1]
        local on_input = self.draft and self.draft.prefix and row > #self.draft.prefix
        if
          (on_input and (key == "R" or key == "n" or key == "<CR>"))
          or (key == "n" and self.screen and self.screen.root)
          or ((key == "N" or key == "W") and not (self.screen and self.screen.home))
        then
          -- Browsing shortcuts must not override Vim's normal editing
          -- commands on the input lines.
          api.nvim_feedkeys(vim.keycode(key), "n", false)
          return
        end
        self[action[1]](self)
      end, { buffer = buf, silent = true, desc = action[2] })
    end
    if vim.fn.has("mac") == 1 then
      vim.keymap.set("i", "<C-v>", function()
        self:paste_attachment()
      end, { buffer = buf, silent = true, desc = "Paste a Slack attachment" })
    end
    self:watch_buffer(buf)
    self:watch_draft(buf)
    poll.watch(self, buf)
    vim.bo[buf].filetype = "slackbuf"
  end
end

function View:shown_window()
  if not self:valid() then
    return
  end
  for _, win in ipairs(vim.fn.win_findbuf(self.buf)) do
    if normal(win) then
      return win
    end
  end
end

function View:focus(origin)
  local existing = self:shown_window()
  if existing then
    api.nvim_set_current_win(existing)
    return
  end
  if not origin or not normal(origin.win) then
    origin = self:capture_origin()
  end
  if not origin then
    self.io.tell("Open SlackBuf from a regular editor window", vim.log.levels.WARN)
    return
  end
  self.origin = origin
  api.nvim_win_set_buf(origin.win, self.buf)
  api.nvim_set_current_win(origin.win)
end

-- Virtual text only: animation must not modify the draft buffer or its undo
-- history, and must not trigger rendering or avatar requests.
function View:loading(on, row)
  if self.stop_spinner then
    self.stop_spinner()
    self.stop_spinner = nil
  end
  local buf, screen = self.buf, self.screen
  if self:valid() then
    api.nvim_buf_clear_namespace(buf, spinner_ns, 0, -1)
  end
  if not on or not self:valid() then
    return
  end
  self.stop_spinner = spinner.start(function()
    return self.buf == buf
      and self.screen == screen
      and api.nvim_buf_is_loaded(buf)
      and (screen.home and screen.loading or self.read_id ~= nil)
  end, function(frame)
    api.nvim_buf_set_extmark(buf, spinner_ns, row, 0, {
      id = 1,
      virt_text = { { frame .. " ", "DiagnosticInfo" } },
      virt_text_pos = "inline",
      right_gravity = false,
    })
  end)
end

function View:local_thread_unread(item)
  local account = self.io.read_account and self.io.read_account()
  return account ~= nil and thread_read.unread(account, self.conversation.id, item)
end

function View:paint()
  -- Preserve the cursor anchor in a background SlackBuf window without
  -- transferring focus from the editor window that is receiving input.
  if not self:visible() then
    local win = self:shown_window()
    if win then
      return api.nvim_win_call(win, function()
        self:paint()
      end)
    end
  end
  if not self:valid() or not self.screen or not self.conversation or not self.draft then
    return
  end
  local parked_drafts, conversation = self.parked_drafts, self.conversation
  local has_thread_draft = parked_drafts
    and function(root)
      return parked_drafts[draft_key(conversation, root)] ~= nil
    end
  local lines, items, highlights = render.rows(
    self.screen,
    conversation,
    self.workspace,
    self.names,
    has_thread_draft,
    function(item)
      return self:local_thread_unread(item)
    end
  )
  local prior_items = self.items or {}
  self.items = items
  local draft = self.draft
  local cursor, input_offset, anchor, anchor_offset
  if draft.prefix and self:visible() then
    cursor = api.nvim_win_get_cursor(0)
    input_offset = cursor[1] - #draft.prefix
    local selected = prior_items[cursor[1]]
    if input_offset <= 0 and selected then
      anchor = selected.ts
      local first = cursor[1]
      while first > 1 and prior_items[first - 1] == selected do
        first = first - 1
      end
      anchor_offset = cursor[1] - first
    end
  end
  draft.prefix = vim.list_slice(lines, 1, #lines)
  vim.list_extend(lines, draft.lines)
  self.painting = true
  vim.bo[self.buf].buftype = "acwrite"
  vim.bo[self.buf].modifiable = true
  vim.bo[self.buf].undolevels = -1
  api.nvim_buf_set_lines(self.buf, 0, -1, false, lines)
  sticky.set(self.buf, lines[1], render.heading_group(self.screen))
  self.painting = false
  api.nvim_buf_clear_namespace(self.buf, ns, 0, -1)
  draft.hint = nil
  self.avatar_marks = {}
  for _, h in ipairs(highlights) do
    local opts
    if h.avatar_row then
      self.avatar_marks[#self.avatar_marks + 1] = h
    elseif h.finish then
      opts = { end_col = h.finish, hl_group = h.group, url = h.url }
    else
      opts = { line_hl_group = h.group }
    end
    if opts then
      api.nvim_buf_set_extmark(self.buf, ns, h.line, h.start or 0, opts)
    end
  end
  self:draw_avatars()
  self:request_avatars()
  vim.bo[self.buf].undolevels = vim.go.undolevels
  vim.bo[self.buf].modified = self:has_draft_text()
  vim.bo[self.buf].modifiable = self.post_id == nil
  self:draft_hint()
  if input_offset and input_offset > 0 then
    local index = math.min(input_offset, #draft.lines)
    api.nvim_win_set_cursor(0, { #draft.prefix + index, math.min(cursor[2], #draft.lines[index]) })
  elseif anchor then
    for first = 1, #draft.prefix do
      if items[first] and items[first].ts == anchor then
        local row = first
        while row < first + anchor_offset and items[row + 1] == items[first] do
          row = row + 1
        end
        api.nvim_win_set_cursor(0, { row, math.min(cursor[2], #lines[row]) })
        break
      end
    end
  end
end

local function avatar_key(mark)
  if type(mark.user) == "string" and #mark.user <= 64 and mark.user:match("^[UW][A-Z0-9]+$") then
    return mark.user
  end
  if type(mark.bot) == "string" and #mark.bot <= 64 and mark.bot:match("^B[A-Z0-9]+$") then
    return mark.bot
  end
end

function View:draw_avatars()
  if not self:valid() or not self.avatar_marks or (self.draft and self.draft.repairing) then
    return
  end
  api.nvim_buf_clear_namespace(self.buf, avatar_ns, 0, -1)
  local painted = {}
  for _, mark in ipairs(self.avatar_marks) do
    local key = avatar_key(mark)
    local result = key and self.faces[key]
    local rows = key and painted[key]
    if not rows then
      rows = result and result.pixels and avatar.photo(result.pixels)
        or avatar.rows(mark.fallback, type(mark.bot) == "string" and mark.bot ~= "")
      if key then
        painted[key] = rows
      end
    end
    api.nvim_buf_set_extmark(self.buf, avatar_ns, mark.line, 0, {
      virt_text = rows[mark.avatar_row],
      virt_text_pos = "overlay",
      hl_mode = "replace",
    })
  end
end

function View:request_avatars()
  if self.avatar_request or not self:shown_window() then
    return
  end
  local authors, keys = {}, {}
  local now = vim.uv.now()
  for i = #self.avatar_marks, 1, -1 do
    local mark = self.avatar_marks[i]
    local key = avatar_key(mark)
    local prior = key and self.faces[key]
    if key and not keys[key] and (not prior or prior.retry_at and prior.retry_at <= now) then
      keys[key] = true
      authors[#authors + 1] = { user = mark.user or "", bot = mark.bot or "" }
      if #authors == 8 then
        break
      end
    end
  end
  if #authors == 0 then
    return
  end
  local request = { id = self.io.next(), keys = keys }
  self.avatar_request = request
  if not self.io.send("avatars", { request.id, authors }) then
    self:avatars_done(request.id, {})
    return
  end
  vim.defer_fn(function()
    if self.avatar_request == request then
      self:avatars_done(request.id, {})
    end
  end, 16000)
end

function View:avatars_done(id, payload)
  local request = self.avatar_request
  if not request or request.id ~= id then
    return
  end
  self.avatar_request = nil
  local retry = vim.uv.now() + 120000
  for key in pairs(request.keys) do
    local pixels = type(payload) == "table" and payload[key]
    self.faces[key] = avatar.valid(pixels) and { pixels = pixels } or { retry_at = retry }
  end
  self:draw_avatars()
  if self.avatar_marks then
    vim.schedule(function()
      if self:valid() and self.avatar_marks then
        self:request_avatars()
      end
    end)
  end
end

function View:change_workspace()
  if self:visible() and self.screen and self.screen.home then
    self.io.change_workspace()
  end
end

function View:new_dm()
  if self:visible() and self.screen and self.screen.home then
    self.io.new_dm()
  end
end

function View:home_item()
  return self.screen and self.screen.home and self:visible() and self.items[api.nvim_win_get_cursor(0)[1]] or nil
end

function View:paint_home(rows, status, loading)
  -- Preserve the cursor anchor in a background SlackBuf window without
  -- transferring focus from the editor window that is receiving input.
  if not self:visible() then
    local win = self:shown_window()
    if win then
      return api.nvim_win_call(win, function()
        self:paint_home(rows, status, loading)
      end)
    end
  end
  if not self:valid() or not self.screen or not self.screen.home then
    return
  end
  local screen = self.screen
  screen.loading = loading == true and status ~= nil
  local item = self:home_item()
  if item then
    self.home_anchor = item.id
  end
  local lines, items, section_rows, ranges, cursor_row = render.home(self.workspace, rows, status, self.home_anchor)
  self.items, self.home_row = items, cursor_row
  -- A fresh snapshot can change the target behind a row without changing
  -- its label. Always replace the item map, but leave an identical buffer
  -- (including cursor, view and extmarks) completely alone.
  if
    screen.painted_buf == self.buf
    and screen.painted_tick == api.nvim_buf_get_changedtick(self.buf)
    and vim.deep_equal(lines, screen.painted_lines)
  then
    if screen.loading ~= (self.stop_spinner ~= nil) then
      self:loading(screen.loading, 3)
    end
    return
  end
  local position = item and vim.fn.winsaveview()
  self.painting = true
  vim.bo[self.buf].buftype = "nofile"
  vim.bo[self.buf].modifiable = true
  vim.bo[self.buf].undolevels = -1
  api.nvim_buf_set_lines(self.buf, 0, -1, false, lines)
  sticky.set(self.buf, lines[1], render.heading_group(self.screen))
  api.nvim_buf_clear_namespace(self.buf, ns, 0, -1)
  api.nvim_buf_clear_namespace(self.buf, avatar_ns, 0, -1)
  for _, row in ipairs(section_rows) do
    api.nvim_buf_set_extmark(self.buf, ns, row, 0, { line_hl_group = "Title" })
  end
  api.nvim_buf_set_extmark(self.buf, ns, 1, 0, { line_hl_group = "Comment" })
  for _, range in ipairs(ranges) do
    api.nvim_buf_set_extmark(self.buf, ns, 1, range.start, { hl_group = "SlackBufHelpKey", end_col = range.finish })
  end
  vim.bo[self.buf].modified = false
  vim.bo[self.buf].modifiable = false
  self.painting = false
  screen.painted_buf, screen.painted_tick, screen.painted_lines =
    self.buf, api.nvim_buf_get_changedtick(self.buf), lines
  -- A cached list is immediately usable; animate only a cold loading row.
  self:loading(screen.loading, 3)
  if self:visible() then
    if position and items[cursor_row] and items[cursor_row].id == item.id then
      position.topline = math.max(1, position.topline + cursor_row - position.lnum)
      position.lnum, position.col = cursor_row, 0
      vim.fn.winrestview(position)
    else
      api.nvim_win_set_cursor(0, { self.home_row, 0 })
    end
  end
end

function View:show_home(rows, status, workspace, preferred, selected)
  if not self.screen or not self.screen.home then
    attachments.clear(self.draft)
    self.read_id, self.parent, self.conversation, self.draft, self.avatar_marks = nil, nil, nil, nil, nil
    poll.clear(self)
    self.screen, self.items = { home = true }, {}
    if selected then
      self.home_anchor = selected
    end
  end
  self.workspace = workspace
  self:ensure_buffer()
  local was_visible = self:visible()
  self:paint_home(rows, status, true)
  self:focus(preferred)
  if not was_visible and self:visible() then
    api.nvim_win_set_cursor(0, { self.home_row, 0 })
  end
end

function View:open(conversation, workspace, preferred, names)
  local busy = self:busy()
  if busy then
    if self:valid() then
      self:focus(preferred)
    end
    return
  end
  -- A reopened view must not wait for a response from when it was hidden.
  if not self:shown_window() then
    self.read_id = nil
  end
  if not self.conversation or self.conversation.id ~= conversation.id or not self.screen or self.screen.home then
    self.read_id, self.parent = nil, nil
    self:use_screen({ messages = {} }, conversation)
  elseif not self.draft then
    self:use_screen(self.screen)
  end
  self.conversation, self.workspace, self.names = conversation, workspace, names
  self:ensure_buffer()
  -- Render before installing the buffer, so BufEnter/window hooks cannot
  -- present an empty scratch buffer while selecting or starting a request.
  self:refresh()
  self:focus(preferred)
  self.start_poll()
end

function View:request(append)
  if self.read_id or self.post_id or not self.screen then
    return
  end
  poll.clear(self)
  local screen = self.screen
  local id = self.io.next()
  self.read_id, self.read_append = id, append
  pages.begin(screen, append)
  screen.status = screen.root and "Loading thread replies…" or "Loading…"
  self:paint()
  self:loading(true, 2)
  local ok
  if screen.root then
    ok = self.io.send("thread", { id, self.conversation.id, screen.root, append and screen.cursor or "" })
  else
    ok = self.io.send("history", { id, self.conversation.id, append and screen.cursor or "" })
  end
  if not ok then
    self.read_id = nil
    screen.status = "SlackBuf is unavailable · R to retry"
    self:loading(false)
    self:paint()
    return
  end
  vim.defer_fn(function()
    if self.read_id ~= id then
      return
    end
    self.read_id = nil
    screen.status = "Slack did not respond · R to retry"
    self:loading(false)
    self:paint()
  end, 30000)
end

function View:refresh()
  if self.screen and self.screen.home then
    self.io.home()
    return
  end
  self:request(false)
end

function View:more()
  if not self:visible() or not self.screen or self.screen.home then
    return
  end
  if self.screen.root then
    if self.read_id then
      self.io.tell("Thread replies are loading automatically")
    elseif self.screen.status then
      self.io.tell("Use R to retry loading the thread")
    else
      self.io.tell("All available thread replies are loaded")
    end
  elseif self.screen.cursor and self.screen.cursor ~= "" then
    self:request(true)
  else
    self.io.tell("No more messages to load")
  end
end

function View:activate()
  if not self:visible() or not self.screen then
    return
  end
  if not self.screen.home then
    local row, col = unpack(api.nvim_win_get_cursor(0))
    local marks = api.nvim_buf_get_extmarks(self.buf, ns, { row - 1, 0 }, { row - 1, -1 }, { details = true })
    for _, mark in ipairs(marks) do
      local detail = mark[4]
      if detail.url and mark[3] <= col and col < detail.end_col then
        local _, err = vim.ui.open(detail.url)
        if err then
          self.io.tell("Could not open Slack link: " .. err, vim.log.levels.WARN)
        end
        return
      end
    end
  end
  self:thread()
end

function View:thread()
  if not self:visible() or not self.screen then
    return
  end
  if self.screen.home then
    local item = self:home_item()
    if item then
      self.io.open_conversation(item)
    end
    return
  end
  if self.screen.root then
    return
  end
  local item = self.items[api.nvim_win_get_cursor(0)[1]]
  if not item or type(item.ts) ~= "string" or not self:park_draft() then
    return
  end
  self.read_id = nil
  self.parent = { screen = self.screen, pos = vim.fn.winsaveview() }
  self:use_screen({
    root = item.thread_ts or item.ts,
    messages = { item },
    expected_replies = tonumber(item.reply_count),
    expected_latest = item.latest_reply,
  }, self.conversation)
  self:refresh()
  api.nvim_win_set_cursor(0, { 1, 0 })
end

function View:back()
  if not self:visible() or not self.screen or self.screen.home or not self:park_draft() then
    return
  end
  if not self.parent then
    self.io.home()
    return
  end
  self.read_id = nil
  local parent = self.parent
  self:use_screen(parent.screen, self.conversation)
  self.parent = nil
  self:paint()
  if self:visible() then
    vim.fn.winrestview(parent.pos)
  end
end

function View:has_draft_text()
  local draft = self.draft
  return draft ~= nil and (#draft.lines > 1 or draft.lines[1] ~= "")
end

local function send_confirmation_enabled()
  return vim.g.slackbuf_confirm_send ~= false
end

function View:watch_draft(buf)
  api.nvim_buf_attach(buf, false, {
    on_lines = function(_, _, _, first)
      local draft = self.draft
      if self.buf ~= buf or self.painting or not draft or not draft.prefix or draft.repairing then
        return
      end
      local protected = first < #draft.prefix
      if not protected then
        local lines = api.nvim_buf_get_lines(buf, #draft.prefix, -1, false)
        draft.lines = #lines > 0 and lines or { "" }
        if #lines > 0 then
          return
        end
      end
      draft.repairing = true
      vim.schedule(function()
        if self.buf ~= buf or self.draft ~= draft or not self:valid() then
          return
        end
        draft.repairing = nil
        self:paint()
        if self:visible() then
          api.nvim_win_set_cursor(0, { #draft.prefix + 1, 0 })
        end
        if protected then
          self.io.tell("Edit the draft below the divider; message history is read-only", vim.log.levels.WARN)
        end
      end)
    end,
  })
  local direct_write
  local command_hook = api.nvim_create_autocmd("CmdlineLeave", {
    pattern = ":",
    callback = function()
      if send_confirmation_enabled() or api.nvim_get_current_buf() ~= buf or vim.v.event.abort then
        return
      end
      local ok, cmd = pcall(api.nvim_parse_cmd, vim.fn.getcmdline(), {})
      if
        not ok
        or cmd.cmd ~= "write"
        or next(cmd.args or {})
        or next(cmd.range or {})
        or (cmd.nextcmd and cmd.nextcmd ~= "")
      then
        return
      end
      local ticket = {}
      direct_write = ticket
      vim.schedule(function()
        if direct_write == ticket then
          direct_write = nil
        end
      end)
    end,
  })
  api.nvim_create_autocmd("BufUnload", {
    buffer = buf,
    once = true,
    callback = function()
      pcall(api.nvim_del_autocmd, command_hook)
    end,
  })
  api.nvim_create_autocmd("BufWriteCmd", {
    buffer = buf,
    callback = function(ev)
      local name = api.nvim_buf_get_name(buf)
      if ev.match ~= name then
        self.io.tell("Write the SlackBuf buffer without a filename to send", vim.log.levels.WARN)
        return
      end
      if not send_confirmation_enabled() and not direct_write then
        return
      end
      direct_write = nil
      self:submit()
    end,
  })
end

function View:paste_attachment()
  local draft = self.draft
  if
    self:visible()
    and draft
    and draft.prefix
    and not draft.repairing
    and not draft.uncertain
    and not self.post_id
    and api.nvim_win_get_cursor(0)[1] > #draft.prefix
  then
    local labels, err = attachments.paste(draft)
    if err then
      self.io.tell(err, vim.log.levels.WARN)
      return
    end
    if labels then
      api.nvim_put({ table.concat(labels, " ") }, "c", false, true)
      return
    end
  end
  api.nvim_feedkeys(vim.keycode("<C-v>"), "in", false)
end

function View:draft_hint()
  local draft = self.draft
  if draft.hint then
    pcall(api.nvim_buf_del_extmark, self.buf, ns, draft.hint)
    draft.hint = nil
  end
  if not draft.status then
    return
  end
  draft.hint = api.nvim_buf_set_extmark(self.buf, ns, #draft.prefix - 1, 0, {
    virt_text = { { "  " .. draft.status, draft.uncertain and "WarningMsg" or "Comment" } },
    virt_text_pos = "eol",
  })
end

function View:leave_draft()
  if self.post_id then
    self.io.tell("Wait for the send result")
    return false
  end
  if self:busy() and vim.fn.confirm("Discard this Slack draft?", "&Discard\n&Keep editing", 2) ~= 1 then
    return false
  end
  return true
end

function View:close()
  if not self:visible() or not self:leave_draft() then
    return
  end
  if self:busy() or (self.draft and self.draft.attachment_dir) then
    self:use_screen(self.screen)
    self:paint()
  end
  if not self:visible() then
    return
  end
  local item = self:home_item()
  if item then
    self.home_anchor = item.id
  end
  if self.screen and self.screen.home then
    self.io.leave_home()
  end
  self:loading(false)
  self.read_id = nil
  local win = api.nvim_get_current_win()
  local origin = self.origin
  if not origin or origin.win ~= win then
    origin = { win = win }
  end
  self:restore_origin(origin)
end

function View:submit()
  if not self:visible() or not self.draft or self.post_id then
    return
  end
  local draft = self.draft
  if self.screen.root and self.read_id then
    self.io.tell("Wait for the thread to finish loading before sending")
    return
  end
  if draft.uncertain then
    self.io.tell("Delivery is unknown. Check Slack before composing another message.", vim.log.levels.WARN)
    return
  end
  if draft.repairing or not vim.deep_equal(api.nvim_buf_get_lines(self.buf, 0, #draft.prefix, false), draft.prefix) then
    self.io.tell("Message history is read-only. Edit below the divider before sending.", vim.log.levels.WARN)
    return
  end
  local text, files = attachments.collect(draft)
  local count = #files
  if count > attachments.limit then
    self.io.tell("Attach up to 5 files per message", vim.log.levels.WARN)
    return
  end
  if count > 0 and vim.trim(text) == "" then
    text = ""
  end
  if (count == 0 and vim.trim(text) == "") or vim.fn.strchars(text) > 4000 then
    self.io.tell("Enter a message of 1–4000 characters", vim.log.levels.WARN)
    return
  end
  if send_confirmation_enabled() then
    local target = render.label(self.conversation) .. (self.screen.root and " as a thread reply?" or "?")
    local prompt = count > 0 and ("Send %d attachment(s) to "):format(count) or "Send to "
    if vim.fn.confirm(prompt .. target, "&Send\n&Cancel", 2) ~= 1 then
      return
    end
  end
  self.poll_request = nil
  self.read_id = nil -- a pre-send response must not erase the confirmed message
  self.post_id = self.io.next()
  draft.status, draft.sent_text = "Sending…", text
  vim.bo[self.buf].modifiable = false
  self:draft_hint()
  local args = { self.post_id, self.conversation.id, self.screen.root or "", text }
  if count > 0 then
    args[5] = files
  end
  if not self.io.send("post", args) then
    self.post_id, draft.status = nil, nil
    vim.bo[self.buf].modifiable = true
    self:draft_hint()
  end
end

function View:event(id, kind, payload)
  if kind == "delta" or kind == "delta_error" then
    poll.event(self, id, kind, payload)
    return
  end
  if kind == "avatars" then
    self:avatars_done(id, payload)
    return
  end
  if id == self.post_id then
    self.post_id = nil
    if not self:valid() then
      attachments.clear(self.draft)
      self.draft = nil
      if kind == "posted" or kind == "attachments_posted" then
        self.io.tell("Message sent")
      else
        self.io.tell(render.plain(payload), vim.log.levels.WARN)
      end
      return
    end
    if not self.draft then
      return
    end
    if kind == "attachments_posted" then
      self.io.tell("Attachments sent")
      local draft = self.draft
      attachments.clear(draft)
      draft.lines, draft.sent_text, draft.status = { "" }, nil, nil
      self:refresh()
      if self:visible() then
        api.nvim_win_set_cursor(0, { #draft.prefix + 1, 0 })
      end
    elseif kind == "posted" then
      self.io.tell("Message sent")
      local draft = self.draft
      attachments.clear(draft)
      self.screen.messages[#self.screen.messages + 1] = {
        user = type(payload) == "table" and payload.user or nil,
        username = "You",
        text = draft.sent_text,
        ts = type(payload) == "table" and payload.ts or payload,
        literal = true,
      }
      draft.lines, draft.sent_text, draft.status = { "" }, nil, nil
      self:paint()
      if self:visible() then
        api.nvim_win_set_cursor(0, { #draft.prefix + 1, 0 })
      end
      poll.apply(self)
    else
      self.draft.status = render.plain(payload)
      self.draft.uncertain = kind == "post_uncertain"
      vim.bo[self.buf].modifiable = true
      self:draft_hint()
      self.io.tell(self.draft.status, vim.log.levels.WARN)
    end
  elseif id == self.read_id then
    self.read_id = nil
    self:loading(false)
    if not self:valid() or not self.screen then
      return
    end
    local screen = self.screen
    screen.status = nil
    if (kind == "history" or kind == "thread") and type(payload) == "table" then
      if pages.accept(screen, kind, payload, self.read_append) then
        self:request(true)
        return
      end
      if kind == "thread" and screen.root and not screen.status and self:visible() and self.io.read_account then
        thread_read.record(self.io.read_account(), self.conversation.id, screen.root, screen.messages)
      end
    else
      screen.status = render.plain(payload)
      if screen.root then
        screen.status = "Thread not fully loaded · " .. screen.status .. " · R to retry"
      end
    end
    self:paint()
  end
end

return M
