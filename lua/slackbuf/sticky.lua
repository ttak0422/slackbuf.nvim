local api = vim.api
local M = {}
local sources, overlays = {}, {}
local pending = false
local ns = api.nvim_create_namespace("slackbuf-sticky")

local function paint(source)
  api.nvim_buf_set_lines(source.buf, 0, -1, false, { source.title })
  api.nvim_buf_clear_namespace(source.buf, ns, 0, -1)
  if source.highlight then
    api.nvim_buf_set_extmark(source.buf, ns, 0, 0, { line_hl_group = source.highlight })
  end
end

local function sync_style(win, overlay)
  local style = vim.wo[win].winhighlight
  local active = api.nvim_get_current_win() == win
  if overlay.style == style and overlay.active == active then
    return
  end
  overlay.style, overlay.active = style, active
  local groups = {}
  for from, to in style:gmatch("([^,:]+):([^,]+)") do
    groups[from] = to
  end
  -- A float normally uses NormalFloat. Match the source window’s canvas,
  -- while keeping any source remapping of the heading’s text highlight.
  local normal = (not active and groups.NormalNC) or groups.Normal or (active and "Normal" or "NormalNC")
  groups.Normal, groups.NormalNC, groups.NormalFloat = normal, normal, normal
  local mappings = {}
  for from, to in pairs(groups) do
    mappings[#mappings + 1] = from .. ":" .. to
  end
  vim.wo[overlay.win].winhighlight = table.concat(mappings, ",")
end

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
  -- Start at the buffer text, not at the window’s sign/number gutter.
  local col = vim.fn.getwininfo(win)[1].textoff
  local width = api.nvim_win_get_width(win) - col
  if width < 1 then
    hide(win)
    return
  end
  if not source.buf then
    source.buf = api.nvim_create_buf(false, true)
    vim.bo[source.buf].bufhidden = "hide"
    paint(source)
  end

  -- Window-relative row 0 is the text area, below any existing winbar.
  local overlay = overlays[win]
  if overlay and overlay.buf == source.buf and api.nvim_win_is_valid(overlay.win) then
    if overlay.col ~= col or overlay.width ~= width then
      api.nvim_win_set_config(overlay.win, { relative = "win", win = win, row = 0, col = col, width = width })
      overlay.col, overlay.width = col, width
    end
    sync_style(win, overlay)
    return
  end
  hide(win)
  local float = api.nvim_open_win(source.buf, false, {
    relative = "win",
    win = win,
    row = 0,
    col = col,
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
  vim.wo[float].winblend = 0
  overlays[win] = { win = float, buf = source.buf, col = col, width = width }
  sync_style(win, overlays[win])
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

local group = api.nvim_create_augroup("SlackBufStickyHeading", { clear = true })
api.nvim_create_autocmd({ "BufWinEnter", "BufWinLeave", "WinEnter", "WinClosed", "TabEnter" }, {
  group = group,
  callback = function(ev)
    if
      sources[ev.buf]
      or (ev.event == "WinClosed" and overlays[tonumber(ev.match)])
      or (ev.event == "TabEnter" and next(sources))
      or (ev.event == "WinEnter" and next(overlays))
    then
      schedule()
    end
  end,
})
api.nvim_create_autocmd("OptionSet", {
  group = group,
  pattern = { "number", "relativenumber", "numberwidth", "signcolumn", "foldcolumn", "statuscolumn" },
  callback = function()
    if next(overlays) then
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

function M.set(buf, title, highlight)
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
  if source.title ~= title or source.highlight ~= highlight then
    source.title, source.highlight = title, highlight
    if source.buf then
      paint(source)
    end
    schedule()
  end
end

return M
