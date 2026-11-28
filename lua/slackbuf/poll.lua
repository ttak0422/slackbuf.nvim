local M = {}

-- Compare Slack timestamps without losing fractional precision to Lua doubles.
local function parts(ts)
  if type(ts) ~= "string" then
    return
  end
  return ts:match("^(%d+)%.(%d%d%d%d%d%d)$")
end

local function before(a, b)
  local sa, fa = parts(a)
  local sb, fb = parts(b)
  if #sa ~= #sb then
    return #sa < #sb
  end
  if sa ~= sb then
    return sa < sb
  end
  return fa < fb
end

local function interval()
  local seconds = vim.g.slackbuf_poll_interval
  if seconds == nil then
    return 6000
  end
  if type(seconds) ~= "number" or seconds <= 0 then
    return 0
  end
  return math.max(6000, seconds * 1000)
end

function M.active(view)
  return view:visible() and not view.poll_unfocused and view.screen and not view.screen.home and view.draft
end

function M.apply(view)
  local delta = view.poll_pending
  if
    not delta
    or not M.active(view)
    or view.read_id
    or view.post_id
    or view:has_draft_text()
    or view.draft.uncertain
    or view.draft.repairing
    or vim.bo[view.buf].modified
    or vim.api.nvim_get_mode().mode ~= "n"
  then
    return
  end
  view.poll_pending = nil
  local seen, extra = {}, {}
  for _, item in ipairs(view.screen.messages) do
    if item.ts then
      seen[item.ts] = true
    end
  end
  for ts, item in pairs(delta) do
    if not view.screen.poll_watermark or before(view.screen.poll_watermark, ts) then
      view.screen.poll_watermark = ts
    end
    if not seen[ts] then
      extra[#extra + 1] = item
    end
  end
  if #extra == 0 then
    return
  end
  vim.list_extend(view.screen.messages, extra)
  table.sort(view.screen.messages, function(a, b)
    if not parts(a.ts) then
      return parts(b.ts) ~= nil
    end
    if not parts(b.ts) then
      return false
    end
    return before(a.ts, b.ts)
  end)
  view:paint()
end

function M.clear(view)
  view.poll_request, view.poll_pending = nil, nil
end

local function send(view, request, cursor)
  local id = view.io.next()
  request.id = id
  if not view.io.send("delta", { id, view.conversation.id, view.screen.root or "", request.oldest, cursor }) then
    view.poll_request = nil
    return
  end
  vim.defer_fn(function()
    if view.poll_request == request and request.id == id then
      view.poll_request = nil
    end
  end, 17000)
end

function M.tick(view)
  if interval() == 0 or not M.active(view) then
    return
  end
  M.apply(view)
  if
    view.poll_request
    or view.poll_pending
    or view.read_id
    or view.post_id
    or view.screen.status
    or (view.screen.root and view.screen.cursor ~= "")
    or vim.uv.now() < (view.poll_next or 0)
  then
    return
  end
  view.poll_next = vim.uv.now() + interval()
  local oldest = view.screen.poll_watermark or "0.000000"
  for _, item in ipairs(view.screen.messages) do
    -- A locally confirmed send may be newer than an unseen incoming reply.
    if not item.literal and parts(item.ts) and before(oldest, item.ts) then
      oldest = item.ts
    end
  end
  local request = { oldest = oldest, items = {}, cursors = {}, pages = 0 }
  view.poll_request = request
  send(view, request, "")
end

function M.watch(view, buf)
  local function start()
    if view.poll_timer or interval() == 0 or not M.active(view) then
      return
    end
    local timer = {}
    view.poll_timer = timer
    local function next_tick()
      if view.poll_timer ~= timer then
        return
      end
      if interval() == 0 or not M.active(view) then
        view.poll_timer = nil
        return
      end
      M.tick(view)
      vim.defer_fn(next_tick, interval())
    end
    vim.defer_fn(next_tick, interval())
  end
  vim.api.nvim_create_autocmd("BufEnter", { buffer = buf, callback = start })
  vim.api.nvim_create_autocmd("ModeChanged", {
    buffer = buf,
    callback = function()
      if vim.api.nvim_get_mode().mode == "n" then
        vim.schedule(function()
          M.apply(view)
        end)
      end
    end,
  })
  local focus = vim.api.nvim_create_autocmd({ "FocusLost", "FocusGained" }, {
    callback = function(event)
      if view.buf ~= buf then
        return
      end
      view.poll_unfocused = event.event == "FocusLost"
      if view.poll_unfocused then
        view.poll_timer = nil
      else
        start()
        M.tick(view)
      end
    end,
  })
  vim.api.nvim_create_autocmd("BufLeave", {
    buffer = buf,
    callback = function()
      view.poll_timer = nil
      M.clear(view)
    end,
  })
  vim.api.nvim_create_autocmd("BufUnload", {
    buffer = buf,
    once = true,
    callback = function()
      pcall(vim.api.nvim_del_autocmd, focus)
    end,
  })
  view.start_poll = start
end

function M.event(view, id, kind, payload)
  local request = view.poll_request
  if not request or request.id ~= id then
    return
  end
  if not M.active(view) or view.read_id or view.post_id then
    view.poll_request = nil
    return
  end
  if kind ~= "delta" or type(payload) ~= "table" then
    view.poll_request = nil
    if type(payload) == "string" and payload:find("rate limited", 1, true) then
      local duration = payload:match("retry after ([%w%.]+)")
      local seconds = 0
      for amount, unit in (duration or ""):gmatch("(%d+%.?%d*)([hms])") do
        seconds = seconds + tonumber(amount) * ({ h = 3600, m = 60, s = 1 })[unit]
      end
      view.poll_next = vim.uv.now() + math.max(60000, seconds * 1000)
    end
    return
  end
  for _, item in ipairs(type(payload.messages) == "table" and payload.messages or {}) do
    if parts(item.ts) and before(request.oldest, item.ts) then
      request.items[item.ts] = item
    end
  end
  local cursor = type(payload.cursor) == "string" and payload.cursor or ""
  if cursor ~= "" then
    request.pages = request.pages + 1
    if request.cursors[cursor] or request.pages >= 16 then
      view.poll_request = nil
      return
    end
    request.cursors[cursor] = true
    send(view, request, cursor)
    return
  end
  view.poll_request = nil
  if next(request.items) then
    view.poll_pending = request.items
    M.apply(view)
  end
end

return M
