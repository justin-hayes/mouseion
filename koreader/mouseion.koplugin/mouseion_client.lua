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
Client.REJECTED = "rejected"

--- Seconds: the connection check waits longer, the learner asked for it.
local TIMEOUT, MAX_TIME = 10, 20
--- Sending Lookups runs on the reader's thread, so it gives up quickly: a
--- Mouseion that cannot be reached must not hold a page turn for long.
local SEND_TIMEOUT, SEND_MAX_TIME = 3, 6

function Client:new(settings)
    return setmetatable({ settings = settings }, self)
end

local function request(url, headers, body, timeout, max_time)
    local chunks = {}
    socketutil:set_timeout(timeout or TIMEOUT, max_time or MAX_TIME)
    local req = {
        url = url,
        method = body and "POST" or "GET",
        headers = headers,
        sink = ltn12.sink.table(chunks),
    }
    if body then
        headers["content-type"] = "application/json"
        headers["content-length"] = tostring(#body)
        req.source = ltn12.source.string(body)
    end
    local result, code = http.request(req)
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

--- Sends a batch of Lookups. Returns OK once Mouseion accepted it (every Lookup
--- in it stored or already stored), UNAUTHORIZED for a refused credential,
--- REJECTED when Mouseion refuses the batch itself (400, 413 or 422: a resend cannot
--- fix it), and UNREACHABLE for anything else, which keeps the batch queued.
function Client:sendLookups(batch)
    local body = Codec.encode(batch)
    if not body then
        return Client.UNREACHABLE
    end
    local ok, code = pcall(request, self.settings:serverUrl() .. "/koreader/v1/lookups", self.settings:authHeaders(), body, SEND_TIMEOUT, SEND_MAX_TIME)
    socketutil:reset_timeout() -- also when the request raised
    if not ok or type(code) ~= "number" then
        return Client.UNREACHABLE
    end
    if code == 401 then
        return Client.UNAUTHORIZED
    end
    if code == 200 then
        return Client.OK
    end
    -- Only the refusals of a batch's content drop it. Other statuses (a 404 from
    -- a wrong address or an older server, a proxy's 403) say nothing about the
    -- Lookups, so they stay queued.
    if code == 400 or code == 413 or code == 422 then
        return Client.REJECTED
    end
    return Client.UNREACHABLE
end

return Client
