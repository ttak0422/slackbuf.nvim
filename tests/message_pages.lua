vim.opt.rtp:prepend(vim.env.SLACKBUF_TEST_RTP or vim.fn.getcwd())
local pages = require("slackbuf.message_pages")

local function message(ts, fields)
  return vim.tbl_extend("force", { ts = ts }, fields or {})
end

local function assert_order(screen, ...)
  local times = vim.tbl_map(function(item)
    return item.ts
  end, screen.messages)
  assert(vim.deep_equal(times, { ... }), vim.inspect(times))
end

local root = message("9.000001", { reply_count = 3, latest_reply = "10.000002" })
local early, late = message("9.000002"), message("10.000002")
local thread = { root = root.ts, messages = {} }
pages.begin(thread, false)
assert(pages.accept(thread, "thread", { messages = { late, root }, cursor = "page2" }, false))
assert_order(thread, root.ts, late.ts)
assert(thread.cursor == "page2" and thread.thread_cursors.page2)
assert(pages.accept(thread, "thread", { messages = { early, late, root } }, true))
assert(thread.cursor == "ts:" .. late.ts)
assert_order(thread, root.ts, early.ts, late.ts)
assert(not pages.accept(thread, "thread", { messages = { late } }, true))
assert(thread.cursor == "" and thread.status == "Some replies are unavailable · R to retry")

pages.begin(thread, false)
assert(not thread.thread_cursors.page2, "refresh must discard previous cursor guards")
thread.status = nil
assert(pages.accept(thread, "thread", { messages = { root, early }, cursor = "repeat" }, false))
assert(not pages.accept(thread, "thread", { messages = { late }, cursor = "repeat" }, true))
assert(thread.status == "Slack repeated a reply cursor · R to retry")

local completed = { root = root.ts, messages = {} }
pages.begin(completed, false)
local middle = message("10.000001")
assert(not pages.accept(completed, "thread", { messages = { middle, late, root, early } }, false))
assert(completed.cursor == "" and completed.status == nil)
assert_order(completed, root.ts, early.ts, middle.ts, late.ts)

local history = { messages = {}, poll_watermark = "99.000000" }
assert(not pages.accept(history, "history", { messages = { late, middle }, cursor = "older" }, false))
assert(history.cursor == "older" and history.poll_watermark == nil)
assert_order(history, middle.ts, late.ts)
history.poll_watermark = late.ts
assert(not pages.accept(history, "history", { messages = { middle, early, root } }, true))
assert_order(history, root.ts, early.ts, middle.ts, late.ts)
assert(history.poll_watermark == late.ts)
local echoed = message("11.000000", { text = "local echo", literal = true })
local synced = message(echoed.ts, { text = "server copy" })
local outgoing = { messages = { late, echoed } }
pages.accept(outgoing, "history", { messages = { late } }, false)
assert_order(outgoing, late.ts, echoed.ts)
assert(outgoing.messages[2] == echoed, "a stale refresh must not hide the confirmed echo")
pages.accept(outgoing, "history", { messages = { synced, late } }, false)
assert_order(outgoing, late.ts, synced.ts)
assert(vim.deep_equal(outgoing.messages[2], synced), "a synchronized post replaces its local echo")
outgoing.messages[2] = echoed
pages.accept(outgoing, "history", { messages = { synced } }, true)
assert_order(outgoing, late.ts, synced.ts)
assert(vim.deep_equal(outgoing.messages[2], synced), "a later page also replaces a matching echo")
print("SlackBuf message page merge and continuation checks passed")
