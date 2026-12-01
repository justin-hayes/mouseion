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
    -- A captive portal or a wrong address answers 200 with something else.
    local decoded = Codec.decode(body)
    if type(decoded) ~= "table" or type(decoded.expected_version) ~= "string" then
        return Client.UNREACHABLE
    end
    return Client.OK, decoded.expected_version
end

--- Whether text is Mouseion's error envelope, {code, message}: only Mouseion
--- answers with it, so a proxy's or a wrong address's 4xx does not match.
local function isEnvelope(text)
    local decoded = Codec.decode(text)
    return type(decoded) == "table" and type(decoded.code) == "number" and type(decoded.message) == "string"
end

--- Sends a batch to path under /koreader/v1. Returns OK once Mouseion accepted
--- it (everything in it stored or already stored), UNAUTHORIZED for a refused
--- credential, REJECTED when Mouseion refuses the batch itself (a 4xx other than
--- 401, 408 or 429 that carries Mouseion's error envelope, or a batch that cannot
--- be encoded: a resend cannot fix it), and UNREACHABLE for anything else, which
--- keeps the batch queued.
local function sendBatch(self, path, batch, isReceipt)
    local body = Codec.encode(batch)
    if not body then
        return Client.REJECTED
    end
    local ok, code, answer = pcall(request, self.settings:serverUrl() .. "/koreader/v1/" .. path, self.settings:authHeaders(), body, SEND_TIMEOUT, SEND_MAX_TIME)
    socketutil:reset_timeout() -- also when the request raised
    if not ok or type(code) ~= "number" then
        return Client.UNREACHABLE
    end
    if code == 401 then
        return Client.UNAUTHORIZED
    end
    if code == 200 then
        -- A captive portal answers 200 too; only Mouseion's answer settles the batch.
        local decoded = Codec.decode(answer)
        if isReceipt(decoded) then
            return Client.OK
        end
        return Client.UNREACHABLE
    end
    -- Only Mouseion's own refusal of a batch drops it. A 4xx without its error
    -- envelope (a proxy's 403, a 404 from a wrong address) says nothing about the
    -- Lookups, so they stay queued; so do 408 and 429, which a resend can fix.
    if code >= 400 and code < 500 and code ~= 408 and code ~= 429 and isEnvelope(answer) then
        return Client.REJECTED
    end
    return Client.UNREACHABLE
end

--- Sends a batch of Lookups: see sendBatch for the outcomes.
function Client:sendLookups(batch)
    return sendBatch(self, "lookups", batch, function(decoded)
        return type(decoded) == "table" and type(decoded.accepted) == "number" and type(decoded.duplicates) == "number"
    end)
end

--- Sends a batch of Page visits: see sendBatch for the outcomes.
function Client:sendPageVisits(batch)
    return sendBatch(self, "page-visits", batch, function(decoded)
        return type(decoded) == "table" and type(decoded.accepted) == "number" and type(decoded.duplicates) == "number"
    end)
end

--- Sends a batch of Read spans: see sendBatch for the outcomes.
function Client:sendReadSpans(batch)
    return sendBatch(self, "read-spans", batch, function(decoded)
        return type(decoded) == "table" and type(decoded.accepted) == "number" and type(decoded.duplicates) == "number"
    end)
end

--- Sends a batch of Book statuses: see sendBatch for the outcomes.
function Client:sendBookStatuses(batch)
    return sendBatch(self, "book-statuses", batch, function(decoded)
        return type(decoded) == "table" and type(decoded.accepted) == "number" and type(decoded.duplicates) == "number"
    end)
end

--- Sends a batch of Highlight upserts and deletes: see sendBatch for the outcomes.
function Client:sendHighlights(batch)
    return sendBatch(self, "highlights", batch, function(decoded)
        return type(decoded) == "table" and type(decoded.upserted) == "number" and type(decoded.deleted) == "number"
    end)
end

return Client
