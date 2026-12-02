local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/book_statuses/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("backfilling the Book statuses already on the device", function()
    local stubs, plugin, clock
    local SIDECARS = "contract/book_statuses/sidecars/"
    local FAUST, WOYZECK = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
    local EGMONT = "00112233445566778899aabbccddeeff"
    --- Noon, so the local calendar date is the same in every time zone.
    local OPENED = os.time({ year = 2026, month = 9, day = 16, hour = 12 })

    --- KOReader remembers these books, each last opened at OPENED unless its
    --- extra entry says otherwise; sidecars maps a book to its settings file.
    local function remember(files, sidecars)
        package.loaded["readhistory"] = { hist = files }
        package.loaded["docsettings"] = { findSidecarFile = function(_, path)
            local name = sidecars[path]
            return name and (SIDECARS .. name) or nil
        end }
    end

    local function history(extra)
        local files = {
            { file = "/books/faust.epub", time = OPENED },
            { file = "/books/woyzeck.epub", time = OPENED },
            { file = "/books/notes.pdf", time = OPENED },
        }
        local sidecars = {
            ["/books/faust.epub"] = "faust.lua",
            ["/books/woyzeck.epub"] = "woyzeck.lua",
            ["/books/notes.pdf"] = "faust.lua",
        }
        for path, entry in pairs(extra or {}) do
            local name, time = entry, OPENED
            if type(entry) == "table" then
                name, time = entry.name, entry.time
            end
            table.insert(files, { file = path, time = time })
            sidecars[path] = name
        end
        remember(files, sidecars)
    end

    --- Starts a plugin, as a fresh install or a restart does; the stubs keep the
    --- settings and queue files between instances.
    local function start(ui)
        local Mouseion = require("main")
        plugin = setmetatable(
            { ui = ui or { menu = { registerToMainMenu = function() end } } },
            { __index = Mouseion })
        plugin:init()
        plugin.now = function() return clock end
    end

    --- A plugin in the file browser: no document is open unless given one.
    local function install(ui)
        stubs = Support.install()
        clock = 1790000000
        start(ui)
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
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
        stubs.response = { code = 200, body = '{"expected_version":"0.6.0"}' }
        plugin:testConnection()
        drainBackfill()
    end

    local function queued()
        return plugin.queue:peek(100)
    end

    local function byDigest()
        local events = {}
        for _, event in ipairs(queued()) do
            events[event.digest] = event
        end
        return events
    end

    before_each(function()
        history()
        install()
    end)

    describe("the first run", function()
        it("queues every EPUB's current status as a backfill", function()
            connect()

            local events = byDigest()
            assert.equals(2, #queued(), "the two EPUBs in the history; a PDF has no status")
            assert.same("complete", events[FAUST].status)
            assert.same("2026-09-20", events[FAUST].status_date)
            assert.same("reading", events[WOYZECK].status)
            assert.same("2026-09-18", events[WOYZECK].status_date)
            assert.is_true(events[FAUST].backfill)
            assert.is_true(events[WOYZECK].backfill)
            assert.equals(clock, events[FAUST].observed_at)
            assert.equals(1, plugin.settings:readNumber(plugin:bookStatusBackfillKey()))
            assert.equals(0, #stubs.warnings)
        end)

        it("builds a report as the shared backfill fixture marks it", function()
            connect()
            local Batch = require("mouseion_batch")

            -- The Faust sidecar is the contract's single fixture status; the
            -- first run adds the backfill flag the backfill fixture carries.
            local expected = fixture("single").request
            expected.statuses[1].backfill = fixture("backfill").request.statuses[1].backfill
            assert.same(expected, Batch.buildBookStatuses({ byDigest()[FAUST] }))
        end)

        it("runs from the once-a-day update check too", function()
            stubs.response = { code = 200, body = '{"expected_version":"0.6.0"}' }

            plugin:checkForUpdate()
            drainBackfill()

            assert.equals(2, #queued())
        end)

        it("parses one book per scheduled tick and records the flag only after the last", function()
            plugin.settings:saveNumber(plugin:highlightsBackfillKey(), 1)
            stubs.response = { code = 200, body = '{"expected_version":"0.6.0"}' }
            plugin:testConnection()

            assert.equals(0, #queued(), "nothing is parsed on the connection itself")
            assert.is_nil(plugin.settings:readNumber(plugin:bookStatusBackfillKey()))
            local ticks, counts = 0, {}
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
            assert.same({ 1, 2 }, counts)
            assert.equals(1, plugin.settings:readNumber(plugin:bookStatusBackfillKey()))
        end)

        it("is not run twice at once", function()
            plugin.settings:saveNumber(plugin:highlightsBackfillKey(), 1)
            stubs.response = { code = 200, body = '{"expected_version":"0.6.0"}' }
            plugin:testConnection()
            plugin:checkForUpdate()
            plugin:backfillBookStatuses()

            assert.equals(2, drainBackfill(), "one run, one tick per book")
            assert.equals(2, #queued())
        end)

        it("reports a digest listed twice once, with the first file's status", function()
            history({ ["/books/faust-copy.epub"] = "faust_duplicate.lua" })

            connect()

            local events = plugin.queue:peek(10)
            assert.equals(2, #events, "one per EPUB digest")
            local faust = 0
            for _, event in ipairs(events) do
                if event.digest == FAUST then
                    faust = faust + 1
                    assert.same("complete", event.status, "the first file's status wins")
                end
            end
            assert.equals(1, faust)
            assert.equals(0, #stubs.warnings)
        end)

        it("queues a Book with no status as Reading dated by its last open", function()
            history({ ["/books/egmont.epub"] = "egmont.lua" })

            connect()

            local events = byDigest()
            assert.same("reading", events[EGMONT].status)
            assert.same("2026-09-16", events[EGMONT].status_date)
            assert.is_true(events[EGMONT].backfill)
            assert.equals(clock, events[EGMONT].observed_at)
        end)

        it("skips a Book with no status that the history does not date", function()
            history({ ["/books/egmont.epub"] = { name = "egmont.lua" } })

            connect()

            assert.equals(2, #queued(), "only the two Books the history dates")
            assert.equals(0, #stubs.warnings)
        end)

        it("skips a book whose sidecar is missing and reports the rest", function()
            history({ ["/books/missing.epub"] = "missing.lua" })

            connect()

            assert.equals(2, #queued())
            assert.equals(0, #stubs.warnings)
        end)

        it("does nothing when KOReader has no reading history", function()
            package.loaded["readhistory"] = nil
            package.preload["readhistory"] = function() error("no history") end

            connect()

            package.preload["readhistory"] = nil
            assert.equals(0, #queued())
            assert.is_nil(plugin.settings:readNumber(plugin:bookStatusBackfillKey()))
            assert.equals(0, #stubs.warnings)
        end)

        it("leaves the open Book out, since its sidecar may lag behind it", function()
            -- Woyzeck's sidecar still holds the reading status, but the open
            -- Book's live summary says it is finished; its own trigger reports it.
            local ui = {
                menu = { registerToMainMenu = function() end },
                document = { file = "/books/woyzeck.epub" },
                doc_props = { display_title = "Woyzeck", authors = "Georg Büchner" },
                doc_settings = { readSetting = function(_, key)
                    if key == "partial_md5_checksum" then
                        return WOYZECK
                    end
                    if key == "summary" then
                        return { status = "complete", modified = "2026-09-20" }
                    end
                end },
            }
            install(ui)

            connect()

            local events = plugin.queue:peek(10)
            assert.equals(1, #events)
            assert.equals(FAUST, events[1].digest)
        end)
    end)

    describe("after the first run", function()
        it("is once only for a server and username", function()
            connect()
            assert.equals(2, #queued())
            plugin.queue:remove(2)

            connect()
            plugin:checkForUpdate()

            assert.equals(0, #queued(), "a second connection does not queue them again")
        end)

        it("is done again for another server address", function()
            connect()
            plugin.settings:save("http://elsewhere", "palma-a1b2", "password")
            plugin.queue:remove(2)

            connect()

            assert.equals(2, #queued())
        end)

        it("is done again for another username", function()
            connect()
            plugin.settings:save("http://mouseion", "other-a1b2", "password")
            plugin.queue:remove(2)

            connect()

            assert.equals(2, #queued())
        end)

        it("does not send again what a restart already cached", function()
            plugin.settings:saveNumber(plugin:highlightsBackfillKey(), 1)
            stubs.response = { code = 200, body = '{"expected_version":"0.6.0"}' }
            plugin:testConnection()
            -- Run one of the two ticks, as if the plugin stopped mid-sweep.
            for i, entry in ipairs(stubs.scheduled) do
                if entry.seconds == 0 then
                    table.remove(stubs.scheduled, i)
                    entry.fn()
                    break
                end
            end
            assert.equals(1, #queued(), "the first book is queued before the restart")

            stubs.scheduled = {}
            start()
            assert.equals(1, plugin.queue:count(), "the queue survives the restart")
            plugin:testConnection()
            drainBackfill()

            local events = plugin.queue:peek(10)
            assert.equals(2, #events)
            local faust = 0
            for _, event in ipairs(events) do
                if event.digest == FAUST then
                    faust = faust + 1
                end
            end
            assert.equals(1, faust, "the status cached before the restart is not queued again")
        end)

        it("fills the cache, so the following sweeps report nothing", function()
            connect()
            plugin.queue:remove(2)
            local snapshot = plugin.settings:readTable(plugin:bookStatusKey())
            assert.same("complete\0002026-09-20", snapshot[FAUST])
            assert.same("reading\0002026-09-18", snapshot[WOYZECK])

            plugin:sweepBookStatuses()
            plugin:onResume()

            assert.equals(0, plugin.queue:count())
        end)
    end)
end)
