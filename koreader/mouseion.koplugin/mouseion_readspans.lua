-- Read spans: the stretches of a document the learner's screen showed. A span
-- opens when the screen shows new text, runs while it is shown, and closes when
-- the screen changes, the device sleeps or the document closes. The open span
-- lives in memory; only a closed span becomes an event in the persisted queue.
local Limits = require("mouseion_limits")

local ReadSpans = {}
ReadSpans.__index = ReadSpans

ReadSpans.KIND = "read_span"
--- A span shorter than this was not reading, and one longer is capped: two
--- minutes is the most a screen is held to have been read.
ReadSpans.MIN_DURATION, ReadSpans.MAX_DURATION = 1, 120

--- Whether an event is a Read span (kind "read_span").
function ReadSpans.isEvent(event)
    return type(event) == "table" and event.kind == ReadSpans.KIND
end

--- The digest, title and authors of the open document when it is one Mouseion
--- takes Read spans for: an EPUB (crengine) document with a partial MD5 digest.
--- nil otherwise.
local function documentInfo(ui)
    local file = ui.document and ui.document.file
    if type(file) ~= "string" or not file:lower():match("%.epub$") then
        return nil
    end
    local digest = ui.doc_settings and ui.doc_settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    local props = ui.doc_props or {}
    return {
        digest = digest,
        title = Limits.clip(props.display_title or props.title or "", Limits.TITLE),
        authors = Limits.clip(props.authors or "", Limits.TITLE),
    }
end

--- The start and end xpointers of the whole screen, or nil when crengine
--- cannot say (there is no text on the screen, or it is not a crengine
--- document). Word grabbing is off, so the ends are the screen's own edges.
local function screen(ui)
    local binding = ui.document and ui.document._document
    local dimen = ui.dimen
    if not binding or type(binding.getTextFromPositions) ~= "function" or not dimen then
        return nil
    end
    local ok, range = pcall(binding.getTextFromPositions, binding, 0, 0, dimen.w, dimen.h,
        false, false, false, false)
    if not ok or type(range) ~= "table" then
        return nil
    end
    local start_xpointer, end_xpointer = range.pos0, range.pos1
    if type(start_xpointer) ~= "string" or type(end_xpointer) ~= "string" then
        return nil
    end
    return start_xpointer, end_xpointer
end

--- Whether value is a crengine xpointer Mouseion accepts: a well-formed text
--- within the bound that begins with a DocFragment step and has its brackets
--- balanced after it.
local function xpointer(value)
    if type(value) ~= "string" or #value > Limits.XPOINTER or not Limits.wellFormed(value)
        or value:find("%z") then
        return false
    end
    local prefix = "/body/DocFragment["
    if value:sub(1, #prefix) ~= prefix then
        return false
    end
    local digits, rest = value:sub(#prefix + 1):match("^(%d+)%](.*)$")
    if not digits or #digits > 9 or tonumber(digits) == 0 then
        return false
    end
    if rest == "" then
        return true
    end
    if rest:sub(1, 1) ~= "/" then
        return false
    end
    local depth = 0
    for i = 1, #rest do
        local c = rest:sub(i, i)
        if c == "[" then
            depth = depth + 1
        elseif c == "]" then
            depth = depth - 1
            if depth < 0 then
                return false
            end
        end
    end
    return depth == 0
end

--- Whether a Read span would pass Mouseion's validation: a digest, bounded
--- xpointers, a positive start and a whole duration within the bounds. A value
--- outside this would refuse the whole batch, so it is dropped here instead.
--- The start's distance from the server's clock cannot be checked here; a span
--- received too far in the future is refused by the server.
function ReadSpans.valid(event)
    if type(event) ~= "table" or type(event.digest) ~= "string" or #event.digest > Limits.DIGEST
        or not event.digest:match("^[%w_]+$") then
        return false
    end
    if not xpointer(event.start_xpointer) or not xpointer(event.end_xpointer) then
        return false
    end
    local start = event.start
    if type(start) ~= "number" or start <= 0 or start ~= math.floor(start) then
        return false
    end
    local duration = event.duration
    return type(duration) == "number" and duration >= ReadSpans.MIN_DURATION
        and duration <= ReadSpans.MAX_DURATION and duration == math.floor(duration)
end

--- A recorder for one reader. now returns the clock in Unix seconds.
function ReadSpans:new(ui, now)
    return setmetatable({ ui = ui, now = now or os.time }, self)
end

local function open(self, info, start_xpointer, end_xpointer)
    self.current = {
        digest = info.digest, title = info.title, authors = info.authors,
        start = self.now(),
        start_xpointer = start_xpointer, end_xpointer = end_xpointer,
    }
end

--- Closes the open span and returns its event, or nil when none is open or the
--- span was too short or malformed to send. The duration excludes nothing that
--- was not already closed: suspend and document close end the span.
function ReadSpans:close()
    local current = self.current
    self.current = nil
    if not current then
        return nil
    end
    local duration = math.floor(self.now() - current.start)
    if duration > ReadSpans.MAX_DURATION then
        duration = ReadSpans.MAX_DURATION
    end
    local event = {
        kind = ReadSpans.KIND,
        digest = current.digest,
        title = current.title,
        authors = current.authors,
        start_xpointer = current.start_xpointer,
        end_xpointer = current.end_xpointer,
        start = current.start,
        duration = duration,
    }
    if duration < ReadSpans.MIN_DURATION or not ReadSpans.valid(event) then
        return nil
    end
    return event
end

--- The screen changed. Returns the span that just ended, if one is worth
--- sending, and opens one for the new screen. A redraw that shows the same start
--- and end only extends the open span, so a redraw returns nil.
function ReadSpans:pageChanged()
    local info = documentInfo(self.ui)
    local start_xpointer, end_xpointer
    if info then
        start_xpointer, end_xpointer = screen(self.ui)
    end
    local current = self.current
    if current and info and current.digest == info.digest
        and current.start_xpointer == start_xpointer and current.end_xpointer == end_xpointer then
        return nil
    end
    local ended = self:close()
    if not info or not start_xpointer then
        return ended
    end
    open(self, info, start_xpointer, end_xpointer)
    return ended
end

--- The device is going to sleep: the open span ends here, so the time asleep is
--- never counted as reading.
function ReadSpans:suspend()
    return self:close()
end

--- The device woke up: a span starts again for the screen that is showing.
function ReadSpans:resume()
    if self.current then
        return
    end
    local info = documentInfo(self.ui)
    if not info then
        return
    end
    local start_xpointer, end_xpointer = screen(self.ui)
    if start_xpointer then
        open(self, info, start_xpointer, end_xpointer)
    end
end

--- The document is closing: the open span ends here.
function ReadSpans:documentClosed()
    return self:close()
end

return ReadSpans
