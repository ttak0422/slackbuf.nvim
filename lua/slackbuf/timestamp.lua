local M = {}

function M.parts(ts)
  if type(ts) == "string" then
    return ts:match("^(%d+)%.(%d%d%d%d%d%d)$")
  end
end

-- Valid Slack timestamps have six fractional digits. Comparing strings by
-- length and then value preserves microseconds without Lua number rounding.
function M.before(a, b)
  return #a < #b or (#a == #b and a < b)
end

function M.sort_messages(messages)
  table.sort(messages, function(a, b)
    if not M.parts(a.ts) then
      return M.parts(b.ts) ~= nil
    end
    return M.parts(b.ts) ~= nil and M.before(a.ts, b.ts)
  end)
end

return M
