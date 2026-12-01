vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
local catalog = require("slackbuf.catalog")
local render = require("slackbuf.render")

local data = catalog.new()
local dm = { id = "D1", kind = "im", user = "U1", is_open = true, has_unread = true }
local closed = { id = "D2", kind = "im", user = "U2", name = "Inactive", is_open = false }
local channel = { id = "C3", kind = "public_channel", name = "general", has_unread = true }
catalog.merge(data, { items = { dm, closed, channel, { id = "C0", kind = "im" } } })
catalog.merge(data, { items = { channel }, names = { U1 = "Avery", U2 = "Inactive" } })
local rows = catalog.rows(data)
assert(#rows == 3 and rows[2].name == "Avery" and dm.name == nil, "name enrichment must not mutate cached records")
local lines, items, _sections, _ranges, selected_row = render.home("Workspace", rows, "Loading…", "D1")
assert(items[selected_row].id == "D1" and lines[selected_row] == "  ● @Avery")
assert(table.concat(lines, "\n"):find("@Inactive", 1, true), "the activity-filtered catalog can include closed DMs")
assert(lines[4] == "Loading…")
assert(table.concat(lines, "\n"):find("● #general", 1, true))
assert(render.label(rows[2]) == "@Avery", "conversation heading should not use the unread catalog label")

local history = render.rows({ messages = {} }, rows[2], "Workspace")
assert(history[1] == "Workspace / @Avery · DM")
local thread =
  render.rows({ root = "1.0", messages = { { ts = "1.0", user = "U1", text = "root" } } }, rows[2], "Workspace")
assert(thread[1]:find("Workspace / @Avery › Thread from Avery", 1, true))
assert(render.label({ kind = "im", user = "USLACK" }) == "@Slack")
assert(render.label({ kind = "im", name = "@Avery" }) == "@Avery")

for _, conversation in ipairs({ channel, rows[2] }) do
  local rendered = render.rows(
    {
      messages = {
        { ts = "1.000001", reply_count = 6, unread_count = 2 },
        { ts = "1.000002", reply_count = 2, unread_count = 0 },
        { ts = "1.000003", reply_count = 3 },
        { ts = "1.000004", thread_ts = "1.000001", reply_count = 4, unread_count = 2 },
      },
    },
    conversation,
    "Workspace",
    nil,

    function(root)
      return root == "1.000001"
    end
  )
  local text = table.concat(rendered, "\n")
  assert(text:find("↳ 6 replies (Draft)  ● Unread", 1, true))
  local _, markers = text:gsub("● Unread", "")
  assert(markers == 1, "only a root with explicit unread evidence may show the indicator")
end

catalog.merge(data, { items = { channel } }, true)
rows = catalog.rows(data)
assert(#rows == 1 and rows[1].id == "C3" and not next(data.names), "a complete snapshot replaces stale entries")
local another = catalog.new()
assert(not next(another.items) and not next(another.names), "workspace catalogs must not share state")
print("SlackBuf conversation catalog and home rendering checks passed")
