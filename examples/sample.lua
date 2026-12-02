vim.o.exrc = false

-- Leave the initial buffer usable for files passed to the launcher.
vim.api.nvim_create_autocmd("VimEnter", {
  once = true,
  callback = function()
    if vim.fn.argc() ~= 0 or vim.api.nvim_buf_get_name(0) ~= "" or vim.bo.modified then
      return
    end
    if vim.api.nvim_buf_line_count(0) ~= 1 or vim.api.nvim_get_current_line() ~= "" then
      return
    end
    vim.bo.buftype = "nofile"
    vim.bo.bufhidden = "wipe"
    vim.api.nvim_buf_set_lines(0, 0, -1, false, {
      "SlackBuf sample",
      "",
      ":SlackBuf  Connect and open conversations",
      ":qa        Quit",
    })
    vim.bo.modifiable = false
  end,
})
