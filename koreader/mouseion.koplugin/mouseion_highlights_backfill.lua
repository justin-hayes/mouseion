-- Highlights already on the device, turned into upsert events so they reach
-- Mouseion once: the annotations in the settings file of every EPUB KOReader
-- remembers. The files are parsed as data, never executed. Signal only.
local Highlights = require("mouseion_highlights")
local Sidecar = require("mouseion_sidecar")

local HighlightsBackfill = {}

--- The upsert events for one book's settings (a parsed sidecar), or nil when it
--- is not a book with a digest. Bookmarks (no xpointers) are left out.
local function bookEvents(settings, file, snapshot, queued)
    local digest = settings.partial_md5_checksum
    if type(digest) ~= "string" or digest == "" or type(settings.annotations) ~= "table" then
        return nil
    end
    local props = type(settings.doc_props) == "table" and settings.doc_props or {}
    local stem = file:match("([^/]+)%.[^./]+$")
    local document = {
        digest = digest,
        title = type(props.display_title) == "string" and props.display_title or type(props.title) == "string" and props.title or stem or "",
        authors = type(props.authors) == "string" and props.authors or "",
    }
    return Highlights.newEvents(settings.annotations, document, snapshot[digest], queued)
end

--- The upsert events for the Highlights of the EPUBs in KOReader's reading
--- history that the snapshot (digest -> key -> hash) does not hold, and none for
--- a book whose settings file is missing, unreadable, not a table literal, or
--- has no annotations. queued maps "digest\0key" to the hash waiting in the
--- queue (Highlights.queuedKeys). Returns nil when the history cannot be read.
--- Never raises.
function HighlightsBackfill.collect(snapshot, queued)
    local ok, ReadHistory = pcall(require, "readhistory")
    if not ok or type(ReadHistory) ~= "table" then
        return nil
    end
    local events = {}
    local seen = {}
    for _, item in ipairs(ReadHistory.hist or {}) do
        local file = type(item) == "table" and item.file
        if type(file) == "string" and file:lower():match("%.epub$") then
            local read_ok, settings = pcall(Sidecar.read, file)
            if read_ok and type(settings) == "table" then
                local book_ok, book = pcall(bookEvents, settings, file, snapshot or {}, queued or {})
                -- A book listed twice (a copy of the file) is sent once.
                if book_ok and book and not seen[settings.partial_md5_checksum] then
                    seen[settings.partial_md5_checksum] = true
                    for _, event in ipairs(book) do
                        table.insert(events, event)
                    end
                end
            end
        end
    end
    return events
end

return HighlightsBackfill
