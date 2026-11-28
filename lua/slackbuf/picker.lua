local M = {}

-- Telescope is optional; the caller keeps a vim.ui.select fallback.
function M.open(title, rows, label, done)
  local ok, pickers = pcall(require, "telescope.pickers")
  if not ok then
    return
  end
  local finders = require("telescope.finders")
  local actions = require("telescope.actions")
  local state = require("telescope.actions.state")
  local conf = require("telescope.config").values
  local live, prompt = true, nil
  local function finish(item)
    if not live then
      return
    end
    live = false
    done(item)
  end
  local entries = {}
  local function finder(items)
    local current, results = {}, {}
    for _, item in ipairs(items) do
      local name = label(item)
      local entry = entries[item.id] or {}
      entry.value, entry.display, entry.ordinal = item, name, name
      current[item.id] = entry
      results[#results + 1] = entry
    end
    entries = current
    return finders.new_table({
      results = results,
      entry_maker = function(entry)
        return entry
      end,
    })
  end
  local picker = pickers.new({}, {
    prompt_title = title,
    results_title = "Loading conversations…",
    finder = finder(rows),
    sorter = conf.generic_sorter({}),
    previewer = false,
    selection_strategy = "follow",
    cache_picker = false,
    attach_mappings = function(buf)
      prompt = buf
      vim.api.nvim_create_autocmd("BufWipeout", {
        buffer = buf,
        once = true,
        callback = function()
          finish(nil)
        end,
      })
      actions.select_default:replace(function()
        local entry = state.get_selected_entry()
        if not live or not entry or not entry.value or entries[entry.value.id] ~= entry then
          return
        end
        live = false
        actions.close(buf)
        done(entry.value)
      end)
      return true
    end,
  })
  picker:find()
  return {
    close = function()
      if not live then
        return
      end
      live = false
      if prompt and vim.api.nvim_buf_is_valid(prompt) then
        actions.close(prompt)
      end
    end,
    update = function(items, status)
      if not live or not prompt or not vim.api.nvim_buf_is_loaded(prompt) then
        return
      end
      picker.results_title = status
      if picker.results_border then
        picker.results_border:change_title(status)
      end
      picker:refresh(finder(items), { reset_prompt = false })
    end,
  }
end

return M
