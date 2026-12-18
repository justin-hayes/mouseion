local Support = require("support")

describe("the Mouseion menu entry", function()
    local stubs, plugin

    before_each(function()
        stubs = Support.install()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = { menu = { registerToMainMenu = function() end } } }, { __index = Mouseion })
        plugin:init()
    end)

    local function item(label)
        local menu = {}
        plugin:addToMainMenu(menu)
        for _, entry in ipairs(menu.mouseion.sub_item_table) do
            if entry.text == label then return entry end
        end
    end

    it("sits under Tools with the settings and Test connection", function()
        local menu = {}
        plugin:addToMainMenu(menu)
        assert.equals("tools", menu.mouseion.sorting_hint)
        assert.is_not_nil(item("Settings"))
        assert.is_not_nil(item("Test connection"))
    end)

    local function configure()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
    end

    it("asks for the settings before testing an unconfigured plugin", function()
        item("Test connection").callback()
        assert.matches("Settings", stubs.shown[1].text)
        assert.equals(0, #stubs.requests)
    end)

    it("reports success", function()
        configure()
        stubs.response = { code = 200, body = '{"expected_version":"0.1.0"}' }
        item("Test connection").callback()
        assert.equals("Connected to Mouseion.", stubs.shown[1].text)
    end)

    it("reports a credential failure", function()
        configure()
        stubs.response = { code = 401, body = "{}" }
        item("Test connection").callback()
        assert.matches("refused the username or password", stubs.shown[1].text)
    end)

    it("reports an unreachable server", function()
        configure()
        stubs.response = { fail = "timeout" }
        item("Test connection").callback()
        assert.matches("Could not reach Mouseion", stubs.shown[1].text)
    end)

    it("does not call out while the device is offline", function()
        configure()
        stubs.connected = false
        item("Test connection").callback()
        assert.matches("Could not reach Mouseion", stubs.shown[1].text)
        assert.equals(0, #stubs.requests)
    end)

    it("saves what the settings dialog holds", function()
        stubs.dialog_fields = { "https://mouseion.example.ts.net", "palma-a1b2", "password" }
        item("Settings").callback()
        local dialog = stubs.shown[1]
        dialog.buttons[1][2].callback()
        assert.equals("https://mouseion.example.ts.net", plugin.settings:serverUrl())
        assert.equals("palma-a1b2", plugin.settings:username())
        assert.is_true(plugin.settings:isConfigured())
    end)

    it("hints the server address with an https:// example", function()
        item("Settings").callback()
        local dialog = stubs.shown[1]
        assert.matches("https://", dialog.fields[1].hint)
    end)

    describe("the update notice", function()
        local NOTICE = "Mouseion plugin update available"

        local function notices()
            local n = 0
            for _, shown in ipairs(stubs.shown) do
                if shown.text == NOTICE then n = n + 1 end
            end
            return n
        end

        local function behind() stubs.response = { code = 200, body = '{"expected_version":"9.0.0"}' } end

        it("shows after Test connection when the plugin is behind", function()
            configure()
            behind()
            item("Test connection").callback()
            assert.equals("Connected to Mouseion.", stubs.shown[1].text)
            assert.equals(1, notices())
        end)

        it("stays quiet when the plugin is current", function()
            configure()
            stubs.response = { code = 200, body = '{"expected_version":"0.1.0"}' }
            item("Test connection").callback()
            plugin:onReaderReady()
            assert.equals(0, notices())
        end)

        it("shows at most once a day", function()
            configure()
            behind()
            local UpdateCheck = require("mouseion_update_check")
            local clock = 1000000
            UpdateCheck.now = function() return clock end
            item("Test connection").callback()
            item("Test connection").callback()
            assert.equals(1, notices())
            clock = clock + 24 * 60 * 60
            item("Test connection").callback()
            assert.equals(2, notices())
        end)

        it("is checked when a reader opens, at most once a day", function()
            configure()
            behind()
            local UpdateCheck = require("mouseion_update_check")
            local clock = 1000000
            UpdateCheck.now = function() return clock end
            plugin:onReaderReady()
            plugin:onReaderReady()
            assert.equals(1, #stubs.requests)
            assert.equals(1, notices())
            clock = clock + 24 * 60 * 60
            plugin:onReaderReady()
            assert.equals(2, #stubs.requests)
        end)

        it("does not ask while unconfigured or offline", function()
            plugin:onReaderReady()
            configure()
            stubs.connected = false
            plugin:onReaderReady()
            assert.equals(0, #stubs.requests)
        end)

        it("does not ask again within a day after an unreachable server", function()
            configure()
            stubs.response = { fail = "timeout" }
            plugin:onReaderReady()
            plugin:onReaderReady()
            assert.equals(1, #stubs.requests)
            assert.equals(0, notices())
        end)

        it("leaves the menu working while behind", function()
            configure()
            behind()
            plugin:onReaderReady()
            assert.is_not_nil(item("Test connection"))
            assert.is_not_nil(item("Settings"))
        end)
    end)
end)
