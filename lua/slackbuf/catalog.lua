local M = {}
local label = require("slackbuf.render").label

function M.new()
  return { items = {}, names = {} }
end

function M.merge(data, payload, replace)
  if replace then
    data.items, data.names = {}, {}
  end
  for id, name in pairs(type(payload.names) == "table" and payload.names or {}) do
    if type(name) == "string" then
      data.names[id] = name
    end
  end
  for _, item in ipairs(type(payload.items) == "table" and payload.items or {}) do
    if type(item) == "table" and type(item.id) == "string" then
      local id = item.id
      if
        (data.people and item.kind == "person" and id:match("^[UW][A-Z0-9]+$"))
        or (not data.people and item.kind == "im" and id:match("^D[A-Z0-9]+$"))
        or (not data.people and item.kind == "public_channel" and id:match("^C[A-Z0-9]+$"))
        or (not data.people and item.kind == "private_channel" and id:match("^[CG][A-Z0-9]+$"))
      then
        data.items[id] = item
      end
    end
  end
end

function M.rows(data)
  local rows = {}
  for _, item in pairs(data.items) do
    local name = item.kind == "im" and data.names[item.user] or nil
    rows[#rows + 1] = name and vim.tbl_extend("force", item, { name = name }) or item
  end
  table.sort(rows, function(a, b)
    local first, second = label(a):lower(), label(b):lower()
    if first == second then
      return a.id < b.id
    end
    return first < second
  end)
  return rows
end

return M
