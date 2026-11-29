-- Earlier words from Vocabulary Builder, turned into Lookup events so they reach
-- Mouseion once. Signal only: the review fields (review_count, streak_count,
-- review_time, due_time) are never read.
local Backfill = {}

--- The Vocabulary Builder schema version this reads (plugins/vocabbuilder.koplugin/db.lua).
Backfill.SCHEMA_VERSION = 20240905

--- Limits the server holds Lookups to; longer text is cut, as for a live Lookup.
local WORD_LIMIT, SELECTION_LIMIT, CONTEXT_LIMIT = 256, 1024, 2048

--- text cut to at most limit characters, UTF-8 aware.
local function clip(text, limit)
    local count, pos = 0, 1
    while pos <= #text do
        if count == limit then
            return text:sub(1, pos - 1)
        end
        pos = pos + 1
        while text:byte(pos) and text:byte(pos) >= 128 and text:byte(pos) < 192 do
            pos = pos + 1
        end
        count = count + 1
    end
    return text
end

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
                v.highlight, t.name FROM vocabulary v INNER JOIN title t ON v.title_id = t.id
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
            local ok, settings = pcall(DocSettings.open, DocSettings, file)
            local digest = ok and settings and settings:readSetting("partial_md5_checksum")
            if type(digest) == "string" and digest ~= "" then
                local props = settings:readSetting("doc_props") or {}
                local stem = file:match("([^/]+)%.[^./]+$")
                local book = { digest = digest, title = props.display_title or props.title or stem or "", authors = props.authors or "" }
                for _, name in pairs({ props.display_title, props.title, stem }) do
                    if type(name) == "string" and name ~= "" and not books[name] then
                        books[name] = book
                    end
                end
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
            local word = clip(row.word, WORD_LIMIT)
            local highlight = row.highlight
            table.insert(events, {
                digest = book.digest,
                word = word,
                selection = clip(type(highlight) == "string" and highlight ~= "" and highlight or word, SELECTION_LIMIT),
                context_before = clip(row.before or "", CONTEXT_LIMIT),
                context_after = clip(row.after or "", CONTEXT_LIMIT),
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
