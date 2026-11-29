-- The Lookups waiting to be sent, kept in the plugin's settings directory so a
-- closed KOReader or a restart loses none. Appending never touches the network.
local DataStorage = require("datastorage")
local LuaSettings = require("luasettings")

local Queue = {}
Queue.__index = Queue

--- Opens (or creates) the queue file.
function Queue:new(path)
    local store = LuaSettings:open(path or (DataStorage:getSettingsDir() .. "/mouseion_queue.lua"))
    return setmetatable({ store = store }, self)
end

local function events(self)
    return self.store:readSetting("events") or {}
end

--- Appends an event and writes the file.
function Queue:push(event)
    local all = events(self)
    table.insert(all, event)
    self.store:saveSetting("events", all)
    self.store:flush()
end

--- Appends several events with one write of the file.
function Queue:pushAll(new)
    if #new == 0 then
        return
    end
    local all = events(self)
    for _, event in ipairs(new) do
        table.insert(all, event)
    end
    self.store:saveSetting("events", all)
    self.store:flush()
end

--- How many events are waiting.
function Queue:count()
    return #events(self)
end

--- The first n events, oldest first, without removing them.
function Queue:peek(n)
    local out = {}
    for i, event in ipairs(events(self)) do
        if i > n then
            break
        end
        out[i] = event
    end
    return out
end

--- Removes the first n events, the ones the server accepted, and writes the file.
function Queue:remove(n)
    local kept = {}
    for i, event in ipairs(events(self)) do
        if i > n then
            table.insert(kept, event)
        end
    end
    self.store:saveSetting("events", kept)
    self.store:flush()
end

return Queue
