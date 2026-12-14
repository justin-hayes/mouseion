-- Earlier words from Vocabulary Builder, turned into Lookup events so they reach
-- Mouseion once. Signal only: the review fields (review_count, streak_count,
-- review_time, due_time) are never read.
local Limits = require("mouseion_limits")

local Backfill = {}

--- The Vocabulary Builder schema version this reads (plugins/vocabbuilder.koplugin/db.lua).
Backfill.SCHEMA_VERSION = 20240905

local clip = Limits.clip

--- The rows of Vocabulary Builder's database at path as { word, title, ... }
--- tables, or nil when the file is missing, unreadable, or not a schema this
--- version understands. Never raises.
function Backfill.readWords(path)
    local ok, rows = pcall(function()
        local SQ3 = require("lua-ljsqlite3/init")
        local conn = SQ3.open(path, "ro")
        local read = function()
            local version = tonumber(conn:rowexec("PRAGMA user_version;"))
            if version ~= Backfill.SCHEMA_VERSION then
                return nil -- older ones are migrated by Vocabulary Builder itself; newer ones are unknown
            end
            local results = conn:exec([[SELECT v.word, v.create_time, v.prev_context, v.next_context,
                v.highlight, t.name FROM vocabulary v LEFT JOIN title t ON v.title_id = t.id
                ORDER BY v.create_time]])
            local out = {}
            for i = 1, results and #results.word or 0 do
                out[i] = {
                    word = results.word[i],
                    created = tonumber(results.create_time[i]),
                    before = results.prev_context[i],
                    after = results.next_context[i],
                    highlight = results.highlight[i],
                    title = results.name[i],
                }
            end
            return out
        end
        local read_ok, result = pcall(read)
        conn:close()
        if not read_ok then
            error(result)
        end
        return result
    end)
    if ok then
        return rows
    end
    return nil
end

--- The book for one reading-history file: { digest, title, authors }, plus the
--- names it can be looked up by, or nil when it is not an EPUB with a digest.
local function readBook(DocSettings, file)
    local ok, settings = pcall(DocSettings.open, DocSettings, file)
    local digest = ok and settings and settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    local props = settings:readSetting("doc_props") or {}
    local stem = file:match("([^/]+)%.[^./]+$")
    local book = { digest = digest, title = props.display_title or props.title or stem or "", authors = props.authors or "" }
    return book, { props.display_title, props.title, stem }
end

--- Adds book under each of its names that is not taken yet.
local function recordBook(books, book, names)
    for _, name in pairs(names) do
        if type(name) == "string" and name ~= "" and not books[name] then
            books[name] = book
        end
    end
end

--- The books KOReader remembers, as { [title] = { digest, title, authors } }.
--- A title is matched by its display title, its title, or its file name without
--- the extension (what KOReader shows for an untitled book).
function Backfill.readBooks()
    local ReadHistory = require("readhistory")
    local DocSettings = require("docsettings")
    local books = {}
    for _, item in ipairs(ReadHistory.hist or {}) do
        local file = item.file
        if type(file) == "string" and file:lower():match("%.epub$") then
            local book, names = readBook(DocSettings, file)
            if book then
                recordBook(books, book, names)
            end
        end
    end
    return books
end

--- Queue events for the words of the database at path whose book is known, and
--- how many words could not be matched to a book. Returns nil, 0 when there is
--- nothing to read.
function Backfill.collect(path)
    local words = Backfill.readWords(path)
    if not words then
        return nil, 0
    end
    local ok, books = pcall(Backfill.readBooks)
    if not ok then
        return nil, 0
    end
    local events, unmapped = {}, 0
    for _, row in ipairs(words) do
        local book = books[row.title or ""]
        if book and row.word and row.word ~= "" and row.created then
            local word = clip(row.word, Limits.WORD)
            local highlight = row.highlight
            table.insert(events, {
                digest = book.digest,
                word = word,
                selection = clip(type(highlight) == "string" and highlight ~= "" and highlight or word, Limits.SELECTION),
                context_before = clip(row.before or "", Limits.CONTEXT),
                context_after = clip(row.after or "", Limits.CONTEXT),
                looked_up_at = row.created,
                title = book.title,
                authors = book.authors,
            })
        else
            unmapped = unmapped + 1
        end
    end
    return events, unmapped
end

return Backfill
