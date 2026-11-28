local timestamp = require("slackbuf.timestamp")
local M = {}

-- Reply count and latest_reply come from the root, while the page cursor
-- comes from the listing. Do not treat an empty cursor as completion if
-- the listing still contradicts the root metadata.
local function thread_progress(screen)
  local seen, count, tail = {}, 0, nil
  for _, item in ipairs(screen.messages) do
    local ts = item.ts
    if ts == screen.root then
      local replies = tonumber(item.reply_count)
      if replies then
        screen.expected_replies = replies
        screen.expected_latest = item.latest_reply
      else
        screen.expected_latest = item.latest_reply or screen.expected_latest
      end
    elseif not item.literal and timestamp.parts(ts) and not seen[ts] then
      seen[ts] = true
      count = count + 1
      if not tail or timestamp.before(tail, ts) then
        tail = ts
      end
    end
  end
  local latest = screen.expected_latest
  local missing = (screen.expected_replies or 0) > count
    or (timestamp.parts(latest) and (not tail or timestamp.before(tail, latest)))
  return missing, tail
end

function M.begin(screen, append)
  if screen.root and not append then
    screen.thread_cursors = {}
  end
end

-- Replace acknowledged local echoes by Slack timestamp, never by text.
function M.replace_echo(messages, index, remote)
  if messages[index].literal and not remote.literal then
    messages[index] = remote
    return true
  end
  return false
end

local function merge(screen, kind, page, append)
  local messages = type(page.messages) == "table" and page.messages or {}
  if kind == "history" then
    messages = vim.fn.reverse(messages)
  end
  local seen = {}
  if not append then
    local retained = false
    for _, item in ipairs(messages) do
      if item.ts then
        seen[item.ts] = true
      end
    end
    for _, item in ipairs(screen.messages) do
      if item.literal and timestamp.parts(item.ts) and not seen[item.ts] then
        messages[#messages + 1] = item
        retained = true
      end
    end
    if retained then
      timestamp.sort_messages(messages)
    end
    screen.messages = messages
    screen.poll_watermark = nil
    return
  end

  local extra = {}
  for i, item in ipairs(screen.messages) do
    if item.ts then
      seen[item.ts] = i
    end
  end
  for _, item in ipairs(messages) do
    local index = item.ts and seen[item.ts]
    if type(index) == "number" then
      M.replace_echo(screen.messages, index, item)
    elseif item.ts and not index then
      extra[#extra + 1] = item
      seen[item.ts] = true
    end
  end
  if kind == "history" then
    screen.messages = vim.list_extend(extra, screen.messages)
  else
    vim.list_extend(screen.messages, extra)
  end
end

-- Update the loaded page state. Only threads ask the caller to fetch again;
-- history leaves its continuation for the explicit "more" action.
function M.accept(screen, kind, page, append)
  merge(screen, kind, page, append)
  screen.cursor = type(page.cursor) == "string" and page.cursor or ""
  if not screen.root then
    return false
  end

  timestamp.sort_messages(screen.messages)
  local missing, tail = thread_progress(screen)
  local cursors = screen.thread_cursors
  if screen.cursor == "" and missing then
    local next_cursor = "ts:" .. (tail or screen.root)
    if cursors[next_cursor] then
      screen.status = "Some replies are unavailable · R to retry"
      return false
    end
    screen.cursor = next_cursor
  end
  if screen.cursor == "" then
    return false
  end
  if cursors[screen.cursor] then
    screen.status = "Slack repeated a reply cursor · R to retry"
    return false
  end
  cursors[screen.cursor] = true
  return true
end

return M
