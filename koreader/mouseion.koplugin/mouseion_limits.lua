-- The bounds Mouseion holds a Lookup to, and the cut that keeps text within them.
local Limits = {}

Limits.WORD, Limits.SELECTION, Limits.CONTEXT = 256, 1024, 2048
--- A document's title and authors, and its language, in a Page visit batch.
Limits.TITLE, Limits.LANGUAGE = 1024, 64
--- A Highlight's key, its xpointers, its text and note, its chapter, and its
--- drawer and colour.
Limits.HL_KEY, Limits.HL_XPOINTER, Limits.HL_TEXT, Limits.HL_NOTE = 64, 2048, 16384, 16384
Limits.HL_CHAPTER, Limits.HL_STYLE = 1024, 32
--- A Document digest and a Read span's xpointers.
Limits.DIGEST, Limits.XPOINTER = 64, 4096

--- The number of continuation bytes a valid UTF-8 lead byte c takes, or nil
--- when c cannot lead a character.
local function continuationCount(c)
    if c < 0x80 then
        return 0
    end
    if c >= 0xC2 and c <= 0xDF then
        return 1
    end
    if c >= 0xE0 and c <= 0xEF then
        return 2
    end
    if c >= 0xF0 and c <= 0xF4 then
        return 3
    end
    return nil
end

--- Whether the continuation bytes that follow the lead byte at i are all well
--- formed.
local function continuationsWellFormed(s, i, extra)
    for j = i + 1, i + extra do
        local b = s:byte(j)
        if not b or b < 0x80 or b > 0xBF then
            return false
        end
    end
    return true
end

--- Whether s is well-formed UTF-8 (each lead byte followed by its continuation
--- bytes), which Mouseion requires of text.
function Limits.wellFormed(s)
    local i, n = 1, #s
    while i <= n do
        local extra = continuationCount(s:byte(i))
        if not extra or not continuationsWellFormed(s, i, extra) then
            return false
        end
        i = i + extra + 1
    end
    return true
end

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
