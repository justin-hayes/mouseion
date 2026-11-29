-- Page visits from KOReader's statistics database, read past a rowid cursor.
-- The database is only ever opened read-only, and the statistics plugin is never
-- called. Signal only: the visits go to Mouseion and change nothing here.
local Limits = require("mouseion_limits")

local Statistics = {}

--- The statistics schema version this reads (plugins/statistics.koplugin/main.lua).
Statistics.SCHEMA_VERSION = 20221111

--- The bounds the server holds a visit to (domain.PageVisit): rows outside them
--- are skipped here so one bad row never gets a batch refused.
Statistics.MAX_DURATION, Statistics.MAX_PAGES = 86400, 1000000

local clip = Limits.clip

--- Whether s is well-formed UTF-8 (each lead byte followed by its continuation
--- bytes), which Mouseion requires of text.
local function wellFormed(s)
    local i, n = 1, #s
    while i <= n do
        local c = s:byte(i)
        local extra = (c < 0x80 and 0) or (c >= 0xC2 and c <= 0xDF and 1) or (c >= 0xE0 and c <= 0xEF and 2) or (c >= 0xF0 and c <= 0xF4 and 3)
        if not extra then
            return false
        end
        for j = i + 1, i + extra do
            local b = s:byte(j)
            if not b or b < 0x80 or b > 0xBF then
                return false
            end
        end
        i = i + extra + 1
    end
    return true
end

--- The text without NUL bytes, which Mouseion cannot store, cut to limit; nil
--- when it is not well-formed UTF-8, which Mouseion would refuse.
local function text(value, limit)
    if value == nil then
        return ""
    end
    if type(value) ~= "string" or not wellFormed(value) then
        return nil
    end
    return clip((value:gsub("%z", "")), limit)
end

--- Runs fn with the database at path open read-only. Returns its result, or nil
--- when the file is missing, unreadable, or not the schema this understands.
--- Never raises.
local function withDatabase(path, fn)
    local ok, result = pcall(function()
        local SQ3 = require("lua-ljsqlite3/init")
        local conn = SQ3.open(path, "ro")
        local read = function()
            if tonumber(conn:rowexec("PRAGMA user_version;")) ~= Statistics.SCHEMA_VERSION then
                return nil -- older ones are migrated by KOReader itself; newer ones are unknown
            end
            return fn(conn)
        end
        local read_ok, value = pcall(read)
        conn:close()
        if not read_ok then
            error(value)
        end
        return value
    end)
    if ok then
        return result
    end
    return nil
end

--- The highest rowid of the visits, 0 when there are none; nil when the database
--- cannot be read. Never raises.
function Statistics.highestRowid(path)
    return withDatabase(path, function(conn)
        return tonumber(conn:rowexec("SELECT COALESCE(MAX(rowid), 0) FROM page_stat_data;")) or 0
    end)
end

--- Whether the row at the cursor ({ rowid, digest, page, start }) is still the
--- row Mouseion settled: false when it is gone or a different row now has that
--- rowid (the learner reset the statistics and SQLite reused it); nil when the
--- database cannot be read. Never raises.
function Statistics.cursorIntact(path, cursor)
    return withDatabase(path, function(conn)
        local results = conn:exec(string.format([[SELECT b.md5, p.page, p.start_time
            FROM page_stat_data p JOIN book b ON b.id = p.id_book WHERE p.rowid = %d]], math.floor(cursor.rowid)))
        if not results or #results.page == 0 then
            return false
        end
        local digest = type(results.md5[1]) == "string" and results.md5[1] or ""
        return digest == cursor.digest and tonumber(results.page[1]) == cursor.page
            and tonumber(results.start_time[1]) == cursor.start
    end)
end

