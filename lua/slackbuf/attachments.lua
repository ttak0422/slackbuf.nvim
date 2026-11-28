local M = { limit = 5 }
local uv = vim.uv
local max_bytes = 25 * 1024 * 1024
local max_staged_bytes = M.limit * max_bytes
local max_staged_files = 32

-- Only a complete label created in this draft can select a staged file.
-- Deleted labels stop selecting it; retaining the bytes permits native Undo.
function M.collect(draft)
  local text = table.concat(draft.lines, "\n")
  if not draft.attachments then
    return text, {}
  end
  local files, seen = {}, {}
  text = text:gsub("%[Attachment %d+: [^%[%]\n]+%]", function(label)
    local file = draft.attachments[label]
    if not file then
      return label
    end
    if not seen[label] then
      files[#files + 1] = file
      seen[label] = true
    end
    return ""
  end)
  return text, files
end

local script = [=[
ObjC.import('AppKit');
function run(args) {
  const board = $.NSPasteboard.generalPasteboard;
  const items = board.pasteboardItems;
  const paths = [];
  for (let i = 0; items && i < items.count && paths.length < 6; i++) {
    const value = items.objectAtIndex(i).stringForType('public.file-url');
    if (!value || !value.length) continue;
    const url = $.NSURL.URLWithString(value);
    if (url && url.isFileURL) paths.push(ObjC.unwrap(url.path));
  }
  if (paths.length) return JSON.stringify(paths);
  let data = board.dataForType('public.png');
  if (!data || !data.length) {
    const tiff = board.dataForType('public.tiff');
    if (!tiff || !tiff.length) return '[]';
    const image = $.NSBitmapImageRep.imageRepWithData(tiff);
    if (!image || !image.pixelsWide || !image.pixelsHigh ||
        image.pixelsWide * image.pixelsHigh > 40000000) throw Error('invalid image');
    data = image.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $.NSDictionary.dictionary);
  }
  if (!data || !data.length || data.length > 25 * 1024 * 1024 ||
      !data.writeToFileAtomically(args[0], true)) throw Error('invalid image');
  return JSON.stringify([args[0]]);
}
]=]

function M.clear(draft)
  if draft and draft.attachment_dir then
    vim.fn.delete(draft.attachment_dir, "rf")
    draft.attachment_dir, draft.attachments, draft.staged_bytes, draft.staged_count = nil, nil, nil, nil
  end
end

function M.paste(draft)
  if vim.fn.has("mac") ~= 1 then
    return false
  end
  local batch = uv.fs_mkdtemp(vim.fn.tempname() .. "-XXXXXX")
  if not batch then
    return nil, "Could not stage clipboard attachments"
  end
  local function fail(message)
    vim.fn.delete(batch, "rf")
    return false, message
  end
  local image = vim.fs.joinpath(batch, "clipboard.png")
  local result = vim
    .system({ "/usr/bin/osascript", "-l", "JavaScript", "-e", script, image }, { text = true })
    :wait(2000)
  if result.code ~= 0 then
    return fail("Could not read an image or file from the clipboard")
  end
  local ok, paths = pcall(vim.json.decode, result.stdout)
  if not ok or type(paths) ~= "table" then
    return fail("Could not read clipboard attachments")
  end
  if #paths == 0 then
    return fail()
  end
  local _, active = M.collect(draft)
  if #paths + #active > M.limit then
    return fail("Attach up to 5 files per message")
  end
  local staged_count, staged_bytes = draft.staged_count or 0, draft.staged_bytes or 0
  if staged_count + #paths > max_staged_files then
    return fail("Attachment undo history is full; send or discard this draft first")
  end
  local staged = {}
  for i, path in ipairs(paths) do
    local info = uv.fs_stat(path)
    if not info or info.type ~= "file" or info.size < 1 or info.size > max_bytes then
      return fail("Only nonempty files up to 25 MiB can be attached")
    end
    staged_bytes = staged_bytes + info.size
    if staged_bytes > max_staged_bytes then
      return fail("Staged attachments exceed 125 MiB; send or discard this draft first")
    end
    local target = vim.fs.joinpath(batch, tostring(i))
    if not uv.fs_copyfile(path, target, { ficlone = true, excl = true }) then
      return fail("Could not copy the clipboard file")
    end
    local name = vim.fs.basename(path):gsub("[%z\1-\31\127]", "_")
    staged[i] = { name = name, path = tostring(i) }
  end
  uv.fs_unlink(image)
  local dir = draft.attachment_dir or uv.fs_mkdtemp(vim.fn.tempname() .. "-XXXXXX")
  if not dir then
    return fail("Could not stage clipboard attachments")
  end
  local dest = vim.fs.joinpath(dir, vim.fs.basename(batch))
  if not uv.fs_rename(batch, dest) then
    if not draft.attachment_dir then
      vim.fn.delete(dir, "rf")
    end
    return fail("Could not stage clipboard attachments")
  end
  draft.attachment_dir = dir
  draft.attachments = draft.attachments or {}
  draft.staged_bytes, draft.staged_count = staged_bytes, staged_count + #staged
  local labels = {}
  for i, file in ipairs(staged) do
    file.path = vim.fs.joinpath(dest, file.path)
    local name = file.name:gsub("%[", "("):gsub("%]", ")")
    local label = ("[Attachment %d: %s]"):format(staged_count + i, name)
    draft.attachments[label] = file
    labels[i] = label
  end
  return labels
end

return M
