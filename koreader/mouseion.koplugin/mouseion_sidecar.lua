-- Reads a book's KOReader settings file (its sidecar, metadata.epub.lua) as
-- data. The file is a Lua table literal, but it is never executed: it is parsed
-- here, and anything that is not a literal (a call, an operator, a name other
-- than true, false and nil) makes the whole file unreadable.
local Sidecar = {}

--- The largest file read, and the deepest table nesting accepted.
Sidecar.MAX_BYTES = 16 * 1024 * 1024
Sidecar.MAX_DEPTH = 32

local ESCAPES = { n = "\n", t = "\t", r = "\r", a = "\a", b = "\b", f = "\f", v = "\v", ["\\"] = "\\", ['"'] = '"', ["'"] = "'", ["\n"] = "\n" }

--- The UTF-8 bytes of code point n.
local function utf8char(n)
    if n < 0x80 then
        return string.char(n)
    elseif n < 0x800 then
        return string.char(0xC0 + math.floor(n / 0x40), 0x80 + n % 0x40)
    elseif n < 0x10000 then
        return string.char(0xE0 + math.floor(n / 0x1000), 0x80 + math.floor(n / 0x40) % 0x40, 0x80 + n % 0x40)
    end
    return string.char(0xF0 + math.floor(n / 0x40000), 0x80 + math.floor(n / 0x1000) % 0x40, 0x80 + math.floor(n / 0x40) % 0x40, 0x80 + n % 0x40)
end

