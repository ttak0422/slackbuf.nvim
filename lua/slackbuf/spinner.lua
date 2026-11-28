local M = {}
local frames = { "⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏" }

-- A stopped spinner can have one scheduled callback left; it must not draw.
function M.start(active, draw)
  local stopped, frame = false, 1
  local function tick()
    if stopped or not active() then
      return
    end
    draw(frames[frame])
    frame = frame % #frames + 1
    vim.defer_fn(tick, 95)
  end
  tick()
  return function()
    stopped = true
  end
end

return M
