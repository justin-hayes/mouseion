-- Builds the batch POST /koreader/v1/lookups takes from queued events: the
-- lookups, and each document they name once with its title and authors.
local Batch = {}

--- Adds the document an event names once, with the title and authors it sent.
local function collectDocument(documents, seen, event)
    if not seen[event.digest] then
        seen[event.digest] = true
        table.insert(documents, { digest = event.digest, title = event.title or "", authors = event.authors or "" })
    end
end

--- The batch for the events, oldest first.
function Batch.build(events)
    local documents, lookups, seen = {}, {}, {}
    for _, event in ipairs(events) do
        collectDocument(documents, seen, event)
        table.insert(lookups, {
            digest = event.digest,
            word = event.word,
            selection = event.selection or "",
            context_before = event.context_before or "",
            context_after = event.context_after or "",
            looked_up_at = event.looked_up_at,
        })
    end
    return { documents = documents, lookups = lookups }
end

--- The batch POST /koreader/v1/page-visits takes from statistics visits: the
--- visits, and each document they name once per title and authors, as KOReader's
--- statistics keep them. A visit carries its document's fields.
function Batch.buildPageVisits(visits)
    local documents, sent, seen = {}, {}, {}
    for _, visit in ipairs(visits) do
        local key = visit.digest .. "\0" .. visit.title .. "\0" .. visit.authors
        if not seen[key] then
            seen[key] = true
            table.insert(documents, {
                digest = visit.digest, title = visit.title, authors = visit.authors,
                language = visit.language, pages = visit.pages,
            })
        end
        table.insert(sent, {
            digest = visit.digest, page = visit.page, total_pages = visit.total_pages,
            start = visit.start, duration = visit.duration,
        })
    end
    return { documents = documents, visits = sent }
end

--- The batch POST /koreader/v1/read-spans takes from queued Read span events:
--- the spans, oldest first, and each document they name once with its title and
--- authors.
function Batch.buildReadSpans(events)
    local documents, spans, seen = {}, {}, {}
    for _, event in ipairs(events) do
        collectDocument(documents, seen, event)
        table.insert(spans, {
            digest = event.digest,
            start_xpointer = event.start_xpointer,
            end_xpointer = event.end_xpointer,
            start = event.start,
            duration = event.duration,
        })
    end
    return { documents = documents, spans = spans }
end

--- The batch POST /koreader/v1/book-statuses takes from queued Book status
--- events: the statuses, oldest first, and each document they name once with
--- its title and authors.
function Batch.buildBookStatuses(events)
    local documents, statuses, seen = {}, {}, {}
    for _, event in ipairs(events) do
        collectDocument(documents, seen, event)
        table.insert(statuses, {
            digest = event.digest,
            status = event.status,
            status_date = event.status_date,
            observed_at = event.observed_at,
            backfill = event.backfill == true,
        })
    end
    return { documents = documents, statuses = statuses }
end

--- The batch POST /koreader/v1/highlights takes from queued Highlight events,
--- oldest first: the upserts and deletes in queue order, and each document they
--- name once with its title and authors. An empty list is left out, so the
--- JSON never holds an ambiguous empty table.
function Batch.buildHighlights(events)
    local documents, upserts, deletes, seen = {}, {}, {}, {}
    -- The server applies a batch's upserts, then its deletes. A delete followed
    -- by an upsert of the same key would then lose the Highlight, so the delete
    -- is dropped: the upsert replaces it just the same.
    local lastUpsert = {}
    for index, event in ipairs(events) do
        if event.kind ~= "highlight_delete" then
            lastUpsert[event.digest .. "\0" .. event.key] = index
        end
    end
    for index, event in ipairs(events) do
        local superseded = event.kind == "highlight_delete"
            and (lastUpsert[event.digest .. "\0" .. event.key] or 0) > index
        if not superseded then
            collectDocument(documents, seen, event)
            if event.kind == "highlight_delete" then
                table.insert(deletes, { digest = event.digest, key = event.key })
            else
                table.insert(upserts, {
                    digest = event.digest, key = event.key,
                    created_at = event.created_at, updated_at = event.updated_at,
                    pos0 = event.pos0, pos1 = event.pos1,
                    text = event.text, text_edited = event.text_edited == true,
                    note = event.note or "", chapter = event.chapter or "",
                    drawer = event.drawer or "", color = event.color or "",
                })
            end
        end
    end
    local batch = { documents = documents }
    if #upserts > 0 then
        batch.upserts = upserts
    end
    if #deletes > 0 then
        batch.deletes = deletes
    end
    return batch
end

return Batch
