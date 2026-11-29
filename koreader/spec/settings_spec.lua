local Support = require("support")

describe("Settings", function()
    local stubs, Settings

    before_each(function()
        stubs = Support.install()
        Settings = require("mouseion_settings")
    end)

    it("starts empty and unconfigured", function()
        local settings = Settings:new("/s/mouseion.lua")
        assert.equals("", settings:serverUrl())
        assert.is_false(settings:isConfigured())
    end)

    it("persists the address, username and password across opens", function()
        Settings:new("/s/mouseion.lua"):save("http://mouseion:8080", "palma-a1b2", "password")

        local reopened = Settings:new("/s/mouseion.lua")
        assert.equals("http://mouseion:8080", reopened:serverUrl())
        assert.equals("palma-a1b2", reopened:username())
        assert.equals("password", reopened:password())
        assert.is_true(reopened:isConfigured())
        assert.equals(1, stubs.settings_files["/s/mouseion.lua"].flushed)
    end)

    it("drops trailing slashes from the address", function()
        local settings = Settings:new("/s/mouseion.lua")
        settings:save("http://mouseion:8080//", "u", "password")
        assert.equals("http://mouseion:8080", settings:serverUrl())
    end)

    it("needs all three values to be configured", function()
        local settings = Settings:new("/s/mouseion.lua")
        settings:save("http://mouseion", "u", "")
        assert.is_false(settings:isConfigured())
    end)

    it("sends the username and the MD5 hex of the password", function()
        local settings = Settings:new("/s/mouseion.lua")
        settings:save("http://mouseion", "palma-a1b2", "password")
        local headers = settings:authHeaders()
        assert.equals("palma-a1b2", headers["x-auth-user"])
        assert.equals("5f4dcc3b5aa765d61d8327deb882cf99", headers["x-auth-key"])
        assert.equals("application/vnd.koreader.v1+json", headers["accept"])
    end)
end)
