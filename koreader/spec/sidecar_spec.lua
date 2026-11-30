local Support = require("support")

describe("reading a settings file as data", function()
    local Sidecar

    before_each(function()
        Support.install()
        Sidecar = require("mouseion_sidecar")
    end)

    it("parses the tables KOReader writes", function()
        local parsed = assert(Sidecar.parse([=[
-- /books/faust.epub
return {
    ["a"] = { "x", 'y\n\t\\"\'', "\65\x42\u{43}\z
                D", [[long
text]], [==[with ]] inside]==] },
    b = 12, c = -3.5, d = 0x10, e = 1e3, f = true, g = false, h = nil,
    [7] = "seven", [ "k k" ] = { { } };
    --[[ a block
    comment ]] i = "after",
}]=]))

        assert.same({ "x", "y\n\t\\\"'", "ABCD", "long\ntext", "with ]] inside" }, parsed.a)
        assert.equals(12, parsed.b)
        assert.equals(-3.5, parsed.c)
        assert.equals(16, parsed.d)
        assert.equals(1000, parsed.e)
        assert.is_true(parsed.f)
        assert.is_false(parsed.g)
        assert.is_nil(parsed.h)
        assert.equals("seven", parsed[7])
        assert.same({ {} }, parsed["k k"])
        assert.equals("after", parsed.i)
    end)

    it("reads the non-finite numbers KOReader's dump writes with tostring", function()
        local parsed = assert(Sidecar.parse("return { a = nan, b = -nan, c = inf, d = -inf, e = { 1, inf }, text = \"kept\" }"))

        assert.is_true(parsed.a ~= parsed.a)
        assert.is_true(parsed.b ~= parsed.b)
        assert.equals(math.huge, parsed.c)
        assert.equals(-math.huge, parsed.d)
        assert.equals(math.huge, parsed.e[2])
        assert.equals("kept", parsed.text)
    end)

    it("rejects look-alikes of the non-finite numbers", function()
        for _, literal in ipairs({ "nano", "infinity", "inf_x", "nan2", "- inf", "+inf", "NaN", "math.huge", "1/0" }) do
            assert.is_nil(Sidecar.parse("return { a = " .. literal .. " }"), literal)
        end
    end)

    it("reads multi-byte text as written", function()
        local parsed = assert(Sidecar.parse('return { text = "Der berühmte Anfang", u = "\\u{FC}" }'))

        assert.equals("Der berühmte Anfang", parsed.text)
        assert.equals("ü", parsed.u)
    end)

    describe("rejects what is not a table literal, without running it", function()
        local cases = {
            ["a call"] = 'return { a = os.execute("touch /tmp/x") }',
            ["a function call as a value"] = 'return { a = f() }',
            ["a bare name"] = "return { a = somevariable }",
            ["an operator"] = "return { a = 1 + 2 }",
            ["concatenation"] = 'return { a = "x" .. "y" }',
            ["a function"] = "return { a = function() end }",
            ["a statement before the table"] = 'os.execute("x") return {}',
            ["no return"] = "{ a = 1 }",
            ["code after the table"] = 'return {} os.execute("x")',
            ["a computed key"] = 'return { [f()] = 1 }',
            ["an unterminated string"] = 'return { a = "abc }',
            ["an unterminated table"] = 'return { a = 1,',
            ["an unterminated long string"] = "return { a = [[abc }",
            ["an unterminated comment"] = "--[[ never ends\nreturn {}",
            ["a bad escape"] = 'return { a = "\\q" }',
            ["a number with trailing letters"] = "return { a = 12abc }",
            ["a missing separator"] = "return { a = 1 b = 2 }",
            ["a name after true"] = "return { a = truex }",
            ["a nil key"] = "return { [nil] = 1 }",
            ["a string that is not text"] = "",
        }
        for name, text in pairs(cases) do
            it(name, function()
                local parsed, reason = Sidecar.parse(text)

                assert.is_nil(parsed)
                assert.is_string(reason)
            end)
        end

        it("a value that is not a string", function()
            assert.is_nil(Sidecar.parse(nil))
            assert.is_nil(Sidecar.parse(12))
        end)

        it("a table nested deeper than it accepts", function()
            assert.is_nil(Sidecar.parse("return " .. ("{"):rep(Sidecar.MAX_DEPTH + 1) .. ("}"):rep(Sidecar.MAX_DEPTH + 1)))
            assert.is_table(Sidecar.parse("return " .. ("{"):rep(Sidecar.MAX_DEPTH) .. ("}"):rep(Sidecar.MAX_DEPTH)))
        end)

        it("a file larger than it reads", function()
            assert.is_nil(Sidecar.parse("return {}" .. (" "):rep(Sidecar.MAX_BYTES)))
        end)
    end)

    it("never raises on any prefix or mutation of a real file", function()
        local file = assert(io.open("contract/highlights/sidecars/faust.lua", "rb"))
        local text = file:read("*a")
        file:close()
        local junk = { "{", "}", '"', "[[", "]]", "\\", "--", "=", ",", "\0", "\255", "[", "]=" }

        for cut = 1, #text, 7 do
            local ok = pcall(Sidecar.parse, text:sub(1, cut))
            assert.is_true(ok)
            local at = (cut * 31) % #text + 1
            ok = pcall(Sidecar.parse, text:sub(1, at - 1) .. junk[cut % #junk + 1] .. text:sub(at + 1))
            assert.is_true(ok)
        end
    end)

    it("never runs the file it reads", function()
        local ran = false
        _G.mouseion_sidecar_ran = function() ran = true end

        Sidecar.parse("mouseion_sidecar_ran() return {}")
        Sidecar.parse("return { a = mouseion_sidecar_ran() }")

        _G.mouseion_sidecar_ran = nil
        assert.is_false(ran)
    end)

    describe("finding the file of a book", function()
        it("asks DocSettings where it is, for every location setting, and reads it", function()
            local asked
            package.loaded["docsettings"] = { findSidecarFile = function(_, path, no_legacy)
                asked = { path = path, no_legacy = no_legacy }
                return "contract/highlights/sidecars/romeo.lua", "hash"
            end }

            local settings = Sidecar.read("/books/Romeo und Julia.epub")

            assert.equals("fedcba9876543210fedcba9876543210", settings.partial_md5_checksum)
            assert.same({ path = "/books/Romeo und Julia.epub", no_legacy = true }, asked)
        end)

        it("is nil when the book has no settings file", function()
            package.loaded["docsettings"] = { findSidecarFile = function() return nil end }

            assert.is_nil(Sidecar.read("/books/new.epub"))
        end)

        it("is nil when the file is gone, unreadable or not data", function()
            local path
            package.loaded["docsettings"] = { findSidecarFile = function() return path end }

            for _, candidate in ipairs({ "contract/highlights/sidecars/missing.lua", "contract/highlights/sidecars", "contract/highlights/sidecars/not_literal.lua", "contract/highlights/sidecars/truncated.lua" }) do
                path = candidate
                assert.is_nil(Sidecar.read("/books/x.epub"), candidate)
            end
        end)

        it("is nil when DocSettings raises", function()
            package.loaded["docsettings"] = { findSidecarFile = function() error("boom") end }

            assert.is_nil(Sidecar.read("/books/x.epub"))
        end)
    end)
end)

describe("a settings file cut short by a crash", function()
    it("falls back to its .old backup, as KOReader does", function()
        local Support2 = require("support")
        Support2.install()
        local Sidecar = require("mouseion_sidecar")
        local base = os.tmpname()
        local old = assert(io.open(base .. ".old", "w"))
        old:write('return { partial_md5_checksum = "abc" }')
        old:close()
        local cut = assert(io.open(base, "w"))
        cut:write("return { partial_md5_ch")
        cut:close()
        package.loaded["docsettings"] = { findSidecarFile = function() return base end }

        local settings = Sidecar.read("/books/x.epub")

        os.remove(base)
        os.remove(base .. ".old")
        assert.equals("abc", settings.partial_md5_checksum)
    end)
end)
