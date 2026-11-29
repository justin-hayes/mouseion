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
        stubs.dialog_fields = { "http://mouseion:8080", "palma-a1b2", "password" }
        item("Settings").callback()
        local dialog = stubs.shown[1]
        dialog.buttons[1][2].callback()
        assert.equals("http://mouseion:8080", plugin.settings:serverUrl())
        assert.equals("palma-a1b2", plugin.settings:username())
        assert.is_true(plugin.settings:isConfigured())
    end)
end)
