local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/book_statuses/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("reporting Book status", function()
    local stubs, plugin, clock
    local FAUST, WOYZECK = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"

    --- A plugin in an EPUB reader. state.summary is KOReader's sidecar summary;
    --- ui.mark writes it the way the status dialogs do.
    local function reader(options)
        options = options or {}
        local state = {
            file = options.file or "/books/faust.epub",
            digest = options.digest == nil and FAUST or options.digest,
            summary = nil,
        }
        local ui = {
            menu = { registerToMainMenu = function() end },
            paging = {},
            doc_props = {
                display_title = options.title or "Faust",
                authors = options.authors or "Johann Wolfgang von Goethe",
            },
        }
        ui.document = { file = state.file }
        ui.doc_settings = {
            readSetting = function(_, key)
                if key == "partial_md5_checksum" then
                    return state.digest
                end
                if key == "summary" then
                    return state.summary
                end
            end,
        }
        --- Writes the summary, as KOReader's end-of-Book dialog and Book status
        --- screen both do.
        function ui.mark(status, modified)
            state.summary = { status = status, modified = modified }
        end
        --- Writes an arbitrary summary, malformed ones included.
        function ui.write(summary)
            state.summary = summary
        end
        --- Opens another document, as a new reader does.
        function ui.open(file, digest, title, authors)
            state.file, state.digest, state.summary = file, digest, nil
            ui.document.file = file
            ui.doc_props.display_title, ui.doc_props.authors = title, authors
        end
        return ui
    end

    local function install(ui)
        stubs = Support.install()
        -- No Book is in KOReader's reading history until a spec says so.
        package.loaded["readhistory"] = { hist = {} }
        local Mouseion = require("main")
        plugin = setmetatable({ ui = ui }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        clock = 1790000000
        plugin.now = function() return clock end
    end

    local function runScheduled()
        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end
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

    describe("the contract", function()
        it("reports a finished Book as the single fixture says", function()
            local single = fixture("single")
            local ui = reader({ title = "Faust", authors = "Johann Wolfgang von Goethe" })
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()
            accepted()
            plugin:flush(true)

            assert.same(single.request, sentStatuses()[1])
        end)

        it("reports each change in queue order as the multi-document fixture says", function()
            local multi = fixture("multi_document").request
            local ui = reader()
            install(ui)

            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()
            clock = multi.statuses[2].observed_at
            ui.open("/books/woyzeck.epub", WOYZECK, "Woyzeck", "Georg Büchner")
            ui.mark("reading", "2026-09-18")
            plugin:onReaderReady()
            clock = multi.statuses[3].observed_at
            ui.mark("abandoned", "2026-09-19")
            plugin:onSuspend()
            accepted(#multi.statuses)
            plugin:flush(true)

            assert.same(multi, sentStatuses()[1])
        end)

        it("sends the duplicate fixture and accepts its answer", function()
            install(reader())
            local Client = require("mouseion_client")
            local client = Client:new(plugin.settings)
            local duplicate = fixture("duplicate")
            stubs.response = { code = duplicate.status, body = json.encode(duplicate.answer) }

            assert.equals("ok", client:sendBookStatuses(duplicate.request))
            assert.equals("/koreader/v1/book-statuses", stubs.requests[#stubs.requests].url:match("/koreader/v1/.*$"))
        end)

        it("refuses the malformed fixture", function()
            install(reader())
            local Client = require("mouseion_client")
            local client = Client:new(plugin.settings)
            local malformed = fixture("malformed")
            stubs.response = { code = malformed.status, body = json.encode(malformed.answer) }

            assert.equals("rejected", client:sendBookStatuses(malformed.request))
        end)

        it("builds a first-run report as the backfill fixture says", function()
            local Batch = require("mouseion_batch")
            local event = {
                kind = "book_status", digest = FAUST, title = "Faust", authors = "Johann Wolfgang von Goethe",
                status = "complete", status_date = "2024-03-14", observed_at = 1790000000, backfill = true,
            }

            assert.same(fixture("backfill").request, Batch.buildBookStatuses({ event }))
        end)
    end)

    describe("what a status change reports", function()
        it("reports a Book marked finished, whichever dialog wrote the summary", function()
            -- The end-of-Book dialog and the Book status screen are one summary
            -- write, so the trigger is what differs, not the capture.
            local ui = reader()
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()
            accepted()
            plugin:flush(true)

            assert.same("complete", sentStatuses()[1].statuses[1].status)
            assert.equals(0, plugin.queue:count())
        end)

        it("reports reading and On hold as their own statuses", function()
            for _, status in ipairs({ "reading", "abandoned" }) do
                local ui = reader()
                install(ui)
                ui.mark(status, "2026-09-20")
                plugin:onSuspend()
                accepted()
                plugin:flush(true)

                assert.same(status, sentStatuses()[1].statuses[1].status)
                assert.equals(0, plugin.queue:count())
            end
        end)

        it("does not send an unchanged status again", function()
            local ui = reader()
            install(ui)
            ui.mark("reading", "2026-09-18")
            plugin:onCloseDocument()
            accepted()
            plugin:flush(true)
            assert.equals(1, #sentStatuses())

            clock = clock + 60
            plugin:onReaderReady()
            plugin:onNetworkConnected()
            plugin:onResume()
            plugin:onCloseDocument()
            plugin:onSuspend()
            runScheduled()

            assert.equals(1, #sentStatuses())
            assert.equals(0, plugin.queue:count())
        end)

        it("queues one event for one status while the send waits", function()
            local ui = reader()
            install(ui)
            ui.mark("reading", "2026-09-18")
            plugin:onCloseDocument()
            plugin:onSuspend()
            plugin:onNetworkConnected()

            assert.equals(1, plugin.queue:count())
        end)

        it("reports a changed status even when the date is the same", function()
            local ui = reader()
            install(ui)
            ui.mark("reading", "2026-09-18")
            plugin:onCloseDocument()
            clock = clock + 60
            ui.mark("complete", "2026-09-18")
            plugin:onCloseDocument()
            accepted(2)
            plugin:flush(true)

            local statuses = sentStatuses()[1].statuses
            assert.equals(2, #statuses)
            assert.same("reading", statuses[1].status)
            assert.same("complete", statuses[2].status)
        end)
    end)

    describe("which documents", function()
        it("reports no status for a document that is not an EPUB", function()
            local ui = reader({ file = "/books/notes.pdf" })
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)

        it("reports no status for an EPUB without a digest", function()
            local ui = reader({ digest = "" })
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)

        it("drops a status the server would refuse", function()
            for _, summary in ipairs({
                { status = "finished", modified = "2026-09-20" },
                { status = "complete", modified = "2026-9-20" },
                { status = "complete", modified = "2026-02-30" },
                { status = "complete" },
                { status = "complete", modified = 20260920 },
            }) do
                local ui = reader()
                install(ui)
                ui.write(summary)
                plugin:onCloseDocument()

                assert.equals(0, plugin.queue:count(), json.encode(summary))
            end
        end)

        it("drops a status for a digest Mouseion cannot name", function()
            local ui = reader({ digest = "not a digest" })
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("a Book KOReader has no status for", function()
        --- Noon, so the local calendar date is the same in every time zone.
        local OPENED = os.time({ year = 2026, month = 9, day = 16, hour = 12 })

        local function history(files)
            package.loaded["readhistory"] = { hist = files }
        end

        it("reports it as Reading dated by its last open", function()
            local ui = reader()
            install(ui)
            history({ { file = "/books/faust.epub", time = OPENED } })

            plugin:onCloseDocument()
            accepted()
            plugin:flush(true)

            local status = sentStatuses()[1].statuses[1]
            assert.same("reading", status.status)
            assert.same("2026-09-16", status.status_date)
        end)

        it("skips it when the reading history does not list it", function()
            local ui = reader()
            install(ui)
            history({ { file = "/books/woyzeck.epub", time = OPENED } })

            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)

        it("reports the status KOReader writes later as a change", function()
            local ui = reader()
            install(ui)
            history({ { file = "/books/faust.epub", time = OPENED } })
            plugin:onCloseDocument()

            clock = clock + 60
            ui.mark("complete", "2026-09-17")
            plugin:onCloseDocument()
            accepted(2)
            plugin:flush(true)

            local statuses = sentStatuses()[1].statuses
            assert.equals(2, #statuses)
            assert.same("reading", statuses[1].status)
            assert.same("complete", statuses[2].status)
        end)
    end)

    describe("the triggers", function()
        for _, trigger in ipairs({ "onReaderReady", "onNetworkConnected", "onResume", "onCloseDocument", "onSuspend" }) do
            it("checks the open Book's status on " .. trigger, function()
                local ui = reader()
                install(ui)
                ui.mark("reading", "2026-09-18")
                accepted()
                plugin[trigger](plugin)
                runScheduled()

                assert.equals(1, #sentStatuses(), trigger)
                assert.equals(0, plugin.queue:count(), trigger)
            end)
        end

        it("checks the open Book's status on Send now", function()
            local ui = reader()
            install(ui)
            ui.mark("reading", "2026-09-18")
            accepted()
            plugin:sendNow()

            assert.equals(1, #sentStatuses())
            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("the queue", function()
        it("survives a restart", function()
            local ui = reader()
            install(ui)
            ui.mark("complete", "2026-09-20")
            plugin:onCloseDocument()

            local Queue = require("mouseion_queue")
            local reopened = Queue:new()
            assert.same(plugin.queue:peek(10), reopened:peek(10))
            assert.equals(1, reopened:count())
        end)

        it("sends in batches of 200", function()
            install(reader())
            local events = {}
            for i = 1, 260 do
                table.insert(events, {
                    kind = "book_status", digest = FAUST, title = "Faust", authors = "",
                    status = "reading", status_date = "2026-09-20", observed_at = 1790000000 + i,
                })
            end
            plugin.queue:pushAll(events)
            accepted(200)

            plugin:flush(true)

            assert.equals(2, #sentStatuses())
            assert.equals(200, #sentStatuses()[1].statuses)
            assert.equals(60, #sentStatuses()[2].statuses)
            assert.equals(0, plugin.queue:count())
        end)
    end)
end)
