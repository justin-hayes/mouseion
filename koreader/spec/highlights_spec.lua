local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/highlights/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("capturing and sending Highlights", function()
    local stubs, plugin
    local FAUST = "0123456789abcdef0123456789abcdef"

    local function annotationOf(upsert)
        return {
            datetime = upsert.key, pos0 = upsert.pos0, pos1 = upsert.pos1, text = upsert.text,
            text_edited = upsert.text_edited, note = upsert.note, chapter = upsert.chapter,
            drawer = upsert.drawer, color = upsert.color,
            datetime_updated = upsert.updated_at:match("^(%d+-%d+-%d+)T(%d+:%d+:%d+)") and upsert.updated_at:gsub("^(%d+-%d+-%d+)T(%d+:%d+:%d+).*$", "%1 %2"),
        }
    end

    --- A plugin in a document reader of the file, holding the annotations.
    local function reader(file, annotations)
        return {
            menu = { registerToMainMenu = function() end },
            document = { file = file },
            doc_settings = { readSetting = function(_, key) if key == "partial_md5_checksum" then return FAUST end end },
            doc_props = { display_title = "Faust", authors = "Johann Wolfgang von Goethe" },
            annotation = { annotations = annotations },
        }
    end

    local function install(ui)
        stubs = Support.install()
        local Mouseion = require("main")
        require("mouseion_highlights").utcOffset = function() return "+0100" end
        plugin = setmetatable({ ui = ui }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
    end

    local function runScheduled()
        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end
    end

    local function snapshot()
        return plugin.settings:readTable(plugin:highlightsKey()) or {}
    end

    local new = fixture("new_highlight")

    describe("a new Highlight in an EPUB", function()
        local ui
        before_each(function()
            ui = reader("/books/faust.epub", { annotationOf(new.request.upserts[1]) })
            install(ui)
        end)

        it("queues the payload of the fixture and makes no network call", function()
            plugin:onAnnotationsModified({})

            local Batch = require("mouseion_batch")
            assert.same(new.request, Batch.buildHighlights(plugin.queue:peek(50)))
            assert.equals(0, #stubs.requests)
            assert.equals(1, #stubs.scheduled)
        end)

        it("queues it once, however often KOReader reports a change before it is sent", function()
            plugin:onAnnotationsModified({})
            plugin:onAnnotationsModified({})

            assert.equals(1, plugin.queue:count())
        end)

        it("sends it to /highlights as the fixture says and records it in the snapshot once accepted", function()
            plugin:onAnnotationsModified({})
            assert.same({}, snapshot())
            stubs.response = { code = new.status, body = json.encode(new.answer) }

            runScheduled()

            assert.equals(1, #stubs.requests)
            assert.equals("http://mouseion/koreader/v1/highlights", stubs.requests[1].url)
            assert.same(new.request, json.decode(stubs.requests[1].sent_body))
            assert.equals(0, plugin.queue:count())
            local sent = snapshot()[FAUST]
            assert.is_string(sent["2026-11-01 10:00:00"])
            assert.equals(16, #sent["2026-11-01 10:00:00"])
        end)

        it("queues nothing for a Highlight the snapshot already holds", function()
            plugin:onAnnotationsModified({})
            stubs.response = { code = 200, body = '{"upserted":1,"deleted":0}' }
            runScheduled()

            plugin:onAnnotationsModified({})

            assert.equals(0, plugin.queue:count())
        end)

        it("keeps the event and the snapshot when sending fails", function()
            plugin:onAnnotationsModified({})
            stubs.response = { code = 500, body = "" }

            runScheduled()

            assert.equals(1, #stubs.requests)
            assert.equals(1, plugin.queue:count())
            assert.same({}, snapshot())
        end)

        it("keeps the snapshot when the batch is refused for good, and drops the event", function()
            plugin:onAnnotationsModified({})
            stubs.response = { code = 400, body = json.encode(fixture("malformed").answer) }

            runScheduled()

            assert.equals(0, plugin.queue:count())
            assert.same({}, snapshot())
        end)
    end)

    describe("what is not a Highlight to send", function()
        it("skips a page bookmark, which has no range", function()
            local ui = reader("/books/faust.epub", { { datetime = "2026-11-01 10:00:00", page = "/body/DocFragment[3]/body/p[1]/text().0", chapter = "Nacht" } })
            install(ui)

            plugin:onAnnotationsModified({})

            assert.equals(0, plugin.queue:count())
            assert.equals(0, #stubs.scheduled)
        end)

        it("queues nothing for a PDF", function()
            local ui = reader("/books/faust.pdf", { annotationOf(new.request.upserts[1]) })
            install(ui)

            plugin:onAnnotationsModified({})

            assert.equals(0, plugin.queue:count())
        end)

        it("queues nothing when the reader has no annotations", function()
            install(reader("/books/faust.epub", nil))

            assert.has_no.errors(function() plugin:onAnnotationsModified({}) end)

            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("the event's fields", function()
        local Highlights
        before_each(function()
            install(reader("/books/faust.epub", {}))
            Highlights = require("mouseion_highlights")
        end)

        it("carries the device's UTC offset on the created and updated times", function()
            assert.equals("2026-11-01T10:00:00+01:00", Highlights.rfc3339("2026-11-01 10:00:00"))
            Highlights.utcOffset = function() return "-0530" end
            assert.equals("2026-11-01T10:05:09-05:30", Highlights.rfc3339("2026-11-01 10:05:09"))
            assert.is_nil(Highlights.rfc3339("yesterday"))
        end)

        it("sends the edit time as the updated time, and the text-edited flag", function()
            local annotation = annotationOf(new.request.upserts[1])
            annotation.datetime_updated = "2026-11-02 08:30:00"
            annotation.text_edited = true

            local events = Highlights.newEvents({ annotation }, { digest = FAUST, title = "t", authors = "a" }, nil, {})

            assert.equals(1, #events)
            assert.equals("2026-11-01T10:00:00+01:00", events[1].created_at)
            assert.equals("2026-11-02T08:30:00+01:00", events[1].updated_at)
            assert.is_true(events[1].text_edited)
        end)

        it("hashes the fields it sends: another note is another hash", function()
            local annotation = annotationOf(new.request.upserts[1])
            local first = Highlights.newEvents({ annotation }, { digest = FAUST }, nil, {})[1]
            annotation.note = "anders"
            local second = Highlights.newEvents({ annotation }, { digest = FAUST }, nil, {})[1]

            assert.not_equals(first.hash, second.hash)
        end)

        it("clips a very long text to the server's bound", function()
            local annotation = annotationOf(new.request.upserts[1])
            annotation.text = string.rep("ä", 20000)

            local event = Highlights.newEvents({ annotation }, { digest = FAUST }, nil, {})[1]

            assert.equals(16384 * 2, #event.text)
        end)
    end)

    describe("the Highlights and Lookups in one queue", function()
        it("sends each run to its own endpoint in queue order", function()
            local ui = reader("/books/faust.epub", { annotationOf(new.request.upserts[1]) })
            install(ui)
            plugin.queue:push({ digest = FAUST, word = "Haus", looked_up_at = 1790000000 })
            plugin:onAnnotationsModified({})
            plugin.queue:push({ digest = FAUST, word = "Hof", looked_up_at = 1790000001 })
            stubs.response = { code = 200, body = '{"accepted":1,"duplicates":0,"upserted":1,"deleted":0}' }

            plugin:flush(true)

            assert.equals(3, #stubs.requests)
            assert.equals("http://mouseion/koreader/v1/lookups", stubs.requests[1].url)
            assert.equals("http://mouseion/koreader/v1/highlights", stubs.requests[2].url)
            assert.equals("http://mouseion/koreader/v1/lookups", stubs.requests[3].url)
            assert.equals(0, plugin.queue:count())
        end)

        it("drains a queue written before Highlights, whose events have no kind", function()
            install(reader("/books/faust.epub", {}))
            plugin.queue:push({ digest = FAUST, word = "Haus", looked_up_at = 1790000000 })
            stubs.response = { code = 200, body = '{"accepted":1,"duplicates":0}' }

            plugin:flush(true)

            assert.equals("http://mouseion/koreader/v1/lookups", stubs.requests[1].url)
            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("a Highlight edited on the device", function()
        local annotations

        --- The plugin has sent the fixture's earlier Highlight and the server accepted it.
        local function installWithSent(fixtureName)
            local edit = fixture(fixtureName)
            annotations = { annotationOf(edit.setup[1].upserts[1]) }
            install(reader("/books/faust.epub", annotations))
            plugin:onAnnotationsModified({})
            stubs.response = { code = 200, body = '{"upserted":1,"deleted":0}' }
            runScheduled()
            stubs.requests = {}
            assert.equals(0, plugin.queue:count())
            return edit
        end

        local function edited(edit)
            annotations[1] = annotationOf(edit.request.upserts[1])
        end

        for _, name in ipairs({ "extend", "note_edit", "text_edit" }) do
            it("queues the payload of the " .. name .. " fixture with the same key on AnnotationsModified", function()
                local edit = installWithSent(name)
                edited(edit)

                plugin:onAnnotationsModified({})

                assert.same(edit.request, require("mouseion_batch").buildHighlights(plugin.queue:peek(50)))
                assert.equals(0, #stubs.requests)
            end)

            it("sends the " .. name .. " fixture and moves the snapshot to it only once accepted", function()
                local edit = installWithSent(name)
                local before = snapshot()[FAUST]["2026-11-01 10:00:00"]
                edited(edit)
                plugin:onAnnotationsModified({})
                stubs.response = { code = 500, body = "" }
                runScheduled()
                assert.equals(before, snapshot()[FAUST]["2026-11-01 10:00:00"], "kept when the send fails")
                assert.equals(1, plugin.queue:count())

                stubs.response = { code = edit.status, body = json.encode(edit.answer) }
                plugin:flush(true)

                assert.same(edit.request, json.decode(stubs.requests[#stubs.requests].sent_body))
                assert.not_equals(before, snapshot()[FAUST]["2026-11-01 10:00:00"])
                assert.equals(0, plugin.queue:count())
            end)
        end

        it("queues a shrink as an upsert with the same key and the shorter range", function()
            local edit = installWithSent("extend")
            -- the extend fixture's edit is the longer one: start from it, then shrink back
            annotations[1] = annotationOf(edit.request.upserts[1])
            plugin:onAnnotationsModified({})
            stubs.response = { code = 200, body = '{"upserted":1,"deleted":0}' }
            runScheduled()
            annotations[1] = annotationOf(edit.setup[1].upserts[1])

            plugin:onAnnotationsModified({})

            local events = plugin.queue:peek(50)
            assert.equals(1, #events)
            assert.equals("2026-11-01 10:00:00", events[1].key)
            assert.equals(edit.setup[1].upserts[1].pos1, events[1].pos1)
        end)

        it("finds a text edit, which KOReader does not broadcast, when the document closes", function()
            local edit = installWithSent("text_edit")
            edited(edit)

            plugin:onCloseDocument()

            local events = plugin.queue:peek(50)
            assert.equals(1, #events)
            assert.equals("highlight_upsert", events[1].kind)
            assert.equals("2026-11-01 10:00:00", events[1].key)
            assert.is_true(events[1].text_edited)
            assert.equals(1, #stubs.scheduled)
        end)

        it("finds an edit when the device suspends", function()
            local edit = installWithSent("note_edit")
            edited(edit)

            plugin:onSuspend()

            assert.equals(1, plugin.queue:count())
        end)

        it("queues nothing for an unchanged document on close or suspend", function()
            installWithSent("extend")

            plugin:onCloseDocument()
            plugin:onSuspend()
            plugin:onAnnotationsModified({})

            assert.equals(0, plugin.queue:count())
        end)

        it("queues a second edit made before the first was sent, and the first-queued stays once", function()
            local edit = installWithSent("note_edit")
            edited(edit)
            plugin:onAnnotationsModified({})
            plugin:onAnnotationsModified({})
            assert.equals(1, plugin.queue:count())

            annotations[1].note = "noch einmal geändert"
            plugin:onAnnotationsModified({})

            local events = plugin.queue:peek(50)
            assert.equals(2, #events)
            assert.equals("noch einmal geändert", events[2].note)
        end)

        it("does not queue a refused Highlight again while it is unchanged, but does once it changes", function()
            local edit = installWithSent("extend")
            edited(edit)
            plugin:onCloseDocument()
            stubs.response = { code = 400, body = json.encode(fixture("malformed").answer) }
            runScheduled()
            assert.equals(0, plugin.queue:count())

            plugin:onCloseDocument()
            plugin:onSuspend()
            plugin:onAnnotationsModified({})

            assert.equals(0, plugin.queue:count(), "the refused state is remembered")

            annotations[1].note = "anders"
            plugin:onCloseDocument()

            assert.equals(1, plugin.queue:count(), "a changed Highlight is sent again")
        end)

        it("sends a Highlight again after the server accepts another state, even the refused one", function()
            local edit = installWithSent("extend")
            edited(edit)
            plugin:onCloseDocument()
            stubs.response = { code = 400, body = json.encode(fixture("malformed").answer) }
            runScheduled()
            local refusedNote = annotations[1].note
            annotations[1].note = "angenommen"
            plugin:onCloseDocument()
            stubs.response = { code = 200, body = '{"upserted":1,"deleted":0}' }
            runScheduled()
            assert.equals(0, plugin.queue:count())

            annotations[1].note = refusedNote
            plugin:onCloseDocument()

            assert.equals(1, plugin.queue:count())
        end)

        it("cuts the title, authors and every bounded field to the server's limits", function()
            local edit = installWithSent("extend")
            plugin.ui.doc_props = { display_title = string.rep("T", 1100), authors = string.rep("ä", 1100) }
            annotations[1].text = string.rep("x", 17000)
            annotations[1].note = string.rep("y", 17000)
            annotations[1].chapter = string.rep("c", 1100)
            annotations[1].drawer = string.rep("d", 40)
            annotations[1].color = string.rep("e", 40)
            annotations[1].pos1 = annotations[1].pos1 .. string.rep("9", 3000)
            annotations[1].datetime_updated = "2026-11-02 12:00:00"
            assert.is_not_nil(edit)

            plugin:onCloseDocument()

            local event = plugin.queue:peek(1)[1]
            assert.equals(1024, #event.title)
            assert.equals(1024 * 2, #event.authors, "1024 characters of two bytes each")
            assert.equals(16384, #event.text)
            assert.equals(16384, #event.note)
            assert.equals(1024, #event.chapter)
            assert.equals(32, #event.drawer)
            assert.equals(32, #event.color)
            assert.equals(2048, #event.pos1)
        end)
    end)

    describe("the malformed contract fixture", function()
        local malformed = fixture("malformed")

        it("holds a batch the plugin never builds: a digest that is not 32 hex characters", function()
            local ui = reader("/books/faust.epub", { annotationOf(new.request.upserts[1]) })
            install(ui)
            plugin:onAnnotationsModified({})
            for _, event in ipairs(plugin.queue:peek(10)) do
                assert.matches("^%x+$", event.digest)
                assert.equals(32, #event.digest)
            end
            for _, upsert in ipairs(malformed.request.upserts) do
                assert.is_nil(upsert.digest:match("^%x+$"))
            end
        end)

        it("is refused with Mouseion's error envelope, which the plugin drops for good", function()
            install(reader("/books/faust.epub", {}))
            assert.equals(400, malformed.status)
            stubs.response = { code = malformed.status, body = json.encode(malformed.answer) }

            assert.equals("rejected", plugin.client:sendHighlights(malformed.request))
        end)
    end)
end)
