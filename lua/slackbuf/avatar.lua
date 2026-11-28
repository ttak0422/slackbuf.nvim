local M = {}
local cache = {}
local palettes = {
  { rgb = { "#ffe9df", "#f9b49e", "#eb856b", "#c95640" }, cterm = { 224, 216, 209, 167 } },
  { rgb = { "#e8f4fd", "#aacfe7", "#6299bb", "#3c6687" }, cterm = { 195, 153, 74, 67 } },
  { rgb = { "#e6f6e6", "#b0d8ad", "#73ad80", "#4a7855" }, cterm = { 194, 151, 72, 65 } },
  { rgb = { "#f2e8fa", "#cdb8e6", "#aa8dce", "#745ca1" }, cterm = { 225, 182, 140, 97 } },
  { rgb = { "#e4e6e9", "#b9bec7", "#858c98", "#535762" }, cterm = { 254, 250, 245, 240 } },
}

function M.highlights()
  for palette, shades in ipairs(palettes) do
    for top, fg in ipairs(shades.rgb) do
      for bottom, bg in ipairs(shades.rgb) do
        vim.api.nvim_set_hl(0, ("SlackBufPixel%d_%d_%d"):format(palette, top, bottom), {
          fg = fg,
          bg = bg,
          ctermfg = shades.cterm[top],
          ctermbg = shades.cterm[bottom],
          default = true,
        })
      end
    end
  end
  vim.api.nvim_set_hl(0, "SlackBufHelpKey", { bold = true, default = true })
  vim.api.nvim_set_hl(0, "SlackBufAuthor", { link = "Identifier", default = true })
  vim.api.nvim_set_hl(0, "SlackBufTime", { link = "Comment", default = true })
  vim.api.nvim_set_hl(0, "SlackBufInlineCode", { link = "@markup.raw", default = true })
  vim.api.nvim_set_hl(0, "SlackBufLink", { link = "Underlined", default = true })
end

local function blend(hex, background)
  local a = tonumber(hex:sub(7, 8), 16)
  local result = {}
  for i = 1, 3 do
    local shift = 256 ^ (3 - i)
    local src = tonumber(hex:sub(i * 2 - 1, i * 2), 16)
    local bg = math.floor(background / shift) % 256
    result[i] = math.floor((src * a + bg * (255 - a) + 127) / 255)
  end
  local function cube(x)
    return math.floor(x / 51 + 0.5)
  end
  return ("#%02x%02x%02x"):format(unpack(result)), 16 + cube(result[1]) * 36 + cube(result[2]) * 6 + cube(result[3])
end

function M.valid(face)
  if type(face) ~= "table" or #face ~= 16 then
    return false
  end
  for _, pixel in ipairs(face) do
    if type(pixel) ~= "string" or #pixel ~= 8 or pixel:find("[^0-9a-f]") then
      return false
    end
  end
  return true
end

function M.photo(face)
  local block = vim.fn.strdisplaywidth("▀") == 1 and "▀" or " "
  local normal = vim.api.nvim_get_hl(0, { name = "Normal", link = false })
  local background = normal.bg or (vim.o.background == "light" and 0xffffff or 0x000000)
  local rows = { {}, {} }
  local defined = {}
  for y = 1, 2 do
    for x = 1, 4 do
      local fg, ctermfg = blend(face[(y * 2 - 2) * 4 + x], background)
      local bg, ctermbg = blend(face[(y * 2 - 1) * 4 + x], background)
      local group = "SlackBufPhoto_" .. fg:sub(2) .. "_" .. bg:sub(2)
      if not defined[group] then
        vim.api.nvim_set_hl(0, group, { fg = fg, bg = bg, ctermfg = ctermfg, ctermbg = ctermbg, default = true })
        defined[group] = true
      end
      rows[y][x] = { block, group }
    end
  end
  return rows
end

function M.rows(id, bot)
  local block = vim.fn.strdisplaywidth("▀") == 1 and "▀" or " "
  local hash = 0
  for i = 1, #id do
    hash = (hash * 31 + id:byte(i)) % 65521
  end
  local palette = bot and 5 or hash % 4 + 1
  local variant = math.floor(hash / 4) % 4
  local key = palette .. ":" .. variant .. ":" .. block
  if cache[key] then
    return cache[key]
  end
  local matrix = {
    { 1, 1, 1, 1 },
    { 2, variant % 2 == 0 and 2 or 3, variant % 2 == 0 and 3 or 2, 2 },
    { 2, 3, variant < 2 and 3 or 2, 2 },
    { 3, 4, 4, 3 },
  }
  local rows = { {}, {} }
  for i = 1, 2 do
    for col = 1, 4 do
      local top, bottom = matrix[i * 2 - 1][col], matrix[i * 2][col]
      rows[i][col] = { block, ("SlackBufPixel%d_%d_%d"):format(palette, top, bottom) }
    end
  end
  cache[key] = rows
  return rows
end

return M
