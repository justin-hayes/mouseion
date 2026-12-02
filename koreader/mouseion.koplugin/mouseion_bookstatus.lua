-- Book status: the status KOReader keeps for a book in its sidecar summary
-- ("reading", "abandoned" for On hold, or "complete" for finished), with the
-- date it last changed. Marking a status is not broadcast, so the plugin reads
-- the summary at its triggers and this module turns it into a queue event.
-- Nothing here touches the network.
local HighlightsBackfill = require("mouseion_highlights_backfill")
local Limits = require("mouseion_limits")
local Sidecar = require("mouseion_sidecar")

local BookStatus = {}

BookStatus.KIND = "book_status"

--- The statuses KOReader keeps in a document's summary.
BookStatus.STATUSES = { reading = true, abandoned = true, complete = true }

--- The last observed time Mouseion takes, the end of the year 9999: the
--- server refuses a report any later.
BookStatus.MAX_OBSERVED = 253402300799

--- Whether an event is a Book status (kind "book_status").
function BookStatus.isEvent(event)
    return type(event) == "table" and event.kind == BookStatus.KIND
end

--- Whether value is a calendar date written YYYY-MM-DD and naming a real day.
local function date(value)
    if type(value) ~= "string" then
        return false
    end
    local year, month, day = value:match("^(%d%d%d%d)%-(%d%d)%-(%d%d)$")
    if not year then
        return false
    end
    year, month, day = tonumber(year), tonumber(month), tonumber(day)
    if month < 1 or month > 12 or day < 1 then
        return false
    end
    local days = { 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31 }
    local leap = year % 4 == 0 and (year % 100 ~= 0 or year % 400 == 0)
    return day <= (month == 2 and leap and 29 or days[month])
end

--- Whether a Book status event would pass Mouseion's validation: a digest, a
--- status KOReader keeps, a calendar status date and a positive observed time
--- within the year bound. A value outside this would refuse the whole batch, so
--- it is dropped here instead. The observed time's distance from the server's
--- clock cannot be checked here; a status received too far in the future is
--- refused by the server.
function BookStatus.valid(event)
    if type(event) ~= "table" or type(event.digest) ~= "string" or #event.digest > Limits.DIGEST
        or not event.digest:match("^[%w_]+$") then
        return false
    end
    if not BookStatus.STATUSES[event.status] or not date(event.status_date) then
        return false
    end
    local observed = event.observed_at
    return type(observed) == "number" and observed >= 1 and observed <= BookStatus.MAX_OBSERVED
        and observed == math.floor(observed)
end

--- The local calendar date (YYYY-MM-DD) of a Book's last open, from the Unix
--- seconds KOReader's reading history carries, or nil when there is none. It
--- dates a Book whose summary holds no status.
function BookStatus.openedDate(time)
    if type(time) ~= "number" then
        return nil
    end
    return os.date("%Y-%m-%d", time)
end

--- The event for a document whose summary holds its status, or nil when the
--- summary is not one Mouseion takes. document is {digest, title, authors} and
--- summary is KOReader's {status, modified}, or nil when it holds none;
--- observed_at is when it was seen; opened_date is the local YYYY-MM-DD of the
--- Book's last open, which dates a summary with no status as Reading, as
--- KOReader's own Book list shows it.
function BookStatus.event(document, summary, observed_at, opened_date)
    if type(document) ~= "table" or (summary ~= nil and type(summary) ~= "table") then
        return nil
    end
    summary = summary or {}
    local status, status_date = summary.status, summary.modified
    if status == nil or status == "" then
        status, status_date = "reading", opened_date
    end
    local event = {
        kind = BookStatus.KIND,
        digest = document.digest,
        title = Limits.clip(type(document.title) == "string" and document.title or "", Limits.TITLE),
        authors = Limits.clip(type(document.authors) == "string" and document.authors or "", Limits.TITLE),
        status = status,
        status_date = status_date,
        observed_at = observed_at,
        backfill = false,
    }
    if not BookStatus.valid(event) then
        return nil
    end
    return event
end

--- What a status event says, for the cache: its status and the date it last
--- changed.
function BookStatus.state(event)
    return event.status .. "\0" .. event.status_date
end

--- Whether the status is one the cache does not already hold for its digest.
function BookStatus.changed(snapshot, event)
    return snapshot[event.digest] ~= BookStatus.state(event)
end

--- The cache after the events were queued: digest -> the state each records.
function BookStatus.remember(snapshot, events)
    for _, event in ipairs(events) do
        snapshot[event.digest] = BookStatus.state(event)
    end
    return snapshot
end

--- The document a parsed sidecar describes, as event takes it.
local function sidecarDocument(settings, file)
    local props = type(settings.doc_props) == "table" and settings.doc_props or {}
    local stem = file:match("([^/]+)%.[^./]+$")
    return {
        digest = settings.partial_md5_checksum,
        title = type(props.display_title) == "string" and props.display_title
            or type(props.title) == "string" and props.title or stem or "",
        authors = type(props.authors) == "string" and props.authors or "",
    }
end

--- The status event for one book's settings file (a sidecar), or nil when the
--- file is missing, unreadable, not a book with a digest or holds a status
--- Mouseion does not take. A summary with no status is Reading, dated by
--- opened_date. Never raises.
function BookStatus.sidecarEvent(file, observed_at, opened_date)
    local read_ok, settings = pcall(Sidecar.read, file)
    if not read_ok or type(settings) ~= "table" then
        return nil
    end
    local digest = settings.partial_md5_checksum
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    return BookStatus.event(sidecarDocument(settings, file), settings.summary, observed_at, opened_date)
end

--- The status events for every EPUB in KOReader's reading history whose summary
--- the snapshot (digest -> state) does not hold, or nil when the history cannot
--- be read. The file browser writes a status without opening the book, so the
--- sweep reads each sidecar instead. A Book whose summary holds no status is
--- Reading, dated by its last open in the history. skip_digest is the open
--- document's: its caller reads the live settings, and its sidecar may lag
--- until KOReader flushes it, so the sweep leaves it out rather than report the
--- stale one. A book whose sidecar is missing, unreadable or holds a status
--- Mouseion does not take is skipped, and a book listed twice is reported once.
--- Never raises.
function BookStatus.sweep(snapshot, observed_at, skip_digest)
    local entries = HighlightsBackfill.history()
    if not entries then
        return nil
    end
    local events, seen = {}, {}
    for _, entry in ipairs(entries) do
        local event = BookStatus.sidecarEvent(entry.file, observed_at, BookStatus.openedDate(entry.time))
        if event and event.digest ~= skip_digest and not seen[event.digest] then
            seen[event.digest] = true
            if BookStatus.changed(snapshot or {}, event) then
                table.insert(events, event)
            end
        end
    end
    return events
end

return BookStatus
