local Support = require("support")
local json = require("dkjson")

describe("finding Book statuses set from the file browser", function()
    local stubs, plugin, clock
    local SIDECARS = "contract/book_statuses/sidecars/"
    local FAUST, WOYZECK = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"

    --- KOReader remembers these books; sidecars maps a book to its settings file.
    local function remember(files, sidecars)
        package.loaded["readhistory"] = { hist = files }
        package.loaded["docsettings"] = { findSidecarFile = function(_, path)
            local name = sidecars[path]
            return name and (SIDECARS .. name) or nil
        end }
    end

    local function history(extra)
        local files = {
            { file = "/books/faust.epub" }, { file = "/books/woyzeck.epub" }, { file = "/books/notes.pdf" },
        }
        local sidecars = {
            ["/books/faust.epub"] = "faust.lua",
            ["/books/woyzeck.epub"] = "woyzeck.lua",
            ["/books/notes.pdf"] = "faust.lua",
        }
        for path, name in pairs(extra or {}) do
            table.insert(files, { file = path })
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
