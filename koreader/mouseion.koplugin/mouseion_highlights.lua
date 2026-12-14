-- Highlights: the passages the learner marks in an EPUB. This module turns
-- KOReader's annotations into queue events and keeps the snapshot of what
-- Mouseion accepted, per Document digest: each Highlight's key and a hash of
-- the fields sent. It never touches the network.
local Limits = require("mouseion_limits")

local Highlights = {}

Highlights.UPSERT, Highlights.DELETE = "highlight_upsert", "highlight_delete"

--- True for the queue events that go to /koreader/v1/highlights.
function Highlights.isHighlightEvent(event)
    return event.kind == Highlights.UPSERT or event.kind == Highlights.DELETE
end

--- The device's UTC offset at Unix time t as "+hhmm". Specs replace it.
function Highlights.utcOffset(t)
    return os.date("%z", t)
end

--- KOReader's "YYYY-MM-DD HH:MM:SS" (device local time) as RFC 3339 with the
--- device's UTC offset, or nil when it is not that form.
function Highlights.rfc3339(datetime)
    if type(datetime) ~= "string" then
        return nil
    end
    local y, mo, d, h, mi, s = datetime:match("^(%d%d%d%d)-(%d%d)-(%d%d) (%d%d):(%d%d):(%d%d)$")
    if not y then
        return nil
    end
    local t = os.time({ year = tonumber(y), month = tonumber(mo), day = tonumber(d), hour = tonumber(h), min = tonumber(mi), sec = tonumber(s) })
    local offset = t and Highlights.utcOffset(t)
    local sign, oh, om = tostring(offset):match("^([+-])(%d%d)(%d%d)$")
    if not sign then
        return nil
    end
    return string.format("%s-%s-%sT%s:%s:%s%s%s:%s", y, mo, d, h, mi, s, sign, oh, om)
end

--- A stable hash of the fields an upsert sends, as hex: two polynomial hashes
--- over the fields joined by NUL, so a changed field changes it.
function Highlights.hash(event)
    local text = table.concat({
        event.key, event.created_at, event.updated_at, event.pos0, event.pos1, event.text,
        tostring(event.text_edited == true), event.note, event.chapter, event.drawer, event.color,
    }, "\0")
    local a, b = 5381, 7
    for i = 1, #text do
        local byte = text:byte(i)
        a = (a * 33 + byte) % 2147483629
        b = (b * 131 + byte) % 2147483587
    end
    return string.format("%08x%08x", a, b)
end

local clip = Limits.clip

--- value when it is a string, "" otherwise: a field absent from an annotation.
local function asText(value)
    return type(value) == "string" and value or ""
end

--- The upsert event for an annotation, or nil when it is not a Highlight worth
--- sending: a page bookmark (no pos0/pos1 xpointers) or one with no usable key
--- or time. Every bounded field is cut to the server's limit (the title and
--- authors too), so the batch is never refused for length.
local function upsertEvent(annotation, document)
    local key, pos0, pos1 = annotation.datetime, annotation.pos0, annotation.pos1
    if type(key) ~= "string" or key == "" or #key > Limits.HL_KEY then
        return nil
    end
    if type(pos0) ~= "string" or pos0 == "" or type(pos1) ~= "string" or pos1 == "" then
        return nil
    end
    local created = Highlights.rfc3339(key)
    local updated = Highlights.rfc3339(annotation.datetime_updated or key)
    if not created or not updated then
        return nil
    end
    local event = {
        kind = Highlights.UPSERT,
        digest = document.digest,
        title = clip(document.title or "", Limits.TITLE), authors = clip(document.authors or "", Limits.TITLE),
        key = key, created_at = created, updated_at = updated,
        pos0 = clip(pos0, Limits.HL_XPOINTER), pos1 = clip(pos1, Limits.HL_XPOINTER),
        text = clip(asText(annotation.text), Limits.HL_TEXT),
        text_edited = annotation.text_edited == true,
        note = clip(asText(annotation.note), Limits.HL_NOTE),
        chapter = clip(asText(annotation.chapter), Limits.HL_CHAPTER),
        drawer = clip(asText(annotation.drawer), Limits.HL_STYLE),
        color = clip(asText(annotation.color), Limits.HL_STYLE),
    }
    event.hash = Highlights.hash(event)
    return event
end

--- The upsert event of each annotation that is a Highlight, built once, in order.
local function builtEvents(annotations, document)
    local built = {}
    for _, annotation in ipairs(annotations or {}) do
        local event = type(annotation) == "table" and upsertEvent(annotation, document)
        if event then
            table.insert(built, event)
        end
    end
    return built
end

