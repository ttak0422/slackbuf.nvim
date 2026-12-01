vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
local dir = vim.fn.tempname()
vim.env.XDG_STATE_HOME = dir
vim.g.slackbuf_poll_interval = 0
local state = require("slackbuf.thread_read_state")
local account = assert(state.account("T1", "U1"))
local dm = { id = "D1", kind = "im", name = "Fixture" }
local seq = 0
local function open()
  local view = require("slackbuf.view").new({
    next = function()
      seq = seq + 1
      return seq
    end,
    send = function()
      return true
    end,
    read_account = function()
      return account
    end,
  })
  view:open(dm, "Fixture")
  return view
end
local root = { ts = "10.000001", text = "root", reply_count = 1, latest_reply = "10.000002" }
local function history(view, item)
  if not view.read_id then
    view:refresh()
  end
  view:event(view.read_id, "history", { messages = { vim.deepcopy(item) } })
end
local function badge(view)
  for i, line in ipairs(vim.api.nvim_buf_get_lines(view.buf, 0, -1, false)) do
    if line:find("↳ 1 reply", 1, true) then
      return line:find("● Unread", 1, true) ~= nil, i
    end
  end
  error("Expected reply row")
end
local function enter(view)
  local _, row = badge(view)
  vim.api.nvim_win_set_cursor(0, { row, 0 })
  view:thread()
  assert(view.read_id)
end
local a = open()
history(a, root)
assert(not badge(a), "unknown baseline must not invent unread")
enter(a)
a:event(a.read_id, "thread", {
  messages = { root, { ts = "10.000002", thread_ts = root.ts, text = "old reply" } },
  cursor = "",
})
a:back()
assert(not badge(a))
a:close()
local b = open()
local newer = vim.tbl_extend("force", root, { latest_reply = "10.000003" })
history(b, newer)
assert(badge(b), "same reply count with newer timestamp uses saved position")
assert(not state.unread(state.account("T1", "U2"), "D1", newer))
assert(not state.unread(state.account("T2", "U1"), "D1", newer))
assert(not state.unread(account, "D2", newer))
history(b, vim.tbl_extend("force", newer, { unread_count = 0 }))
assert(not badge(b), "explicit server zero wins over local position")

local poll = require("slackbuf.poll")
local function delta(item)
  b.poll_pending = { [root.ts] = item }
  poll.apply(b)
end
delta(newer)
assert(badge(b), "explicit zero to missing must repaint if a local position is known")
delta(vim.tbl_extend("force", root, { latest_reply = "10.000002" }))
assert(not badge(b), "latest-reply-only changes must repaint even with unchanged reply count")
history(b, vim.tbl_extend("force", root, { unread_count = 1 }))
assert(badge(b), "positive server count wins even when local position is current")

history(b, newer)
enter(b)
b:event(b.read_id, "thread", {
  messages = { newer, { ts = "10.000002", thread_ts = root.ts } },
  cursor = "next-page",
})
assert(b.read_id and state.unread(account, "D1", newer), "partial fetch must not advance the baseline")
b:event(b.read_id, "thread", {
  messages = { { ts = "10.000003", thread_ts = root.ts, text = "new reply" } },
  cursor = "",
})
b:back()
assert(not badge(b), "opening and loading the new reply clears the fallback")
state.record(account, "D1", root.ts, { { ts = "10.000002", thread_ts = root.ts } })
assert(not state.unread(account, "D1", newer), "an older response must not regress the baseline")

local path = vim.fs.joinpath(account, "D1", root.ts)
assert(vim.fn.getfperm(path) == "rw-------")
assert(vim.fn.readfile(path)[1] == "10.000003", "only the exact timestamp is written")
assert(vim.fn.writefile({ "corrupt" }, path) == 0)
assert(not state.unread(account, "D1", newer), "corrupt state is unknown")
b:close()
vim.fn.delete(dir, "rf")
