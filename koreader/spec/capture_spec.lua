local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("capturing and sending Lookups", function()
    local stubs, plugin
    local FAUST = "0123456789abcdef0123456789abcdef"

    --- A plugin in a document reader of the file, with the words the learner
    --- selects and the context around each, in order.
    local function reader(file, checksum)
        local contexts = {}
        local ui = {
            menu = { registerToMainMenu = function() end },
            document = { file = file },
            doc_settings = { readSetting = function(_, key) if key == "partial_md5_checksum" then return checksum end end },
            doc_props = { display_title = "Faust", authors = "Johann Wolfgang von Goethe" },
            highlight = {
                getSelectedWordContext = function(_, words)
                    assert.equals(15, words)
                    local context = table.remove(contexts, 1)
                    return context.before, context.after
                end,
            },
        }
        function ui.select(text, before, after)
            ui.highlight.selected_text = text and { text = text } or nil
            table.insert(contexts, { before = before, after = after })
        end
        return ui
    end

    local function install(ui)
        stubs = Support.install()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = ui }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
    end

    --- The two lookups the live fixture holds, made as the learner makes them.
    local function lookUpTheFixtureWords(ui)
        local live = fixture("lookups_live").request.lookups
        local clock = { live[1].looked_up_at, live[2].looked_up_at }
        plugin.now = function() return table.remove(clock, 1) end
        ui.select("Gelehrte", live[1].context_before, live[1].context_after)
        plugin:onWordLookedUp("Gelehrte")
        ui.select(nil, live[2].context_before, live[2].context_after)
        plugin:onWordLookedUp("Bemühn")
    end

    local function runScheduled()
        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end
    end

    local function ok() stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' } end

    describe("an EPUB lookup", function()
        local ui
        before_each(function()
            ui = reader("/books/faust.epub", FAUST)
            install(ui)
        end)

        it("queues the payload of the live fixture and makes no network call", function()
            lookUpTheFixtureWords(ui)

            local Batch = require("mouseion_batch")
            assert.same(fixture("lookups_live").request, Batch.build(plugin.queue:peek(50)))
            assert.equals(0, #stubs.requests)
        end)

        it("persists the queue in the settings directory", function()
            lookUpTheFixtureWords(ui)

            local Queue = require("mouseion_queue")
            assert.equals(2, Queue:new():count())
            assert.is_not_nil(stubs.settings_files["/settings/mouseion_queue.lua"])
        end)

        it("sends the queue once the reader is idle, as the live fixture says", function()
            lookUpTheFixtureWords(ui)
            assert.equals(1, #stubs.scheduled, "one send, however many lookups")
            ok()

            runScheduled()

            assert.equals(1, #stubs.requests)
            local req = stubs.requests[1]
            assert.equals("POST", req.method)
            assert.equals("http://mouseion/koreader/v1/lookups", req.url)
            assert.equals("palma-a1b2", req.headers["x-auth-user"])
            assert.equals("5f4dcc3b5aa765d61d8327deb882cf99", req.headers["x-auth-key"])
            assert.equals("application/json", req.headers["content-type"])
            assert.same(fixture("lookups_live").request, json.decode(req.sent_body))
            assert.equals(#req.sent_body, tonumber(req.headers["content-length"]))
        end)

        it("sends the duplicate fixture's batch the same way", function()
            lookUpTheFixtureWords(ui)
            ok()
            runScheduled()

            assert.same(fixture("lookups_duplicate").request, json.decode(stubs.requests[1].sent_body))
        end)

        it("clears the queue once Mouseion accepts it", function()
            lookUpTheFixtureWords(ui)
            ok()

            runScheduled()

            assert.equals(0, plugin.queue:count())
        end)

        it("keeps the events when the server cannot be reached or refuses", function()
            local clock = 0
            plugin.now = function() clock = clock + 3600 return clock end -- past any backoff
            for _, response in ipairs({ { fail = "timeout" }, { code = 502, body = "" }, { code = 401, body = "{}" } }) do
                lookUpTheFixtureWords(ui)
                plugin.now = function() clock = clock + 3600 return clock end
                stubs.response = response

                runScheduled()

                assert.equals(2, plugin.queue:count())
                plugin.queue:remove(2)
            end
        end)

        it("sends in batches of 50", function()
            for i = 1, 120 do
                plugin.queue:push({ digest = FAUST, word = "w" .. i, looked_up_at = 1790000000 + i })
            end
            ok()

            plugin:flush()

            assert.equals(3, #stubs.requests)
            assert.equals(50, #json.decode(stubs.requests[1].sent_body).lookups)
            assert.equals(20, #json.decode(stubs.requests[3].sent_body).lookups)
            assert.equals(0, plugin.queue:count())
        end)

        it("does not send while the device is offline, and sends later", function()
            lookUpTheFixtureWords(ui)
            stubs.connected = false

            runScheduled()
            assert.equals(0, #stubs.requests)
            assert.equals(2, plugin.queue:count())

            stubs.connected = true
            ok()
            plugin:flush()
            assert.equals(0, plugin.queue:count())
        end)

        it("does not send until the plugin is configured", function()
            plugin.settings:save("", "", "")
            lookUpTheFixtureWords(ui)

            runScheduled()

            assert.equals(0, #stubs.requests)
            assert.equals(2, plugin.queue:count())
        end)

        it("is never interrupted by a failure while queueing", function()
            ui.highlight.getSelectedWordContext = function() error("no selection") end

            assert.has_no.errors(function() plugin:onWordLookedUp("Gelehrte") end)
            assert.equals(0, plugin.queue:count())
        end)

        it("still captures and sends when the plugin is behind the version Mouseion expects", function()
            stubs.response = { code = 200, body = '{"expected_version":"9.0.0"}' }
            plugin:onReaderReady()
            local notices = 0
            for _, shown in ipairs(stubs.shown) do
                if shown.text == "Mouseion plugin update available" then notices = notices + 1 end
            end
            assert.equals(1, notices, "the plugin knows it is behind")

            lookUpTheFixtureWords(ui)
            assert.equals(2, plugin.queue:count())
            ok()
            runScheduled()

            assert.equals(0, plugin.queue:count())
            assert.same(fixture("lookups_live").request, json.decode(stubs.requests[#stubs.requests].sent_body))
        end)
    end)

    describe("a lookup that is not sent", function()
        it("shortens a very long selection to the bounds Mouseion accepts", function()
            local ui = reader("/books/faust.epub", FAUST)
            install(ui)
            ui.select(string.rep("ü", 2000), "b", "a")

            plugin:onWordLookedUp(string.rep("ü", 300))

            local event = plugin.queue:peek(1)[1]
            assert.equals(256, select(2, event.word:gsub("[^\128-\191]", "")))
            assert.equals(1024, select(2, event.selection:gsub("[^\128-\191]", "")))
        end)

        it("queues nothing in a PDF", function()
            local ui = reader("/books/faust.pdf", FAUST)
            install(ui)
            ui.select("Gelehrte", "b", "a")

            plugin:onWordLookedUp("Gelehrte")

            assert.equals(0, plugin.queue:count())
            assert.equals(0, #stubs.scheduled)
        end)

        it("queues nothing without a partial MD5 in the document settings", function()
            local ui = reader("/books/faust.epub", nil)
            install(ui)
            ui.select("Gelehrte", "b", "a")

            plugin:onWordLookedUp("Gelehrte")

            assert.equals(0, plugin.queue:count())
        end)

        it("queues nothing outside a document", function()
            local ui = reader("/books/faust.epub", FAUST)
            ui.document = nil
            install(ui)

            plugin:onWordLookedUp("Gelehrte")

            assert.equals(0, plugin.queue:count())
        end)
    end)

    describe("the malformed contract fixture", function()
        local malformed = fixture("lookups_malformed")

        it("holds a Lookup the plugin never builds: a digest that is not 32 hex characters", function()
            local ui = reader("/books/faust.epub", FAUST)
            install(ui)
            ui.select("Gelehrte", "a", "b")
            plugin:onWordLookedUp("Gelehrte")
            for _, event in ipairs(plugin.queue:peek(10)) do
                assert.matches("^%x+$", event.digest)
                assert.equals(32, #event.digest)
            end

            local refused = 0
            for _, lookup in ipairs(malformed.request.lookups) do
                if not (lookup.digest:match("^%x+$") and #lookup.digest == 32) then refused = refused + 1 end
            end
            assert.equals(1, refused)
        end)

        it("is refused with Mouseion's error envelope, which the plugin drops for good", function()
            install(reader("/books/faust.epub", FAUST))
            assert.equals(400, malformed.status)
            assert.is_number(malformed.answer.code)
            assert.is_string(malformed.answer.message)
            stubs.response = { code = malformed.status, body = json.encode(malformed.answer) }

            local outcome = plugin.client:sendLookups(malformed.request)

            assert.equals("rejected", outcome)
        end)
    end)
end)