--- The built events that are new or changed: not in the snapshot with that hash,
--- not waiting in the queue in that state, and not a state the server refused.
local function changedEvents(built, snapshot, queued, refused)
    local events = {}
    for _, event in ipairs(built) do
        local waiting = queued[event.digest .. "\0" .. event.key]
        local known = waiting or (snapshot and snapshot[event.key])
        if known ~= event.hash and not (refused and refused[event.key] == event.hash) then
            table.insert(events, event)
        end
    end
    return events
end

--- The delete events for the keys the document no longer has among built.
local function goneEvents(built, document, snapshot, queued)
    local present = {}
    for _, event in ipairs(built) do
        present[event.key] = true
    end
    local candidates = {}
    for key in pairs(snapshot or {}) do
        candidates[key] = true
    end
    local prefix = document.digest .. "\0"
    for composite, state in pairs(queued) do
        if composite:sub(1, #prefix) == prefix and state ~= Highlights.DELETED then
            candidates[composite:sub(#prefix + 1)] = true
        end
    end
    local keys = {}
    for key in pairs(candidates) do
        if not present[key] and queued[prefix .. key] ~= Highlights.DELETED then
            table.insert(keys, key)
        end
    end
    table.sort(keys)
    local events = {}
    for _, key in ipairs(keys) do
        table.insert(events, {
            kind = Highlights.DELETE, digest = document.digest,
            title = clip(document.title or "", Limits.TITLE), authors = clip(document.authors or "", Limits.TITLE), key = key,
        })
    end
    return events
end

--- What queuedKeys holds for a Highlight whose newest waiting event is a delete.
Highlights.DELETED = "deleted"

--- The upsert events for the annotations that are new or changed: Highlights
--- whose key is not in the snapshot of the document, or whose hash differs from
--- the snapshot's (an extend, a shrink, a note edit or a text edit keeps the
--- key). document is {digest, title, authors}; snapshot maps key -> hash for the
--- digest; queued maps "digest\0key" to the hash of the newest event still
--- waiting, so a Highlight is not queued twice for the same state; refused maps
--- key -> hash for the states the server refused, which are not sent again.
function Highlights.newEvents(annotations, document, snapshot, queued, refused)
    return changedEvents(builtEvents(annotations, document), snapshot, queued, refused)
end

--- The delete events for the Highlights Mouseion holds, or has waiting to send,
--- that the document no longer has: keys in the snapshot of the digest or in an
--- upsert waiting in the queue whose annotation is gone. A delete already
--- waiting is not queued twice. Arguments are as for newEvents.
function Highlights.deleteEvents(annotations, document, snapshot, queued)
    return goneEvents(builtEvents(annotations, document), document, snapshot, queued)
end

--- The upserts for the new or changed annotations, then (when withDeletes) the
--- deletes for the ones gone, building each annotation's event once. Arguments
--- are as for newEvents.
function Highlights.reconcile(annotations, document, snapshot, queued, refused, withDeletes)
    local built = builtEvents(annotations, document)
    local events = changedEvents(built, snapshot, queued, refused)
    if withDeletes then
        for _, event in ipairs(goneEvents(built, document, snapshot, queued)) do
            table.insert(events, event)
        end
    end
    return events
end

--- The "digest\0key" -> hash map for the Highlight events waiting in the queue,
--- the newest of a key winning: an upsert's hash, or Highlights.DELETED.
function Highlights.queuedKeys(events)
    local set = {}
    for _, event in ipairs(events) do
        if event.kind == Highlights.UPSERT then
            set[event.digest .. "\0" .. event.key] = event.hash
        elseif event.kind == Highlights.DELETE then
            set[event.digest .. "\0" .. event.key] = Highlights.DELETED
        end
    end
    return set
end

--- The snapshot after the server accepted the events: an upsert records its
--- key and hash, a delete forgets the key. snapshot maps digest -> key -> hash
--- and is changed in place.
function Highlights.accept(snapshot, events)
    for _, event in ipairs(events) do
        if event.kind == Highlights.UPSERT then
            snapshot[event.digest] = snapshot[event.digest] or {}
            snapshot[event.digest][event.key] = event.hash
        elseif event.kind == Highlights.DELETE and snapshot[event.digest] then
            snapshot[event.digest][event.key] = nil
        end
    end
    return snapshot
end

--- Records the state of an upsert the server refused on its own, so an unchanged
--- Highlight is not queued again. refused maps digest -> key -> hash and is
--- changed in place.
function Highlights.refuse(refused, event)
    if event.kind == Highlights.UPSERT then
        refused[event.digest] = refused[event.digest] or {}
        refused[event.digest][event.key] = event.hash
    end
    return refused
end

--- Forgets the refused state of the events the server accepted: the Highlight
--- is held now, so a later return to the refused state must be sent again.
function Highlights.clearRefused(refused, events)
    for _, event in ipairs(events) do
        if refused[event.digest] then
            refused[event.digest][event.key] = nil
        end
    end
    return refused
end

return Highlights
