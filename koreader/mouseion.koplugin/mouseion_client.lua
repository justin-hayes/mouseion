-- Calls Mouseion's plugin surface (/koreader/v1) with the Device credential.
local Codec = require("mouseion_codec")
local ltn12 = require("ltn12")
local http = require("socket.http")
local socketutil = require("socketutil")

local Client = {}
Client.__index = Client

Client.OK = "ok"
Client.UNAUTHORIZED = "unauthorized"
Client.UNREACHABLE = "unreachable"

local TIMEOUT, MAX_TIME = 10, 20

function Client:new(settings)
    return setmetatable({ settings = settings }, self)
end

local function request(url, headers)
    local chunks = {}
    socketutil:set_timeout(TIMEOUT, MAX_TIME)
    local result, code = http.request({
        url = url,
        method = "GET",
        headers = headers,
        sink = ltn12.sink.table(chunks),
    })
    socketutil:reset_timeout()
    if not result then
        return nil
    end
    return code, table.concat(chunks)
end

--- Asks Mouseion which plugin version it expects. Returns an outcome
--- (OK, UNAUTHORIZED or UNREACHABLE) and, for OK, the expected version.
function Client:checkConnection()
    local ok, code, body = pcall(request, self.settings:serverUrl() .. "/koreader/v1/plugin", self.settings:authHeaders())
    socketutil:reset_timeout() -- also when the request raised
    if not ok or type(code) ~= "number" then
        return Client.UNREACHABLE
    end
    if code == 401 then
        return Client.UNAUTHORIZED
    end
    if code ~= 200 then
        return Client.UNREACHABLE
    end
    local decoded = Codec.decode(body)
    return Client.OK, decoded and decoded.expected_version or nil
end

return Client
