local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/highlights/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("backfilling the Highlights already on the device", function()
    local stubs, plugin
    local SIDECARS = "contract/highlights/sidecars/"
    local FAUST, ROMEO = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"

    --- KOReader remembers these books; sidecars maps a book to its settings file.
    local function remember(hist, sidecars)
        package.loaded["readhistory"] = { hist = hist }
        package.loaded["docsettings"] = { findSidecarFile = function(_, path)
            local name = sidecars[path]
            return name and (SIDECARS .. name) or nil
        end }
    end

    local function history(extra)
        local hist = {
            { file = "/books/faust.epub" }, { file = "/books/Romeo und Julia.epub" }, { file = "/books/notes.pdf" },
        }
        local sidecars = { ["/books/faust.epub"] = "faust.lua", ["/books/Romeo und Julia.epub"] = "romeo.lua", ["/books/notes.pdf"] = "pdf.lua" }
        for path, name in pairs(extra or {}) do
            table.insert(hist, { file = path })
            sidecars[path] = name
        end
        remember(hist, sidecars)
    end

    --- Runs the backfill's scheduled ticks (delay 0) until none is left, one
    --- book per tick; the flush callbacks (a longer delay) stay scheduled.
    local function drainBackfill()
        local ticks = 0
        repeat
            local ran = false
            for i, entry in ipairs(stubs.scheduled) do
                if entry.seconds == 0 then
                    table.remove(stubs.scheduled, i)
                    entry.fn()
                    ran, ticks = true, ticks + 1
                    break
                end
            end
        until not ran
        return ticks
    end

    local function connect()
        stubs.response = { code = 200, body = '{"expected_version":"0.3.0"}' }
        plugin:testConnection()
        drainBackfill()
    end

    local function queued()
        return plugin.queue:peek(100)
    end

    local function install(ui)
        stubs = Support.install()
        local Mouseion = require("main")
        require("mouseion_highlights").utcOffset = function() return "+0100" end
        plugin = setmetatable({ ui = ui or { menu = { registerToMainMenu = function() end } } }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        -- These tests count the Highlights backfill's own ticks; the Book status
        -- first run (its own spec) would add its ticks to the same schedule.
        plugin.settings:saveNumber(plugin:bookStatusBackfillKey(), 1)
    end

    before_each(function()
        package.loaded["datastorage"] = { getSettingsDir = function() return "/settings" end }
        history()
        install()
    end)

    it("queues the EPUB Highlights of the fixture settings files, as the shared fixture says", function()
        connect()

        local Batch = require("mouseion_batch")
        local expected = fixture("backfill")
        assert.same(expected.request, Batch.buildHighlights(queued()))
        assert.equals(3, #queued())
    end)

    it("sends them to /highlights once the queue flushes, and the snapshot then holds them", function()
        local expected = fixture("backfill")
        connect()
        stubs.requests = {}
        stubs.response = { code = expected.status, body = json.encode(expected.answer) }

        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end

        assert.equals(1, #stubs.requests)
        assert.matches("/koreader/v1/highlights$", stubs.requests[1].url)
        assert.equals(0, plugin.queue:count())
        local snapshot = plugin.settings:readTable(plugin:highlightsKey())
        assert.is_string(snapshot[FAUST]["2026-11-01 10:00:00"])
        assert.is_string(snapshot[ROMEO]["2026-10-20 21:00:00"])
    end)

    it("leaves bookmarks and non-EPUB books out", function()
        connect()

        for _, event in ipairs(queued()) do
            assert.not_equals("2026-11-01 10:05:00", event.key, "a bookmark has no xpointers")
        end
        for _, event in ipairs(queued()) do
            assert.not_equals("ffffffffffffffffffffffffffffffff", event.digest, "a PDF's Highlights are not sent")
        end
        assert.equals(3, #queued())
    end)

    it("skips a book whose settings file is missing, unreadable, truncated or not data, and goes on", function()
        history({
            ["/books/missing.epub"] = "missing.lua",
            ["/books/dir.epub"] = "",
            ["/books/code.epub"] = "not_literal.lua",
            ["/books/cut.epub"] = "truncated.lua",
        })

        connect()

        assert.equals(3, #queued())
        assert.equals(0, #stubs.warnings)
        assert.equals(1, plugin.settings:readNumber(plugin:highlightsBackfillKey()))
    end)

    it("does nothing when KOReader has no reading history", function()
        package.loaded["readhistory"] = nil
        package.preload["readhistory"] = function() error("no history") end

        connect()

        package.preload["readhistory"] = nil
        assert.equals(0, #queued())
    end)

    it("is once only for a server and username", function()
        connect()
        assert.equals(3, #queued())
        plugin.queue:remove(3)

        connect()
        plugin:checkForUpdate()

        assert.equals(0, #queued(), "a second connection does not queue them again")
    end)

    it("parses one book per scheduled tick and records the flag only after the last", function()
        stubs.response = { code = 200, body = '{"expected_version":"0.3.0"}' }
        plugin:testConnection()

        assert.equals(0, #queued(), "nothing is parsed on the connection itself")
        assert.is_nil(plugin.settings:readNumber(plugin:highlightsBackfillKey()))
        local ticks = 0
        local counts = {}
        repeat
            local ran = false
            for i, entry in ipairs(stubs.scheduled) do
                if entry.seconds == 0 then
                    table.remove(stubs.scheduled, i)
                    entry.fn()
                    ran, ticks = true, ticks + 1
                    table.insert(counts, #queued())
                    break
                end
            end
        until not ran

        assert.equals(2, ticks, "the two EPUBs in the history, one per tick")
        assert.same({ 2, 3 }, counts)
        assert.equals(1, plugin.settings:readNumber(plugin:highlightsBackfillKey()))
    end)

    it("is not run twice at once", function()
        stubs.response = { code = 200, body = '{"expected_version":"0.3.0"}' }
        plugin:testConnection()
        plugin:checkForUpdate()
        plugin:backfillHighlights()

        assert.equals(2, drainBackfill(), "one run, one tick per book")
        assert.equals(3, #queued())
    end)

    it("is not done by a captive portal's 200", function()
        stubs.response = { code = 200, body = "<html>Sign in</html>" }

        plugin:testConnection()

        assert.equals(0, #queued())
        assert.is_nil(plugin.settings:readNumber(plugin:highlightsBackfillKey()))
    end)

    it("is done again for another server or username", function()
        connect()
        plugin.settings:save("http://elsewhere", "palma-a1b2", "password")
        plugin.queue:remove(3)

        connect()

        assert.equals(3, #queued())
    end)

    it("leaves out a Highlight already in the snapshot or already queued", function()
        connect()
        local Highlights = require("mouseion_highlights")
        plugin.settings:saveTable(plugin:highlightsKey(), Highlights.accept({}, { queued()[1] }))
        plugin.queue:remove(3)
        plugin.settings:saveNumber(plugin:highlightsBackfillKey(), nil)

        connect()

        assert.equals(2, #queued())
        connect()
        assert.equals(2, #queued())
    end)

    it("queues nothing twice when the queue already holds them", function()
        connect()
        plugin.settings:saveNumber(plugin:highlightsBackfillKey(), nil)

        connect()

        assert.equals(3, #queued())
    end)

    it("does not break the Vocabulary Builder backfill or its once-only flag", function()
        connect()

        assert.is_nil(plugin.settings:readNumber(plugin:backfillKey()), "no database: left for a later connection")
        assert.equals(1, plugin.settings:readNumber(plugin:highlightsBackfillKey()))
    end)

    describe("a book opened for the first time", function()
        local function reader(annotations)
            return {
                menu = { registerToMainMenu = function() end },
                document = { file = "/books/faust.epub" },
                doc_settings = { readSetting = function(_, key) if key == "partial_md5_checksum" then return FAUST end end },
                doc_props = { display_title = "Faust", authors = "Johann Wolfgang von Goethe" },
                annotation = { annotations = annotations },
            }
        end

        local function sidecarAnnotations()
            return require("mouseion_sidecar").read("/books/faust.epub").annotations
        end

        it("is reconciled against an empty snapshot, so its existing Highlights are queued", function()
            install(reader(nil))
            plugin.ui.annotation.annotations = sidecarAnnotations()

            plugin:onReaderReady()

            assert.equals(2, #queued(), "its two Highlights; the bookmark is not one")
            assert.equals(FAUST, queued()[1].digest)
        end)

        it("queues them once however often it is opened before they are sent", function()
            install(reader(nil))
            plugin.ui.annotation.annotations = sidecarAnnotations()

            for _ = 1, 2 do
                plugin:onReaderReady()
                    stubs.next_ticks = {}
            end

            assert.equals(2, #queued())
        end)
    end)
end)
