local M = {}
local indent = "     "

local system_names = { USLACK = "Slack", USLACKBOT = "Slackbot" }
local entities = { lt = "<", gt = ">", amp = "&" }
local reaction_overrides = {}

function M.set_reaction_overrides(overrides)
  local checked = {}
  for name, glyph in pairs(overrides or {}) do
    assert(
      type(name) == "string" and name ~= "" and type(glyph) == "string" and glyph ~= "",
      "SlackBuf reaction overrides must map Slack names to non-empty strings"
    )
    checked[name] = M.plain(glyph)
  end
  reaction_overrides = checked
end

function M.plain(value)
  return (type(value) == "string" and value or ""):gsub("[%z\1-\31\127]", " ")
end

function M.label(conversation)
  local name = M.plain(conversation.name)
  local id = M.plain(conversation.id)
  if conversation.kind == "person" then
    local handle = M.plain(conversation.handle)
    if name ~= "" and handle ~= "" and name ~= handle then
      return name .. " (@" .. handle .. ")"
    end
    return name == "" and id or name
  end
  if conversation.kind ~= "im" then
    local marker = conversation.kind == "private_channel" and " (private)" or ""
    return "#" .. (name == "" and id or name) .. marker
  end
  local user = M.plain(conversation.user)
  name = system_names[user] or (name == "" and user or name)
  if name == "" then
    return "Unknown DM"
  end
  return vim.startswith(name, "@") and name or ("@" .. name)
end

-- This is the root message's count, not the conversation-wide unread flag.
function M.thread_unread(message)
  return (message.thread_ts == nil or message.thread_ts == message.ts)
    and type(message.unread_count) == "number"
    and message.unread_count > 0
end

function M.catalog_label(conversation)
  local name = M.label(conversation)
  return conversation.has_unread == true and ("● " .. name) or name
end

local function time_at(ts, format)
  local n = tonumber(ts)
  if n and n >= 0 and n <= 253402300799 then
    local ok, display = pcall(os.date, format, math.floor(n))
    if ok then
      return display
    end
  end
end

local function unescape(line)
  return (line:gsub("&(%a+);", entities))
end

