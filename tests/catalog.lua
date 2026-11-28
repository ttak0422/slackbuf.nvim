vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
local catalog = require("slackbuf.catalog")
local render = require("slackbuf.render")

local data = catalog.new()
local dm = { id = "D1", kind = "im", user = "U1", is_open = true }
local closed = { id = "D2", kind = "im", user = "U2", name = "Inactive", is_open = false }
local channel = { id = "C3", kind = "public_channel", name = "general" }
catalog.merge(data, { items = { dm, closed, channel, { id = "C0", kind = "im" } } })
catalog.merge(data, { items = { channel }, names = { U1 = "Avery", U2 = "Inactive" } })
local rows = catalog.rows(data)
assert(#rows == 3 and rows[2].name == "Avery" and dm.name == nil, "name enrichment must not mutate cached records")
local lines, items, _sections, _ranges, selected_row = render.home("Workspace", rows, "Loading…", "D1")
assert(items[selected_row].id == "D1" and lines[selected_row] == "  Avery")
assert(not table.concat(lines, "\n"):find("Inactive", 1, true), "closed DM must stay searchable but not appear on Home")
assert(lines[4] == "Loading…")

catalog.merge(data, { items = { channel } }, true)
rows = catalog.rows(data)
assert(#rows == 1 and rows[1].id == "C3" and not next(data.names), "a complete snapshot replaces stale entries")
local another = catalog.new()
assert(not next(another.items) and not next(another.names), "workspace catalogs must not share state")
print("SlackBuf conversation catalog and home rendering checks passed")
