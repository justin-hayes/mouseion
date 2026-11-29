local Support = require("support")
local json = require("dkjson")

local function fixture(name)
    local file = assert(io.open("contract/highlights/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("Highlights deleted on the device", function()
    local stubs, plugin, annotations
    local FAUST = "0123456789abcdef0123456789abcdef"
    local KEY = "2026-11-01 10:00:00"

    local function annotationOf(upsert)
        return {
            datetime = upsert.key, pos0 = upsert.pos0, pos1 = upsert.pos1, text = upsert.text,
            text_edited = upsert.text_edited, note = upsert.note, chapter = upsert.chapter,
            drawer = upsert.drawer, color = upsert.color, datetime_updated = upsert.key,
        }
    end

    local function install(list)
        annotations = list
        stubs = Support.install()
        local Mouseion = require("main")
        require("mouseion_highlights").utcOffset = function() return "+0100" end
        plugin = setmetatable({ ui = {
            menu = { registerToMainMenu = function() end },
            document = { file = "/books/faust.epub" },
            doc_settings = { readSetting = function(_, key) if key == "partial_md5_checksum" then return FAUST end end },
            doc_props = { display_title = "Faust", authors = "Johann Wolfgang von Goethe" },
            annotation = { annotations = annotations },
        } }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        plugin.highlights_loaded = true -- onReaderReady has run
    end

    local function snapshot()
        return plugin.settings:readTable(plugin:highlightsKey()) or {}
    end

    local function runScheduled()
        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end
    end

    --- The fixture's Highlight is in the document and the server holds it.
    local function installWithSent()
        local sent = fixture("delete")
        install({ annotationOf(sent.setup[1].upserts[1]) })
        plugin:onAnnotationsModified({})
        stubs.response = { code = 200, body = '{"upserted":1,"deleted":0}' }
        runScheduled()
        stubs.requests = {}
        assert.equals(0, plugin.queue:count())
        return sent
    end

    it("queues the payload of the delete fixture when the Highlight is removed", function()
        local sent = installWithSent()
        annotations[1] = nil

        plugin:onAnnotationsModified({})

        assert.same(sent.request, require("mouseion_batch").buildHighlights(plugin.queue:peek(50)))
        assert.equals(0, #stubs.requests)
    end)

    it("sends the delete and forgets the key only once accepted", function()
        local sent = installWithSent()
        annotations[1] = nil
        plugin:onAnnotationsModified({})
        stubs.response = { code = 500, body = "" }
        runScheduled()
        assert.is_not_nil(snapshot()[FAUST][KEY], "kept when the send fails")
        assert.equals(1, plugin.queue:count())

        stubs.response = { code = sent.status, body = json.encode(sent.answer) }
        plugin:flush(true)

        assert.same(sent.request, json.decode(stubs.requests[#stubs.requests].sent_body))
        assert.is_nil(snapshot()[FAUST][KEY])
        assert.equals(0, plugin.queue:count())
    end)

    it("finds a delete when the document closes or the device suspends", function()
        installWithSent()
        annotations[1] = nil

        plugin:onCloseDocument()

        local events = plugin.queue:peek(50)
        assert.equals(1, #events)
        assert.equals("highlight_delete", events[1].kind)
        assert.equals(KEY, events[1].key)
        assert.equals(1, #stubs.scheduled)

        installWithSent()
        annotations[1] = nil
        plugin:onSuspend()
        assert.equals(1, plugin.queue:count())
    end)

    it("queues a delete once, however often it is noticed before it is sent", function()
        installWithSent()
        annotations[1] = nil

        plugin:onAnnotationsModified({})
        plugin:onAnnotationsModified({})
        plugin:onCloseDocument()

        assert.equals(1, plugin.queue:count())
    end)

    it("queues nothing for a Highlight that is still there", function()
        installWithSent()

        plugin:onAnnotationsModified({})
        plugin:onCloseDocument()

        assert.equals(0, plugin.queue:count())
    end)

    it("queues nothing when the reader reports no annotations at all", function()
        installWithSent()
        plugin.ui.annotation.annotations = nil

        plugin:onCloseDocument()

        assert.equals(0, plugin.queue:count())
    end)

    it("queues a delete for a Highlight made and removed before it was sent", function()
        local sent = fixture("upsert_then_delete")
        install({ annotationOf(sent.request.upserts[1]) })
        plugin:onAnnotationsModified({})
        annotations[1] = nil

        plugin:onAnnotationsModified({})

        local events = plugin.queue:peek(50)
        assert.equals(2, #events)
        assert.same(sent.request, require("mouseion_batch").buildHighlights(events))
    end)

    it("queues the upsert again when a removed Highlight comes back before the delete is sent", function()
        local sent = installWithSent()
        local original = annotations[1]
        annotations[1] = nil
        plugin:onAnnotationsModified({})

        annotations[1] = original
        plugin:onAnnotationsModified({})

        local batch = require("mouseion_batch").buildHighlights(plugin.queue:peek(50))
        assert.is_nil(batch.deletes, "the delete would undo the upsert, which replaces the Highlight anyway")
        assert.equals(1, #batch.upserts)
        assert.equals(sent.request.deletes[1].key, batch.upserts[1].key)
    end)

    describe("before the reader is ready", function()
        it("queues no delete for an annotation list that is still empty", function()
            installWithSent()
            plugin.highlights_loaded = nil
            annotations[1] = nil

            plugin:onAnnotationsModified({})
            plugin:onCloseDocument()

            assert.equals(0, plugin.queue:count(), "an empty list during document load proves nothing")
        end)

        it("still queues the upserts of what is there", function()
            install({})
            plugin.highlights_loaded = nil
            table.insert(annotations, annotationOf(fixture("delete").setup[1].upserts[1]))

            plugin:onAnnotationsModified({})

            assert.equals(1, plugin.queue:count())
        end)

        it("queues the delete once the reader is ready, even for the last Highlight", function()
            installWithSent()
            plugin.highlights_loaded = nil
            annotations[1] = nil
            plugin:onAnnotationsModified({})
            assert.equals(0, plugin.queue:count())

            plugin:onReaderReady()

            assert.equals(1, plugin.queue:count())
            assert.equals("highlight_delete", plugin.queue:peek(1)[1].kind)
        end)
    end)
end)
