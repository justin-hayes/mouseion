local Support = require("support")
local json = require("dkjson")

describe("finding Book statuses set from the file browser", function()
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

    --- A plugin in the file browser: no document is open unless given one. The
    --- first-run backfill is done unless first_run is set, since the sweep only
    --- runs after it.
    local function install(ui, first_run)
        stubs = Support.install()
        local Mouseion = require("main")
        plugin = setmetatable(
            { ui = ui or { menu = { registerToMainMenu = function() end } } },
            { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        if not first_run then
            plugin.settings:saveNumber(plugin:bookStatusBackfillKey(), 1)
        end
        clock = 1790000000
        plugin.now = function() return clock end
    end

    --- Runs the backfill's zero-delay ticks until none is left.
    local function drainBackfill()
        local ran = true
        while ran do
            ran = false
            for i, entry in ipairs(stubs.scheduled) do
                if entry.seconds == 0 then
                    table.remove(stubs.scheduled, i)
                    entry.fn()
                    ran = true
                    break
                end
            end
        end
    end

    --- Holds the given status states as the last ones queued for their digests.
    local function cache(states)
        local BookStatus = require("mouseion_bookstatus")
        local snapshot = {}
        for digest, state in pairs(states) do
            snapshot[digest] = BookStatus.state(state)
        end
        plugin.settings:saveTable(plugin:bookStatusKey(), snapshot)
    end

    local function accepted(count)
        stubs.response = { code = 200, body = json.encode({ accepted = count or 1, duplicates = 0 }) }
    end

    local function sentStatuses()
        local sent = {}
        for _, req in ipairs(stubs.requests) do
            if req.url:match("/book%-statuses$") then
                table.insert(sent, (json.decode(req.sent_body)))
            end
        end
        return sent
    end

    before_each(function()
        history()
        install()
    end)

    describe("before the first run", function()
        for _, trigger in ipairs({ "onResume", "onNetworkConnected" }) do
            it("sends the history's statuses as a backfill on " .. trigger, function()
                -- The reading history has not been sent yet, so a sweep would
                -- report its statuses as live changes; the trigger runs the
                -- first-run backfill instead.
                install(nil, true)

                plugin[trigger](plugin)
                drainBackfill()

                local queued = plugin.queue:peek(10)
                assert.equals(2, #queued, "the two EPUBs in the history, not the PDF")
                for _, event in ipairs(queued) do
                    assert.is_true(event.backfill)
                end
                assert.equals(1, plugin.settings:readNumber(plugin:bookStatusBackfillKey()))
                assert.equals(0, #stubs.warnings)
            end)
        end
    end)

    describe("the sweep", function()
        for _, trigger in ipairs({ "onResume", "onNetworkConnected" }) do
            it("finds a status changed in the file browser on " .. trigger, function()
                -- The file browser wrote complete without opening the book; the
                -- cache still holds the reading status seen last time.
                cache({
                    [FAUST] = { status = "reading", status_date = "2026-09-18" },
                    [WOYZECK] = { status = "reading", status_date = "2026-09-18" },
                })

                plugin[trigger](plugin)

                local queued = plugin.queue:peek(10)
                assert.equals(1, #queued, "only the changed status is queued")
                assert.equals(FAUST, queued[1].digest)
                assert.equals("complete", queued[1].status)
                assert.equals("2026-09-20", queued[1].status_date)
                assert.equals(clock, queued[1].observed_at)
                assert.equals(0, #stubs.warnings)
            end)
        end

        it("finds a status changed in the file browser on Send now", function()
            cache({
                [FAUST] = { status = "reading", status_date = "2026-09-18" },
                [WOYZECK] = { status = "reading", status_date = "2026-09-18" },
            })
            accepted()

            plugin:sendNow()

            assert.equals(1, #sentStatuses())
            assert.equals("complete", sentStatuses()[1].statuses[1].status)
            assert.equals(0, plugin.queue:count())
        end)

        it("queues nothing when every cached status equals its sidecar", function()
            cache({
                [FAUST] = { status = "complete", status_date = "2026-09-20" },
                [WOYZECK] = { status = "reading", status_date = "2026-09-18" },
            })

            plugin:onResume()
            plugin:onNetworkConnected()
            plugin:sendNow()

            assert.equals(0, plugin.queue:count())
            assert.equals(0, #stubs.requests)
        end)

        it("queues one event for a book listed twice", function()
            cache({ [WOYZECK] = { status = "reading", status_date = "2026-09-18" } })
            history({ ["/books/faust-copy.epub"] = "faust.lua" })

            plugin:onResume()

            local queued = plugin.queue:peek(10)
            assert.equals(1, #queued)
            assert.equals(FAUST, queued[1].digest)
        end)

        it("reports a Book with no status as Reading dated by its last open", function()
            history({ ["/books/egmont.epub"] = "egmont.lua" })

            plugin:onResume()

            local events = {}
            for _, event in ipairs(plugin.queue:peek(10)) do
                events[event.digest] = event
            end
            assert.same("reading", events[EGMONT].status)
            assert.same("2026-09-16", events[EGMONT].status_date)
            assert.equals(clock, events[EGMONT].observed_at)
        end)

        it("reports the Book once as a change after KOReader writes a status", function()
            -- The sidecar had no status, so the first sweep reported Reading
            -- dated by the last open; KOReader has since written a status.
            history({ ["/books/egmont.epub"] = "egmont.lua" })
            plugin:onResume()
            plugin.queue:remove(plugin.queue:count())

            history({ ["/books/egmont.epub"] = "egmont_complete.lua" })
            plugin:onResume()
            plugin:onResume()

            local queued = plugin.queue:peek(10)
            assert.equals(1, #queued)
            assert.equals(EGMONT, queued[1].digest)
            assert.same("complete", queued[1].status)
            assert.same("2026-09-17", queued[1].status_date)
        end)

        it("skips a Book with no status that the history does not date", function()
            history({ ["/books/egmont.epub"] = { name = "egmont.lua" } })

            plugin:onResume()

            assert.equals(2, plugin.queue:count(), "only the two Books the history dates")
            assert.equals(0, #stubs.warnings)
        end)

        it("skips a book whose sidecar is missing and reports the rest", function()
            history({ ["/books/missing.epub"] = "missing.lua" })

            plugin:onResume()

            assert.equals(2, plugin.queue:count())
            assert.equals(0, #stubs.warnings)
        end)

        it("skips an unreadable reading history without error or queueing", function()
            package.loaded["readhistory"] = nil
            package.preload["readhistory"] = function() error("no history") end

            plugin:onResume()
            plugin:onNetworkConnected()
            plugin:sendNow()

            package.preload["readhistory"] = nil
            assert.equals(0, plugin.queue:count())
            assert.equals(0, #stubs.warnings)
        end)

        it("does not report the open Book's stale sidecar over its live status", function()
            -- Woyzeck was marked finished in memory, but its sidecar still holds
            -- the reading status it had before KOReader flushed the summary.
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
            cache({ [FAUST] = { status = "complete", status_date = "2026-09-20" } })

            plugin:onResume()

            local queued = plugin.queue:peek(10)
            assert.equals(1, #queued)
            assert.equals(WOYZECK, queued[1].digest)
            assert.equals("complete", queued[1].status)
            assert.not_equals("reading", queued[1].status)
        end)
    end)
end)
