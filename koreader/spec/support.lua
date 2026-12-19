-- Stubs for the KOReader modules the plugin requires, so the specs run under a
-- plain LuaJIT. install() resets every stub, so each spec starts clean.
local Support = {}

local json = require("dkjson")

function Support.install()
    local stubs = { requests = {}, shown = {}, settings_files = {}, md5_by_path = {} }

    -- A LuaSettings that remembers what was written to each path.
    local LuaSettings = {}
    LuaSettings.__index = LuaSettings
    function LuaSettings:open(path)
        local file = stubs.settings_files[path] or { data = {}, flushed = 0 }
        stubs.settings_files[path] = file
        return setmetatable({ file = file }, self)
    end
    function LuaSettings:readSetting(key) return self.file.data[key] end
    function LuaSettings:saveSetting(key, value) self.file.data[key] = value end
    function LuaSettings:flush() self.file.flushed = self.file.flushed + 1 end

    -- socket.http: the next response is set per test.
    stubs.response = { body = "{}", code = 200 }
    local http = {}
    function http.request(req)
        table.insert(stubs.requests, req)
        if req.source then
            local chunks = {}
            for chunk in req.source do table.insert(chunks, chunk) end
            req.sent_body = table.concat(chunks)
        end
        if stubs.response.fail then
            return nil, stubs.response.fail
        end
        req.sink(stubs.response.body)
        return 1, stubs.response.code
    end

    stubs.connected = true
    -- scheduleIn records the callback instead of running it; specs run it when the
    -- "idle" delay has passed.
    stubs.scheduled = {}
    local UIManager = { nextTick = function(_, fn) fn() end,
        scheduleIn = function(_, seconds, fn) table.insert(stubs.scheduled, { seconds = seconds, fn = fn }) end,
        unschedule = function(_, fn)
            for i = #stubs.scheduled, 1, -1 do
                if stubs.scheduled[i].fn == fn then table.remove(stubs.scheduled, i) end
            end
        end, show = function(_, widget) table.insert(stubs.shown, widget) end, close = function() end }
    local InfoMessage = { new = function(_, args) return args end }

    package.loaded["datastorage"] = { getSettingsDir = function() return "/settings" end }
    package.loaded["luasettings"] = LuaSettings
    -- "password" is MD5 5f4dcc3b5aa765d61d8327deb882cf99.
    package.loaded["ffi/sha2"] = { md5 = function(text)
        assert(text == "password", "only the test password is stubbed, got " .. tostring(text))
        return "5f4dcc3b5aa765d61d8327deb882cf99"
    end }
    package.loaded["ltn12"] = {
        sink = { table = function(t) return function(chunk) if chunk then table.insert(t, chunk) end return 1 end end },
        source = { string = function(text) return function() local chunk = text text = nil return chunk end end },
    }
    stubs.warnings = {}
    stubs.infos = {}
    package.loaded["logger"] = {
        warn = function(...) table.insert(stubs.warnings, table.concat({ ... }, " ")) end,
        info = function(...) table.insert(stubs.infos, table.concat({ ... }, " ")) end,
    }
    package.loaded["util"] = { partialMD5 = function(path) return stubs.md5_by_path[path] end }
    package.loaded["socket.http"] = http
    stubs.timeouts = {}
    package.loaded["socketutil"] = {
        set_timeout = function(_, block, total) table.insert(stubs.timeouts, { block = block, total = total }) end,
        reset_timeout = function() end,
    }
    package.loaded["json"] = json
    package.loaded["gettext"] = function(text) return text end
    package.loaded["ui/uimanager"] = UIManager
    package.loaded["ui/widget/infomessage"] = InfoMessage
    package.loaded["ui/network/manager"] = { isConnected = function() return stubs.connected end,
        -- Turning Wi-Fi on is never the plugin's call; a spec fails if it asks.
        beforeWifiAction = function() error("asked to turn Wi-Fi on") end,
        promptWifi = function() error("asked to turn Wi-Fi on") end,
        turnOnWifiAndWaitForConnection = function() error("asked to turn Wi-Fi on") end }
    -- The settings dialog returns what the learner "typed", set per test.
    stubs.dialog_fields = {}
    package.loaded["ui/widget/multiinputdialog"] = { new = function(_, args)
        args.getFields = function() return stubs.dialog_fields end
        args.onShowKeyboard = function() end
        return args
    end }
    package.loaded["ui/widget/container/widgetcontainer"] = { extend = function(_, t) return setmetatable(t, { __index = {} }) end }

    for _, name in ipairs({ "mouseion_client", "mouseion_settings", "mouseion_codec", "mouseion_version", "mouseion_update_check", "mouseion_queue", "mouseion_batch", "mouseion_limits", "mouseion_readspans", "mouseion_bookstatus", "mouseion_backfill", "mouseion_highlights", "mouseion_highlights_backfill", "mouseion_sidecar", "mouseion_statistics", "mouseion_language", "main", "apps/reader/modules/readertypography" }) do
        package.loaded[name] = nil
    end
    return stubs
end

return Support
