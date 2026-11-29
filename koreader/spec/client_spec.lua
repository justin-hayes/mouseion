local Support = require("support")

describe("Client:checkConnection", function()
    local stubs, client, Client

    before_each(function()
        stubs = Support.install()
        local Settings = require("mouseion_settings")
        Client = require("mouseion_client")
        local settings = Settings:new("/s/mouseion.lua")
        settings:save("http://mouseion:8080/", "palma-a1b2", "password")
        client = Client:new(settings)
    end)

    it("calls the version endpoint with the Device headers", function()
        stubs.response = { code = 200, body = '{"expected_version":"0.1.0"}' }

        client:checkConnection()

        local req = stubs.requests[1]
        assert.equals("http://mouseion:8080/koreader/v1/plugin", req.url)
        assert.equals("GET", req.method)
        assert.equals("palma-a1b2", req.headers["x-auth-user"])
        assert.equals("5f4dcc3b5aa765d61d8327deb882cf99", req.headers["x-auth-key"])
    end)

    it("reports success with the version Mouseion expects", function()
        stubs.response = { code = 200, body = '{"expected_version":"0.1.0"}' }
        local outcome, version = client:checkConnection()
        assert.equals(Client.OK, outcome)
        assert.equals("0.1.0", version)
    end)

    it("reports a credential failure on 401", function()
        stubs.response = { code = 401, body = '{"code":2001,"message":"Unauthorized"}' }
        assert.equals(Client.UNAUTHORIZED, (client:checkConnection()))
    end)

    it("reports an unreachable server when the connection fails", function()
        stubs.response = { fail = "connection refused" }
        assert.equals(Client.UNREACHABLE, (client:checkConnection()))
    end)

    it("reports an unreachable server on a 200 that is not Mouseion's answer", function()
        for _, body in ipairs({ "<html>Sign in to the Wi-Fi</html>", "{}", '{"expected_version":7}', "" }) do
            stubs.response = { code = 200, body = body }
            assert.equals(Client.UNREACHABLE, (client:checkConnection()), body)
        end
    end)

    it("reports an unreachable server on any other status", function()
        stubs.response = { code = 502, body = "bad gateway" }
        assert.equals(Client.UNREACHABLE, (client:checkConnection()))
    end)
end)