--- Parses text, a Lua chunk of the form `return { ... }`, to a table; nil and a
--- reason when it is anything else. Never raises.
function Sidecar.parse(text)
    if type(text) ~= "string" or #text > Sidecar.MAX_BYTES then
        return nil, "unreadable"
    end
    local pos = 1

    local function fail(reason)
        error({ reason = reason }, 0)
    end

    --- The position after whitespace and comments.
    local function skip()
        while true do
            pos = text:match("^%s*()", pos)
            if text:sub(pos, pos + 1) ~= "--" then
                return
            end
            local level = text:match("^%-%-%[(=*)%[", pos)
            if level then
                local _, close = text:find("]" .. level .. "]", pos, true)
                if not close then
                    fail("unterminated comment")
                end
                pos = close + 1
            else
                pos = text:match("^[^\n]*()", pos)
            end
        end
    end

    local function longString()
        local level, start = text:match("^%[(=*)%[()", pos)
        if not level then
            return nil
        end
        if text:sub(start, start) == "\n" then
            start = start + 1
        end
        local close, after = text:find("]" .. level .. "]", start, true)
        if not close then
            fail("unterminated string")
        end
        pos = after + 1
        return text:sub(start, close - 1)
    end

    local function quoted()
        local quote = text:sub(pos, pos)
        pos = pos + 1
        local parts = {}
        while true do
            local chunk, stop = text:match("^([^\\\n" .. quote .. "]*)()", pos)
            table.insert(parts, chunk)
            pos = stop
            local c = text:sub(pos, pos)
            if c == quote then
                pos = pos + 1
                return table.concat(parts)
            elseif c ~= "\\" then
                fail("unterminated string")
            end
            local e = text:sub(pos + 1, pos + 1)
            if ESCAPES[e] then
                table.insert(parts, ESCAPES[e])
                pos = pos + 2
            elseif e == "x" then
                local hex = text:match("^%x%x", pos + 2)
                if not hex then
                    fail("bad escape")
                end
                table.insert(parts, string.char(tonumber(hex, 16)))
                pos = pos + 4
            elseif e == "z" then
                pos = text:match("^%s*()", pos + 2)
            elseif e == "u" then
                local hex, after = text:match("^{(%x+)}()", pos + 2)
                local n = hex and tonumber(hex, 16)
                if not n or n > 0x10FFFF then
                    fail("bad escape")
                end
                table.insert(parts, utf8char(n))
                pos = after
            elseif e:match("%d") then
                local digits = text:match("^%d%d?%d?", pos + 1)
                local n = tonumber(digits)
                if n > 255 then
                    fail("bad escape")
                end
                table.insert(parts, string.char(n))
                pos = pos + 1 + #digits
            else
                fail("bad escape")
            end
        end
    end

    local function number()
        local sign = 1
        local negative = text:match("^%-%s*()", pos)
        if negative then
            sign = -1
            pos = negative
        end
        local literal = text:match("^0[xX]%x+", pos) or text:match("^%d+%.?%d*[eE][+-]?%d+", pos)
            or text:match("^%.%d+[eE][+-]?%d+", pos) or text:match("^%d+%.?%d*", pos) or text:match("^%.%d+", pos)
        local n = literal and tonumber(literal)
        if not n then
            fail("bad number")
        end
        pos = pos + #literal
        if text:match("^[%w_]", pos) then
            fail("bad number")
        end
        return sign * n
    end

    --- A bare nan or inf, with an optional sign, to its number.
    local function nonFinite()
        local sign, word = text:match("^(%-?)(%a+)", pos)
        pos = pos + #sign + #word
        if word == "nan" then
            return 0 / 0
        end
        return sign == "-" and -math.huge or math.huge
    end

    --- The value of the keyword word (true, false or nil).
    local function literal(word)
        pos = pos + #word
        if text:match("^[%w_]", pos) then
            fail("unexpected name")
        end
        if word == "true" then
            return true
        elseif word == "false" then
            return false
        end
        return nil
    end

    local value

    local function tableValue(depth)
        if depth > Sidecar.MAX_DEPTH then
            fail("too deep")
        end
        pos = pos + 1 -- {
        local result, index = {}, 1
        while true do
            skip()
            local c = text:sub(pos, pos)
            if c == "}" then
                pos = pos + 1
                return result
            elseif c == "" then
                fail("unterminated table")
            end
            local name = text:match("^([%a_][%w_]*)%s*=[^=]", pos)
            if c == "[" and not text:match("^%[=*%[", pos) then
                pos = pos + 1
                skip()
                local key = value(depth + 1)
                skip()
                if text:sub(pos, pos) ~= "]" then
                    fail("bad key")
                end
                pos = pos + 1
                skip()
                if text:sub(pos, pos) ~= "=" then
                    fail("bad key")
                end
                pos = pos + 1
                skip()
                if key == nil or key ~= key then
                    fail("bad key")
                end
                result[key] = value(depth + 1)
            elseif name then
                pos = text:match("^[%a_][%w_]*%s*=()", pos)
                skip()
                result[name] = value(depth + 1)
            else
                result[index] = value(depth + 1)
                index = index + 1
            end
            skip()
            local separator = text:sub(pos, pos)
            if separator == "," or separator == ";" then
                pos = pos + 1
            elseif separator ~= "}" then
                fail("expected , or }")
            end
        end
    end

    function value(depth)
        skip()
        local c = text:sub(pos, pos)
        if c == "{" then
            return tableValue(depth)
        elseif c == '"' or c == "'" then
            return quoted()
        elseif c == "[" then
            local s = longString()
            if not s then
                fail("unexpected [")
            end
            return s
        elseif text:match("^%-?nan%f[^%w_]", pos) or text:match("^%-?inf%f[^%w_]", pos) then
            -- KOReader's dump.lua writes numbers with tostring, so a non-finite
            -- one is nan, -nan, inf or -inf (bare words). Only those forms.
            return nonFinite()
        elseif c:match("[%d%.%-]") then
            return number()
        end
        local word = text:match("^[%a_][%w_]*", pos)
        if word == "true" or word == "false" or word == "nil" then
            return literal(word)
        end
        fail("not a literal")
    end

    local ok, result = pcall(function()
        skip()
        if text:match("^return[^%w_]", pos) == nil then
            fail("not a table literal")
        end
        pos = pos + 6
        skip()
        if text:sub(pos, pos) ~= "{" then
            fail("not a table literal")
        end
        local parsed = tableValue(1)
        skip()
        if text:sub(pos, pos) == ";" then
            pos = pos + 1
            skip()
        end
        if pos <= #text then
            fail("trailing text")
        end
        return parsed
    end)
    if ok then
        return result
    end
    return nil, type(result) == "table" and result.reason or "unreadable"
end

--- The sidecar file of the book at path, or nil. It asks KOReader's DocSettings
--- only where the file would be, so every location setting (beside the book, in
--- the docsettings folder, by content hash) is found without reading it.
function Sidecar.find(path)
    local DocSettings = require("docsettings")
    local ok, file = pcall(DocSettings.findSidecarFile, DocSettings, path, true)
    if ok and type(file) == "string" and file ~= "" then
        return file
    end
    return nil
end

--- The settings of the book at path as a table, parsed as data; nil when it has
--- no sidecar file or the file cannot be read or is not a table literal.
function Sidecar.read(path)
    local file = Sidecar.find(path)
    if not file then
        return nil
    end
    -- KOReader keeps the previous write as .old and falls back to it when the
    -- file was cut short, so this does too.
    for _, candidate in ipairs({ file, file .. ".old" }) do
        local handle = io.open(candidate, "rb")
        if handle then
            local text = handle:read(Sidecar.MAX_BYTES + 1)
            handle:close()
            local parsed = Sidecar.parse(text)
            if parsed then
                return parsed
            end
        end
    end
    return nil
end

return Sidecar
