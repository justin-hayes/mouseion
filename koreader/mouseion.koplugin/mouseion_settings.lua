-- The server address and Device credential, kept in KOReader's settings.
local DataStorage = require("datastorage")
local LuaSettings = require("luasettings")
local md5 = require("ffi/sha2").md5

local Settings = {}
Settings.__index = Settings

--- Opens (or creates) the plugin's settings file.
function Settings:new(path)
    local store = LuaSettings:open(path or (DataStorage:getSettingsDir() .. "/mouseion.lua"))
    return setmetatable({ store = store }, self)
end

function Settings:serverUrl()
    local url = self.store:readSetting("server_url") or ""
    return (url:gsub("/+$", ""))
end

function Settings:username()
    return self.store:readSetting("username") or ""
end

function Settings:password()
    return self.store:readSetting("password") or ""
end

--- Saves all three values and writes the file.
function Settings:save(server_url, username, password)
    self.store:saveSetting("server_url", server_url or "")
    self.store:saveSetting("username", username or "")
    self.store:saveSetting("password", password or "")
    self.store:flush()
end

--- A number kept under key (nil when never saved).
function Settings:readNumber(key)
    return self.store:readSetting(key)
end

--- Saves a number under key and writes the file.
function Settings:saveNumber(key, value)
    self.store:saveSetting(key, value)
    self.store:flush()
end

--- A table kept under key (nil when never saved).
function Settings:readTable(key)
    return self.store:readSetting(key)
end

--- Saves a table under key and writes the file.
function Settings:saveTable(key, value)
    self.store:saveSetting(key, value)
    self.store:flush()
end

--- True when the address and the credential are all filled in.
function Settings:isConfigured()
    return self:serverUrl() ~= "" and self:username() ~= "" and self:password() ~= ""
end

--- The headers Mouseion's Device authentication reads: the username, and the
--- lower-case MD5 hex of the password.
function Settings:authHeaders()
    return {
        ["accept"] = "application/vnd.koreader.v1+json",
        ["x-auth-user"] = self:username(),
        ["x-auth-key"] = md5(self:password()),
    }
end

return Settings