--- The digests of the books KOReader's reading history remembers, as two sets:
--- the EPUBs, and the other documents. Never raises; empty sets when the history
--- cannot be read.
function Statistics.readHistory()
    local epub, other = {}, {}
    pcall(function()
        local ReadHistory = require("readhistory")
        local DocSettings = require("docsettings")
        for _, item in ipairs(ReadHistory.hist or {}) do
            local file = item.file
            if type(file) == "string" then
                local ok, settings = pcall(DocSettings.open, DocSettings, file)
                local digest = ok and settings and settings:readSetting("partial_md5_checksum")
                if type(digest) == "string" and digest ~= "" then
                    if file:lower():match("%.epub$") then
                        epub[digest] = true
                    else
                        other[digest] = true
                    end
                end
            end
        end
    end)
    return epub, other
end

--- Whether the visit row would pass the server's validation.
local function valid(visit)
    return visit.digest:match("^[%w_]+$") ~= nil and #visit.digest <= 64
        and visit.total_pages and visit.total_pages >= 1 and visit.total_pages <= Statistics.MAX_PAGES
        and visit.page and visit.page >= 1 and visit.page <= visit.total_pages
        and visit.duration and visit.duration >= 1 and visit.duration <= Statistics.MAX_DURATION
        and visit.start and visit.start > 0
end

--- The visits after rowid `after`, at most `limit` rows, as
--- { visits, last, skipped, scanned } or nil when the database cannot be read.
--- `last` is the cursor of the last row scanned ({ rowid, digest, page, start }),
--- nil when there were none: the cursor moves past skipped rows too. `skipped`
--- counts the rows left out: { no_md5, not_epub, invalid }. A visit is
--- { digest, title, authors, language, pages, page, total_pages, start, duration }.
--- Rows of a document absent from the reading history are kept. `history` is an
--- optional table that caches the reading history across calls.
function Statistics.read(path, after, limit, history)
    local rows = withDatabase(path, function(conn)
        local results = conn:exec(string.format([[SELECT p.rowid AS rid, b.md5, b.title, b.authors, b.language, b.pages,
            p.page, p.start_time, p.duration, p.total_pages
            FROM page_stat_data p JOIN book b ON b.id = p.id_book
            WHERE p.rowid > %d ORDER BY p.rowid LIMIT %d]], math.floor(after), math.floor(limit)))
        local out = {}
        for i = 1, results and #results.rid or 0 do
            out[i] = {
                rowid = tonumber(results.rid[i]), md5 = results.md5[i], title = results.title[i], authors = results.authors[i],
                language = results.language[i], pages = tonumber(results.pages[i]), page = tonumber(results.page[i]),
                start = tonumber(results.start_time[i]), duration = tonumber(results.duration[i]),
                total_pages = tonumber(results.total_pages[i]),
            }
        end
        return out
    end)
    if not rows then
        return nil
    end
    local result = { visits = {}, skipped = { no_md5 = 0, not_epub = 0, invalid = 0 }, scanned = #rows }
    if #rows == 0 then
        return result
    end
    history = history or {}
    if not history.epub then
        history.epub, history.other = Statistics.readHistory()
    end
    local epub, other = history.epub, history.other
    for _, row in ipairs(rows) do
        local digest = type(row.md5) == "string" and row.md5 or ""
        result.last = { rowid = row.rowid, digest = digest, page = row.page, start = row.start }
        if digest == "" then
            result.skipped.no_md5 = result.skipped.no_md5 + 1
        elseif other[digest] and not epub[digest] then
            result.skipped.not_epub = result.skipped.not_epub + 1
        else
            local visit = {
                digest = digest, title = text(row.title, Limits.TITLE), authors = text(row.authors, Limits.TITLE),
                language = text(row.language, Limits.LANGUAGE), pages = row.pages and row.pages >= 0 and row.pages <= Statistics.MAX_PAGES and row.pages or 0,
                page = row.page, total_pages = row.total_pages, start = row.start, duration = row.duration,
                cursor = result.last,
            }
            if visit.title and visit.authors and visit.language and valid(visit) then
                table.insert(result.visits, visit)
            else
                result.skipped.invalid = result.skipped.invalid + 1
            end
        end
    end
    return result
end

return Statistics
