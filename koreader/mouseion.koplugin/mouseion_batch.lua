-- Builds the batch POST /koreader/v1/lookups takes from queued events: the
-- lookups, and each document they name once with its title and authors.
local Batch = {}

--- The batch for the events, oldest first.
function Batch.build(events)
    local documents, lookups, seen = {}, {}, {}
    for _, event in ipairs(events) do
        if not seen[event.digest] then
            seen[event.digest] = true
            table.insert(documents, { digest = event.digest, title = event.title or "", authors = event.authors or "" })
        end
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

return Batch