function M.message_line(value, names, literal)
  local line = M.plain(value)
  if literal then
    return line, {}
  end
  local chunks, spans, bytes = {}, {}, 0
  local function emit(text, group, url)
    chunks[#chunks + 1] = text
    if group and #text > 0 then
      spans[#spans + 1] = { group = group, start = bytes, finish = bytes + #text, url = url }
    end
    bytes = bytes + #text
  end
  local start = 1
  while start <= #line do
    local open = line:find("[`<]", start)
    if not open then
      emit(unescape(line:sub(start)))
      break
    end
    emit(unescape(line:sub(start, open - 1)))
    local char = line:sub(open, open)
    local close = line:find(char == "`" and "`" or ">", open + 1, true)
    if not close then
      emit(char)
      start = open + 1
    else
      local inner = line:sub(open + 1, close - 1)
      if char == "`" then
        emit(unescape(inner), "SlackBufInlineCode")
        start = close + 1
      else
        local uid = inner:match("^@([UW][A-Z0-9]+)$")
        local target, label = inner:match("^([^|]+)|(.+)$")
        target = unescape(target or inner)
        if uid then
          local name = system_names[uid] or M.plain(names and names[uid])
          emit("@" .. (name ~= "" and name or uid), "Special")
          start = close + 1
        elseif target:match("^https?://[^%s<>]+$") or target:match("^mailto:[^%s<>]+$") then
          emit(label and unescape(label) or target, "SlackBufLink", target)
          start = close + 1
        else
          emit("<")
          start = open + 1
        end
      end
    end
  end
  return table.concat(chunks), spans
end

local function author(item, conversation, names)
  local id = M.plain(item.user)
  local name = system_names[id] or M.plain(names and names[id])
  if name == "" and id ~= "" and id == conversation.user then
    name = M.plain(conversation.name)
  end
  if name == "" then
    name = M.plain(item.username)
  end
  if name == "" then
    name = id
  end
  if name == "" then
    name = M.plain(item.bot_id)
  end
  if name == "" then
    name = "Unknown sender"
  end
  return name, id ~= "" and id or name
end

local function reactions(item)
  local chips = {}
  if type(item.reactions) ~= "table" then
    return chips
  end
  for _, reaction in ipairs(item.reactions) do
    local name = M.plain(reaction.name)
    if name ~= "" and type(reaction.count) == "number" and reaction.count > 0 then
      local glyph = reaction_overrides[name] or ":" .. name .. ":"
      local count = reaction.count > 1 and ((glyph:match("%s$") and "" or " ") .. reaction.count) or ""
      chips[#chips + 1] = glyph .. count
    end
  end
  return chips
end

function M.help(screen)
  local actions = {}
  if screen.home then
    actions[#actions + 1] = { "Enter", "Open" }
    actions[#actions + 1] = { "N", "New DM" }
  else
    actions[#actions + 1] = { "Enter", screen.root and "Link" or "Thread / Link" }
  end
  if not screen.home then
    actions[#actions + 1] = { "-", "Back" }
  end
  actions[#actions + 1] = { "R", "Refresh" }
  if screen.home then
    actions[#actions + 1] = { "W", "Change Workspace" }
  end
  actions[#actions + 1] = { "q", "Close" }
  if not screen.home and not screen.root and screen.cursor and screen.cursor ~= "" then
    actions[#actions + 1] = { "n", "Older messages" }
  end
  local text, ranges = "", {}
  for _, action in ipairs(actions) do
    if text ~= "" then
      text = text .. "  ·  "
    end
    local start = #text
    text = text .. action[1] .. " " .. action[2]
    ranges[#ranges + 1] = { start = start, finish = start + #action[1] }
  end
  return text, ranges
end

function M.home(workspace, rows, status, selected)
  local help, ranges = M.help({ home = true })
  local lines, items, section_rows = { workspace .. " · Conversations", help, "" }, {}, {}
  if status then
    lines[#lines + 1] = status
    lines[#lines + 1] = ""
  end
  local first, anchor
  for _, section in ipairs({ { "Channels", false }, { "Direct messages", true } }) do
    lines[#lines + 1] = section[1]
    section_rows[#section_rows + 1] = #lines - 1
    local count = 0
    for _, candidate in ipairs(rows) do
      local dm = candidate.kind == "im"
      if dm == section[2] then
        count = count + 1
        lines[#lines + 1] = "  " .. M.catalog_label(candidate)
        items[#lines] = candidate
        first = first or #lines
        if candidate.id == selected then
          anchor = #lines
        end
      end
    end
    if count == 0 then
      lines[#lines + 1] = "  (none)"
    end
    lines[#lines + 1] = ""
  end
  return lines, items, section_rows, ranges, anchor or first or 1
end

function M.heading_group(screen)
  return not screen.home and "Title" or nil
end

function M.rows(screen, conversation, workspace, names, has_thread_draft, unread_fallback)
  local lines, items, highlights = {}, {}, {}
  local function add(text, group, item)
    lines[#lines + 1] = text
    items[#lines] = item
    if group then
      highlights[#highlights + 1] = { line = #lines - 1, group = group }
    end
  end
  local function separator(label)
    add("  ── " .. label .. " ──", "Comment")
  end
  local function color(group, start, finish, url)
    highlights[#highlights + 1] = { line = #lines - 1, group = group, start = start, finish = finish, url = url }
  end
  local function pixels(row, item, id)
    highlights[#highlights + 1] = {
      line = #lines - 1,
      avatar_row = row,
      user = item.user,
      bot = item.bot_id,
      fallback = id,
    }
  end
  local glyph = conversation.kind == "private_channel" and "◆ " or ""
  local heading = glyph
    .. M.label(conversation)
    .. (screen.root and " · Thread" or (conversation.kind == "im" and " · DM" or ""))
  if screen.root and screen.messages[1] then
    local from = author(screen.messages[1], conversation, names)
    local count = math.max(#screen.messages - 1, tonumber(screen.messages[1].reply_count) or 0)
    heading = glyph
      .. M.label(conversation)
      .. " › Thread from "
      .. from
      .. (" · %d %s"):format(count, count == 1 and "reply" or "replies")
  end
  if workspace and workspace ~= "" then
    heading = workspace .. " / " .. heading
  end
  add(heading, M.heading_group(screen))
  local help, ranges = M.help(screen)
  add(help, "Comment")
  for _, range in ipairs(ranges) do
    color("SlackBufHelpKey", range.start, range.finish)
  end
  if screen.status then
    add(screen.status, "Comment")
  end
  add("")
  local prior_day
  for index, item in ipairs(screen.messages) do
    local day = time_at(item.ts, "%Y-%m-%d")
    if day and day ~= prior_day then
      separator(day)
      add("")
      prior_day = day
    end
    local name, id = author(item, conversation, names)
    local name_end = #indent + #name
    local timestamp = time_at(item.ts, "%H:%M") or M.plain(item.ts)
    local chips = reactions(item)
    local stamp_end = name_end + 2 + #timestamp
    local reaction_text = #chips > 0 and ("  " .. table.concat(chips, "  ")) or ""
    add(indent .. name .. "  " .. timestamp .. reaction_text, nil, item)
    pixels(1, item, id)
    color("SlackBufAuthor", #indent, name_end)
    if timestamp ~= "" then
      color("SlackBufTime", name_end + 2, stamp_end)
    end
    if #chips > 0 then
      color("Special", stamp_end + 2, #lines[#lines])
    end
    local fenced = false
    for line, part in ipairs(vim.split(item.text or "", "\n", { plain = true })) do
      local fence = not item.literal and part:match("^%s*```")
      local body, spans
      if fence or fenced then
        body, spans = unescape(M.plain(part)), {}
        if #body > 0 then
          spans[1] = { group = "SlackBufInlineCode", start = 0, finish = #body }
        end
        if fence then
          fenced = not fenced
        end
      else
        body, spans = M.message_line(part, names, item.literal)
      end
      add(indent .. body, nil, item)
      if line == 1 then
        pixels(2, item, id)
      end
      for _, span in ipairs(spans) do
        color(span.group, #indent + span.start, #indent + span.finish, span.url)
      end
    end
    if type(item.files) == "table" then
      for _, file in ipairs(item.files) do
        if type(file) == "table" then
          local name = M.plain(file.title or file.name)
          add(indent .. "[Attachment: " .. (name ~= "" and name or "File") .. "]", "Special", item)
        end
      end
    end
    if not screen.root then
      local root = item.thread_ts or item.ts
      local draft = type(root) == "string" and has_thread_draft and has_thread_draft(root)
      local count = type(item.reply_count) == "number" and item.reply_count or 0
      if count > 0 then
        local replies = indent .. "↳ " .. count .. (count == 1 and " reply" or " replies")
        local label = replies .. (draft and " (Draft)" or "")
        local unread = M.thread_unread(item)
          or (
            item.unread_count == nil
            and (not item.thread_ts or item.thread_ts == item.ts)
            and unread_fallback
            and unread_fallback(item)
          )
        add(label .. (unread and "  ● Unread" or ""), "DiagnosticInfo", item)
        if draft then
          color("DiagnosticWarn", #replies + 1, #label)
        end
        if unread then
          color("DiagnosticWarn", #label + 2, #lines[#lines])
        end
      elseif draft then
        add(indent .. "↳ Draft", "DiagnosticWarn", item)
      end
    end
    if screen.root and index == 1 and #screen.messages > 1 then
      add(indent .. string.rep("─", 24), "Comment")
    end
    add("")
  end
  if #screen.messages == 0 and not screen.status then
    add("(no messages)", "Comment")
  end
  separator(screen.root and "Reply in thread" or "New message")
  return lines, items, highlights
end

return M
