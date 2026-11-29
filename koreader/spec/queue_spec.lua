local Support = require("support")
local json = require("dkjson")

describe("the offline queue", function()
    local stubs, plugin, clock
    local DIGEST = "0123456789abcdef0123456789abcdef"

    local function install()
        stubs = Support.install()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = { menu = { registerToMainMenu = function() end } } }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        clock = 1790000000
        plugin.now = function() return clock end
    end

    local function enqueue(n)
        for i = 1, n do
            plugin.queue:push({ digest = DIGEST, word = "w" .. i, looked_up_at = 1790000000 + i })
        end
    end

    local function runScheduled()
        local due = stubs.scheduled
        stubs.scheduled = {}
        for _, entry in ipairs(due) do entry.fn() end
    end

    local function sendNow()
        for _, entry in ipairs(plugin:addToMainMenuForSpec()) do
            if entry.text == "Send now" then return entry.callback() end
        end
    end

    before_each(function()
        install()
        function plugin:addToMainMenuForSpec()
            local menu = {}
            self:addToMainMenu(menu)
            return menu.mouseion.sub_item_table
        end
        stubs.response = { code = 200, body = '{"accepted":1,"duplicates":0}' }
    end)

    describe("flush triggers", function()
        before_each(function() enqueue(2) end)

        it("sends on resume", function()
            plugin:onResume()
            runScheduled()
            assert.equals(1, #stubs.requests)
            assert.equals(0, plugin.queue:count())
        end)

        it("sends when the network connects", function()
            plugin:onNetworkConnected()
            runScheduled()
            assert.equals(1, #stubs.requests)
            assert.equals(0, plugin.queue:count())
        end)

        it("sends from the menu's Send now and says so", function()
            sendNow()
            assert.equals(1, #stubs.requests)
            assert.equals("Lookups sent to Mouseion.", stubs.shown[1].text)
        end)

        it("never asks to turn Wi-Fi on while offline", function()
            stubs.connected = false
            assert.has_no.errors(function()
                plugin:onResume()
                plugin:onNetworkConnected()
                runScheduled()
                plugin:flush(true)
                sendNow()
            end)
            assert.equals(0, #stubs.requests)
            assert.equals(2, plugin.queue:count())
            assert.matches("Wi%-Fi is off", stubs.shown[1].text)
        end)
    end)

    describe("the menu", function()
        local function pending()
            for _, entry in ipairs(plugin:addToMainMenuForSpec()) do
                if entry.text_func then return entry.text_func() end
            end
        end

        it("shows how many lookups are waiting", function()
            assert.equals("Lookups waiting: 0", pending())
            enqueue(3)
            assert.equals("Lookups waiting: 3", pending())
        end)

        it("reports a refused credential and keeps the events", function()
            enqueue(2)
            stubs.response = { code = 401, body = "{}" }
            sendNow()
            assert.matches("refused the username or password", stubs.shown[1].text)
            assert.matches("refused", pending())
            assert.equals(2, plugin.queue:count())
        end)

        it("says when nothing is waiting", function()
            sendNow()
            assert.equals("No lookups are waiting.", stubs.shown[1].text)
        end)
    end)

    it("batches by the cap", function()
        enqueue(101)
        plugin:flush()
        assert.equals(3, #stubs.requests)
        assert.equals(1, #json.decode(stubs.requests[3].sent_body).lookups)
    end)

    it("survives a restart", function()
        enqueue(2)
        local Queue = require("mouseion_queue")
        local reopened = Queue:new()
        assert.same(plugin.queue:peek(10), reopened:peek(10))
        assert.equals(2, reopened:count())
    end)

    it("keeps the events on a network failure", function()
        enqueue(2)
        stubs.response = { fail = "timeout" }
        plugin:flush()
        assert.equals(2, plugin.queue:count())
    end)

    it("keeps the events on a server error", function()
        enqueue(2)
        stubs.response = { code = 503, body = "" }
        plugin:flush()
        assert.equals(2, plugin.queue:count())
    end)

    it("drops a rejected Lookup and logs it, keeping the good ones", function()
        enqueue(3)
        stubs.respond = nil
        local real = package.loaded["socket.http"].request
        package.loaded["socket.http"].request = function(req)
            local result, code = real(req)
            local sent = json.decode(req.sent_body)
            for _, lookup in ipairs(sent.lookups) do
                if lookup.word == "w2" then return result, 400 end
            end
            return result, code
        end
        plugin:flush()
        assert.equals(0, plugin.queue:count())
        assert.equals(1, #stubs.warnings)
        assert.matches("w2", stubs.warnings[1])
    end)

    it("drops a rejected single Lookup", function()
        enqueue(1)
        stubs.response = { code = 400, body = "{}" }
        plugin:flush()
        assert.equals(0, plugin.queue:count())
        assert.equals(1, #stubs.warnings)
    end)

    it("keeps events on a 401 and reports it", function()
        enqueue(2)
        stubs.response = { code = 401, body = "{}" }
        assert.equals("unauthorized", plugin:flush())
        assert.equals(2, plugin.queue:count())
        assert.equals(0, #stubs.warnings)
    end)

    it("keeps the events when the server does not know the route", function()
        enqueue(2)
        stubs.response = { code = 404, body = "" }
        plugin:flush()
        assert.equals(2, plugin.queue:count())
        assert.equals(1, #stubs.requests)
    end)

    it("says when Send now dropped refused Lookups", function()
        enqueue(1)
        stubs.response = { code = 400, body = "{}" }
        sendNow()
        assert.matches("refused and dropped", stubs.shown[1].text)
    end)

    it("replays the multibatch fixture's batches as the queue builds them", function()
        local file = assert(io.open("contract/lookups_multibatch.json", "r"))
        local fixture = assert(json.decode(file:read("*a")))
        file:close()
        local Batch = require("mouseion_batch")
        local events = {}
        for _, batch in ipairs(fixture.setup) do
            for _, lookup in ipairs(batch.lookups) do
                table.insert(events, { digest = lookup.digest, word = lookup.word, selection = lookup.selection,
                    context_before = lookup.context_before, context_after = lookup.context_after,
                    looked_up_at = lookup.looked_up_at, title = "Faust", authors = "Johann Wolfgang von Goethe" })
            end
        end
        assert.same(fixture.setup[1], Batch.build({ events[1], events[2] }))
        assert.same(fixture.setup[2], Batch.build({ events[3], events[4] }))
    end)

    describe("not blocking the reader", function()
        it("stops an automatic send after its time budget and goes on when idle", function()
            enqueue(120)
            plugin.now = function() clock = clock + 6 return clock end
            plugin:flush()
            assert.equals(2, #stubs.requests)
            assert.equals(20, plugin.queue:count())
            assert.equals(1, #stubs.scheduled)
            plugin:flush(true)
            assert.equals(0, plugin.queue:count())
        end)

        it("gives up on a send within seconds", function()
            enqueue(1)
            plugin:flush()
            local t = stubs.timeouts[1]
            assert.is_true(t.block <= 3 and t.total <= 6)
        end)

        it("backs off after a network failure so repeated triggers make no calls", function()
            enqueue(1)
            stubs.response = { fail = "timeout" }
            plugin:flush()
            assert.equals(1, #stubs.requests)

            plugin:onResume()
            runScheduled()
            plugin:flush()
            assert.equals(1, #stubs.requests)

            clock = clock + 60
            plugin:flush()
            assert.equals(2, #stubs.requests)
        end)

        it("doubles the wait while Mouseion stays unreachable", function()
            enqueue(1)
            stubs.response = { fail = "timeout" }
            plugin:flush()
            clock = clock + 60
            plugin:flush()
            clock = clock + 60
            plugin:flush()
            assert.equals(2, #stubs.requests)
            clock = clock + 60
            plugin:flush()
            assert.equals(3, #stubs.requests)
        end)

        it("lets Send now and a new connection through the backoff", function()
            enqueue(1)
            stubs.response = { fail = "timeout" }
            plugin:flush()
            sendNow()
            assert.equals(2, #stubs.requests)
            plugin:onNetworkConnected()
            runScheduled()
            assert.equals(3, #stubs.requests)
        end)

        it("forgets the backoff after a success", function()
            enqueue(1)
            stubs.response = { fail = "timeout" }
            plugin:flush()
            clock = clock + 60
            stubs.response = { code = 200, body = "{}" }
            plugin:flush()
            enqueue(1)
            stubs.response = { fail = "timeout" }
            plugin:flush()
            clock = clock + 60
            plugin:flush()
            assert.equals(4, #stubs.requests)
        end)
    end)
end)
