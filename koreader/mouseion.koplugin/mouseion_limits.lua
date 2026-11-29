-- The bounds Mouseion holds a Lookup to, and the cut that keeps text within them.
local Limits = {}

Limits.WORD, Limits.SELECTION, Limits.CONTEXT = 256, 1024, 2048
--- A document's title and authors, and its language, in a Page visit batch.
Limits.TITLE, Limits.LANGUAGE = 1024, 64

--- text cut to at most limit characters (UTF-8 aware), so a long selection is
--- shortened instead of refused by the server's bounds.
function Limits.clip(text, limit)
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

return Limits
