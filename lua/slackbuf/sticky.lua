local api = vim.api
local M = {}
local sources, overlays = {}, {}
local pending = false

local function hide(win)
  local overlay = overlays[win]
  overlays[win] = nil
  if overlay and api.nvim_win_is_valid(overlay.win) then
    api.nvim_win_close(overlay.win, true)
  end
end

local function sync(win, source)
  local view = api.nvim_win_call(win, vim.fn.winsaveview)
  if view.topline == 1 and view.skipcol == 0 then
    hide(win)
    return
  end
  if not source.buf then
    source.buf = api.nvim_create_buf(false, true)
    vim.bo[source.buf].bufhidden = "hide"
    api.nvim_buf_set_lines(source.buf, 0, -1, false, { source.title })
  end

  -- Window-relative row 0 is the text area, below any existing winbar.
  local width = api.nvim_win_get_width(win)
  local overlay = overlays[win]
  if overlay and overlay.buf == source.buf and api.nvim_win_is_valid(overlay.win) then
    if overlay.width ~= width then
      api.nvim_win_set_width(overlay.win, width)
      overlay.width = width
    end
    return
  end
  hide(win)
  local float = api.nvim_open_win(source.buf, false, {
    relative = "win",
    win = win,
    row = 0,
    col = 0,
    width = width,
    height = 1,
    style = "minimal",
    border = "none",
    focusable = false,
    mouse = false,
    noautocmd = true,
    zindex = 45,
  })
  vim.wo[float].wrap = false
  vim.wo[float].winhighlight = "Normal:SlackBufStickyHeading,NormalFloat:SlackBufStickyHeading"
  overlays[win] = { win = float, buf = source.buf, width = width }
end

local function schedule()
  if pending then
    return
  end
  pending = true
  vim.schedule(function()
    pending = false
    for win, overlay in pairs(overlays) do
      local source = api.nvim_win_is_valid(win) and sources[api.nvim_win_get_buf(win)]
      if not source or source.buf ~= overlay.buf then
        hide(win)
      end
    end
    for _, win in ipairs(api.nvim_tabpage_list_wins(0)) do
      local source = api.nvim_win_is_valid(win) and sources[api.nvim_win_get_buf(win)]
      if source and api.nvim_win_get_config(win).relative == "" then
        sync(win, source)
      end
    end
  end)
end

local function highlight()
  api.nvim_set_hl(0, "SlackBufStickyHeading", { default = true, link = "WinBar" })
end

local group = api.nvim_create_augroup("SlackBufStickyHeading", { clear = true })
highlight()
api.nvim_create_autocmd("ColorScheme", { group = group, callback = highlight })
api.nvim_create_autocmd({ "BufWinEnter", "BufWinLeave", "WinEnter", "WinClosed", "TabEnter" }, {
  group = group,
  callback = function(ev)
    if
      sources[ev.buf]
      or (ev.event == "WinClosed" and overlays[tonumber(ev.match)])
      or (ev.event == "TabEnter" and next(sources))
    then
      schedule()
    end
  end,
})
api.nvim_create_autocmd("WinScrolled", {
  group = group,
  callback = function()
    for key in pairs(vim.v.event) do
      local win = tonumber(key)
      if win and api.nvim_win_is_valid(win) and sources[api.nvim_win_get_buf(win)] then
        schedule()
        return
      end
    end
  end,
})

function M.set(buf, title)
  if vim.g.slackbuf_sticky_heading == false then
    return
  end
  local source = sources[buf]
  if not source then
    source = {}
    sources[buf] = source
    api.nvim_create_autocmd("BufUnload", {
      group = group,
      buffer = buf,
      once = true,
      callback = function()
        sources[buf] = nil
        vim.schedule(function()
          if source.buf and api.nvim_buf_is_valid(source.buf) then
            api.nvim_buf_delete(source.buf, { force = true })
          end
        end)
        schedule()
      end,
    })
  end
  if source.title ~= title then
    source.title = title
    if source.buf then
      api.nvim_buf_set_lines(source.buf, 0, -1, false, { title })
    end
    schedule()
  end
end

return M
