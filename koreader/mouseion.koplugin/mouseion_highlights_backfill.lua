-- Highlights already on the device, turned into upsert events so they reach
-- Mouseion once: the annotations in the settings file of every EPUB KOReader
-- remembers. The files are parsed as data, never executed. Signal only.
local Highlights = require("mouseion_highlights")
local Sidecar = require("mouseion_sidecar")

local HighlightsBackfill = {}

--- The upsert events for one book's settings (a parsed sidecar), or nil when it
--- is not a book with a digest. Bookmarks (no xpointers) are left out.
local function bookEvents(settings, file, snapshot, queued, refused)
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
    return Highlights.newEvents(settings.annotations, document, snapshot[digest], queued, (refused or {})[digest])
end

--- KOReader's reading history, as {file, time} for each EPUB: time is the Unix
--- seconds of the Book's last open, or nil when an entry carries none, and is
--- what dates a Book KOReader has not written a status for. Returns nil when
--- the history cannot be read. Reading the list parses nothing.
function HighlightsBackfill.history()
    local ok, ReadHistory = pcall(require, "readhistory")
    if not ok or type(ReadHistory) ~= "table" then
        return nil
    end
    local entries = {}
    for _, item in ipairs(ReadHistory.hist or {}) do
        if type(item) == "table" and type(item.file) == "string" and item.file:lower():match("%.epub$") then
            table.insert(entries, {
                file = item.file,
                time = type(item.time) == "number" and item.time or nil,
            })
        end
    end
    return entries
end

--- The EPUB files in KOReader's reading history, or nil when the history cannot
--- be read. Reading the list parses nothing.
function HighlightsBackfill.books()
    local entries = HighlightsBackfill.history()
    if not entries then
        return nil
    end
    local files = {}
    for _, entry in ipairs(entries) do
        table.insert(files, entry.file)
    end
    return files
end

--- The Unix time of the Book's last open in KOReader's reading history, or nil
--- when the history cannot be read, does not list the file, or carries no time.
--- Reading the list parses nothing.
function HighlightsBackfill.lastOpen(file)
    local entries = HighlightsBackfill.history()
    if not entries then
        return nil
    end
    for _, entry in ipairs(entries) do
        if entry.file == file then
            return entry.time
        end
    end
    return nil
end

--- The upsert events for one book's Highlights that the snapshot (digest -> key
--- -> hash) does not hold, or none when its settings file is missing,
--- unreadable, not a table literal, or has no annotations. queued maps
--- "digest\0key" to the hash waiting in the queue (Highlights.queuedKeys); seen
--- (digest -> true) is updated, so a book listed twice (a copy of the file) is
--- sent once. refused is the digest -> key -> hash map of refused states. Never
--- raises.
function HighlightsBackfill.bookHighlights(file, snapshot, queued, seen, refused)
    local read_ok, settings = pcall(Sidecar.read, file)
    if not read_ok or type(settings) ~= "table" then
        return {}
    end
    local book_ok, book = pcall(bookEvents, settings, file, snapshot or {}, queued or {}, refused)
    if not book_ok or not book or seen[settings.partial_md5_checksum] then
        return {}
    end
    seen[settings.partial_md5_checksum] = true
    return book
end

--- The upsert events for every book in the reading history at once. Returns nil
--- when the history cannot be read. Never raises. The plugin itself goes one
--- book at a time (books and bookHighlights) so the reader stays responsive.
function HighlightsBackfill.collect(snapshot, queued, refused)
    local files = HighlightsBackfill.books()
    if not files then
        return nil
    end
    local events, seen = {}, {}
    for _, file in ipairs(files) do
        for _, event in ipairs(HighlightsBackfill.bookHighlights(file, snapshot, queued, seen, refused)) do
            table.insert(events, event)
        end
    end
    return events
end

return HighlightsBackfill
