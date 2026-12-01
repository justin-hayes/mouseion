local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/read_spans/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("recording Read spans", function()
    local stubs, plugin, clock
    local FAUST, ROMEO = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
    local P1 = "/body/DocFragment[1]/body/p[1]/text()"
    local P2 = "/body/DocFragment[1]/body/p[2]/text()"

    --- A plugin in a paged document reader. state.range is what crengine says
    --- the whole screen holds; ui.show changes it before a page event.
    local function reader(options)
        options = options or {}
        local state = {
            file = options.file or "/books/faust.epub",
            digest = options.digest == nil and FAUST or options.digest,
            range = nil,
        }
        local ui = {
            menu = { registerToMainMenu = function() end },
            paging = {},
            dimen = { w = 600, h = 800 },
            doc_props = {
                display_title = options.title or "Faust",
                authors = options.authors or "Johann Wolfgang von Goethe",
            },
        }
        ui.document = {
            file = state.file,
            _document = {
                getTextFromPositions = function(_, x0, y0, x1, y1, draw, segmented, images, grab)
                    assert.equals(0, x0)
                    assert.equals(0, y0)
                    assert.equals(600, x1)
                    assert.equals(800, y1)
                    assert.is_false(draw)
                    assert.is_false(segmented)
                    assert.is_false(images)
                    assert.is_false(grab, "word grabbing must be off")
                    return state.range
                end,
            },
        }
        ui.doc_settings = {
            readSetting = function(_, key)
                if key == "partial_md5_checksum" then
                    return state.digest
                end
            end,
        }
        --- Shows the given positions on the screen.
        function ui.show(start_xpointer, end_xpointer)
            state.range = { pos0 = start_xpointer, pos1 = end_xpointer }
        end
        --- Opens another document, as a new reader does.
        function ui.open(file, digest, title, authors)
            state.file, state.digest, state.range = file, digest, nil
            ui.document.file = file
            ui.doc_props.display_title, ui.doc_props.authors = title, authors
        end
        return ui
    end

    local function install(ui)
        stubs = Support.install()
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
        stubs.response = { code = 200, body = json.encode({ accepted = count or 3, duplicates = 0 }) }
    end

    local function sentSpans()
        local sent = {}
        for _, req in ipairs(stubs.requests) do
            if req.url:match("/read%-spans$") then
                table.insert(sent, (json.decode(req.sent_body)))
            end
        end
        return sent
    end

    local function span(start_xpointer, end_xpointer, start, duration)
        return {
            kind = "read_span", digest = FAUST, title = "Faust", authors = "Johann Wolfgang von Goethe",
            start_xpointer = start_xpointer, end_xpointer = end_xpointer, start = start, duration = duration,
        }
    end

    describe("the contract", function()
        it("records paged reading as the live fixture says", function()
            local live = fixture("live").request
            local spans = live.spans
            local ui = reader()
            install(ui)

            ui.show(spans[1].start_xpointer, spans[1].end_xpointer)
            plugin:onPageUpdate(1)
            clock = clock + spans[1].duration
            ui.show(spans[2].start_xpointer, spans[2].end_xpointer)
            plugin:onPageUpdate(2)
            clock = clock + spans[2].duration
            plugin:onSuspend()
            clock = spans[3].start -- the time asleep is never read time
            ui.show(spans[3].start_xpointer, spans[3].end_xpointer)
            plugin:onResume()
            clock = clock + spans[3].duration
            plugin:onCloseDocument()
            accepted()

            plugin:flush(true)

            assert.same(live, sentSpans()[1])
        end)

        it("records scroll reading as the scroll fixture says", function()
            local scroll = fixture("scroll").request
            local spans = scroll.spans
            local ui = reader()
            ui.paging = nil
            ui.rolling = { view = { view_mode = "scroll" } }
            install(ui)

            ui.show(spans[1].start_xpointer, spans[1].end_xpointer)
            plugin:onPosUpdate()
            plugin:onPageUpdate() -- scroll mode often emits both for one movement
            clock = clock + 2
            plugin:onPosUpdate()
            plugin:onPageUpdate() -- a redraw at the same position extends the span
            clock = spans[2].start
            ui.show(spans[2].start_xpointer, spans[2].end_xpointer)
            plugin:onPosUpdate()
            plugin:onPageUpdate()
            clock = spans[3].start
            ui.show(spans[3].start_xpointer, spans[3].end_xpointer)
            plugin:onPosUpdate()
            plugin:onPageUpdate()
            clock = clock + spans[3].duration
            plugin:onCloseDocument()
            accepted(#spans)

            plugin:flush(true)

            assert.same(scroll, sentSpans()[1])
        end)

        it("records a two-column spread as the two-column fixture says", function()
            local spread = fixture("two_column").request
            local first = spread.spans[1]
            -- A spread in a reflowable document's page view: the whole screen is
            -- captured, so the right column is the later end xpointer.
            local ui = reader()
            ui.paging = nil
            ui.rolling = { visible_pages = 2, view = { view_mode = "page" } }
            install(ui)

            ui.show(first.start_xpointer, first.end_xpointer)
            plugin:onPageUpdate(1)
            clock = clock + first.duration
            plugin:onCloseDocument()
            accepted(#spread.spans)

            plugin:flush(true)

            assert.same(spread, sentSpans()[1])
        end)

        it("names each title once, as the several-titles fixture says", function()
            local several = fixture("several_titles").request
            local spans = several.spans
            local ui = reader()
            install(ui)

            ui.show(spans[1].start_xpointer, spans[1].end_xpointer)
            plugin:onPageUpdate(1)
            clock = spans[2].start
            ui.open("/books/romeo.epub", ROMEO, "Romeo und Julia", "Shakespeare")
            ui.show(spans[2].start_xpointer, spans[2].end_xpointer)
            plugin:onPageUpdate(2)
            clock = spans[3].start
            ui.show(spans[3].start_xpointer, spans[3].end_xpointer)
            plugin:onPageUpdate(3)
            clock = clock + spans[3].duration
            plugin:onCloseDocument()
            accepted()

            plugin:flush(true)

            assert.same(several, sentSpans()[1])
        end)

        it("sends the batch the duplicate and malformed fixtures show", function()
            install(reader())
            local Client = require("mouseion_client")
            local client = Client:new(plugin.settings)

            local duplicate = fixture("duplicate")
            stubs.response = { code = duplicate.status, body = json.encode(duplicate.answer) }
            assert.equals("ok", client:sendReadSpans(duplicate.request))
            assert.equals("/koreader/v1/read-spans", stubs.requests[#stubs.requests].url:match("/koreader/v1/.*$"))

            local malformed = fixture("malformed")
            stubs.response = { code = malformed.status, body = json.encode(malformed.answer) }
            assert.equals("rejected", client:sendReadSpans(malformed.request))
        end)
    end)

    describe("the clock", function()
        it("extends the open span when a redraw shows the same text, as the redraw fixture says", function()
            local redraw = fixture("redraw").request
            local first = redraw.spans[1]
            local ui = reader()
            install(ui)

            ui.show(first.start_xpointer, first.end_xpointer)
            plugin:onPageUpdate(1)
            clock = clock + 40
            plugin:onPageUpdate(1) -- a redraw, not a page turn
            clock = clock + 5
            ui.show(P2 .. ".0", P2 .. ".240")
            plugin:onPageUpdate(2)
            plugin:onCloseDocument()
            accepted(#redraw.spans)

            plugin:flush(true)

            assert.same(redraw, sentSpans()[1])
        end)

        it("caps a long stay at 120 seconds, as the cap fixture says", function()
            local cap = fixture("cap").request
            local first = cap.spans[1]
            local ui = reader()
            install(ui)

            ui.show(first.start_xpointer, first.end_xpointer)
            plugin:onPageUpdate(1)
            clock = clock + 300
            plugin:onCloseDocument()
            accepted(#cap.spans)

            plugin:flush(true)

            assert.same(cap, sentSpans()[1])
        end)

        it("drops a page shown for less than a second, as the sub-second fixture says", function()
            local subSecond = fixture("sub_second").request
            local ui = reader()
            install(ui)

            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPageUpdate(1)
            ui.show(subSecond.spans[1].start_xpointer, subSecond.spans[1].end_xpointer)
            plugin:onPageUpdate(2)
            clock = clock + subSecond.spans[1].duration
            plugin:onCloseDocument()
            accepted(#subSecond.spans)

            plugin:flush(true)

            assert.same(subSecond, sentSpans()[1])
        end)
    end)

    describe("which documents", function()
        it("records no span for a document that is not an EPUB", function()
            local ui = reader({ file = "/books/notes.pdf" })
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)

        it("records no span for an EPUB without a digest", function()
            local ui = reader({ digest = "" })
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count())
        end)

        it("drops a span the server would refuse", function()
            local ui = reader({ digest = "not a digest" })
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()
            assert.equals(0, plugin.queue:count())

            ui = reader()
            install(ui)
            ui.show("/body/p[1]/text().0", P1 .. ".120")
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()
            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("view modes", function()
        it("records in a reflowable document's page mode", function()
            local ui = reader()
            ui.paging = nil
            ui.rolling = { view = { view_mode = "page" } }
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()

            assert.equals(1, plugin.queue:count())
        end)

        it("records in a reflowable document's scroll mode", function()
            local ui = reader()
            ui.paging = nil
            ui.rolling = { view = { view_mode = "scroll" } }
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPosUpdate()
            clock = clock + 10
            plugin:onCloseDocument()

            assert.equals(1, plugin.queue:count())
        end)

        it("does not count sleep as reading in scroll mode", function()
            local ui = reader()
            ui.paging = nil
            ui.rolling = { view = { view_mode = "scroll" } }
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPosUpdate()
            clock = clock + 5
            plugin:onSuspend()
            clock = clock + 300
            ui.show(P2 .. ".0", P2 .. ".240")
            plugin:onResume()
            clock = clock + 5
            plugin:onCloseDocument()

            assert.equals(2, plugin.queue:count())
            local spans = plugin.queue:peek(2)
            assert.equals(5, spans[1].duration)
            assert.equals(5, spans[2].duration)
        end)

        it("opens one span for a movement that emits both events", function()
            local ui = reader()
            ui.paging = nil
            ui.rolling = { view = { view_mode = "scroll" } }
            install(ui)
            ui.show(P1 .. ".0", P1 .. ".120")
            plugin:onPosUpdate()
            plugin:onPageUpdate(1)
            clock = clock + 10
            plugin:onCloseDocument()

            assert.equals(1, plugin.queue:count())
        end)
    end)

    describe("the queue", function()
        it("survives a restart", function()
            install(reader())
            plugin.queue:push(span(P1 .. ".0", P1 .. ".120", 1790000000, 5))

            local Queue = require("mouseion_queue")
            assert.equals(1, Queue:new():count())
        end)

        for _, trigger in ipairs({ "onNetworkConnected", "onResume", "onCloseDocument", "onSuspend" }) do
            it("sends what is waiting on " .. trigger, function()
                install(reader())
                plugin.queue:push(span(P1 .. ".0", P1 .. ".120", 1790000000, 5))
                accepted(1)

                plugin[trigger](plugin)
                runScheduled()

                assert.equals(1, #sentSpans(), trigger)
                assert.equals(0, plugin.queue:count(), trigger)
            end)
        end

        it("sends what is waiting on Send now", function()
            install(reader())
            plugin.queue:push(span(P1 .. ".0", P1 .. ".120", 1790000000, 5))
            accepted(1)

            plugin:sendNow()

            assert.equals(1, #sentSpans())
            assert.equals(0, plugin.queue:count())
        end)

        it("sends in batches of 200", function()
            install(reader())
            for i = 1, 260 do
                plugin.queue:push(span(P1 .. "." .. i, P1 .. "." .. (i + 1), 1790000000 + i, 1))
            end
            accepted(200)

            plugin:flush(true)

            assert.equals(2, #sentSpans())
            assert.equals(200, #sentSpans()[1].spans)
            assert.equals(60, #sentSpans()[2].spans)
            assert.equals(0, plugin.queue:count())
        end)
    end)
end)
