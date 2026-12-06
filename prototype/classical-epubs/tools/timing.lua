-- PROTOTYPE timing probe (#3384): open, render, late page turns, ToC jumps,
-- a late selection (Highlight) and a word lookup position, on crengine with
-- KOReader's own cache settings. Run once cold (empty cr3cache), once warm.
io.stdout:setvbuf("line")
require("setupkoenv")
G_defaults = require("luadefaults"):open()
local DataStorage = require("datastorage")
G_reader_settings = require("luasettings"):open(DataStorage:getDataDir().."/settings.reader.lua")
local Device = require("device")
require("document/canvascontext"):init(Device)
local DocumentRegistry = require("document/documentregistry")
local Blitbuffer = require("ffi/blitbuffer")
local Geom = require("ui/geometry")
local time = require("ui/time")

local function ms(t0) return string.format("%.0f ms", time.to_ms(time.since(t0))) end

local file = os.getenv("FILE")
local label = os.getenv("LABEL") or ""
local t0 = time.now()
local doc = DocumentRegistry:openDocument(file)
local t_open = time.now()
doc:setFontFace(doc.default_font)
doc:setFontSize(Device.screen:scaleBySize(22))
doc:loadDocument()
print("T", label, "load", ms(t_open))
local t_r = time.now()
doc:render()
print("T", label, "render (pagination)", ms(t_r))
print("T", label, "open total", ms(t0))
local pages = doc:getPageCount()
print("T", label, "pages", pages)

local W, H = Device.screen:getWidth(), Device.screen:getHeight()
local bb = Blitbuffer.new(W, H, Blitbuffer.TYPE_BB8)
local rect = Geom:new{x = 0, y = 0, w = W, h = H}
local function draw(p)
  local t = time.now()
  doc:drawCurrentViewByPage(bb, 0, 0, rect, p)
  return time.to_ms(time.since(t))
end
print("T", label, "first page draw", string.format("%.0f ms", draw(1)))
local turns = {}
local start = pages - 60
local t_turns = time.now()
for p = start, start + 19 do turns[#turns + 1] = draw(p) end
table.sort(turns)
print("T", label, "20 late page turns: median", string.format("%.0f ms", turns[10]), "max", string.format("%.0f ms", turns[20]), "total", ms(t_turns))

local t_toc = time.now()
local toc = doc:getToc()
print("T", label, "getToc", #toc, "entries", ms(t_toc))
-- Jump to ToC entries late in the Book.
local jumps = {}
for i = #toc - 40, #toc - 1, 8 do
  local e = toc[i]
  local t = time.now()
  local p = doc:getPageFromXPointer(e.xpointer)
  doc:gotoXPointer(e.xpointer)
  doc:drawCurrentView(bb, 0, 0, rect)
  jumps[#jumps + 1] = string.format("%s->p%d %.0fms", e.title, p, time.to_ms(time.since(t)))
end
print("T", label, "ToC jumps", table.concat(jumps, "; "))
-- A jump from the end back to the start and forward again.
local t_far = time.now(); doc:gotoXPointer(toc[3].xpointer); doc:drawCurrentView(bb, 0, 0, rect)
doc:gotoXPointer(toc[#toc - 1].xpointer); doc:drawCurrentView(bb, 0, 0, rect)
print("T", label, "far ToC jump pair", ms(t_far))

-- Highlight: select a span late in the Book (text between two xpointers).
local t_h = time.now()
doc:gotoPage(pages - 30)
local xp = doc:getXPointer()
local pos0 = doc:getWordFromPosition({x = 200, y = 400}, true)
local pos1 = doc:getWordFromPosition({x = 700, y = 800}, true)
if pos0 and pos1 and pos0.pos0 and pos1.pos1 then
  local txt = doc:getTextFromXPointers(pos0.pos0, pos1.pos1)
  print("T", label, "late selection", ms(t_h), "chars", txt and #txt or -1)
else
  print("T", label, "late selection: no word at position", xp)
end
local t_w = time.now()
local w = doc:getWordFromPosition({x = 500, y = 600}, true)
print("T", label, "late word lookup position", ms(t_w), w and w.word or "nil")
print("T", label, "progress xpointer", xp)
doc:close()
local mem = io.open("/proc/self/status"):read("*a"):match("VmHWM:%s*(%d+)")
print("T", label, "peak RSS", math.floor(tonumber(mem) / 1024), "MiB")
os.exit(0)
