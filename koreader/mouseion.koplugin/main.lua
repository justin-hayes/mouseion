local Client = require("mouseion_client")
local InfoMessage = require("ui/widget/infomessage")
local MultiInputDialog = require("ui/widget/multiinputdialog")
local NetworkMgr = require("ui/network/manager")
local Settings = require("mouseion_settings")
local UIManager = require("ui/uimanager")
local WidgetContainer = require("ui/widget/container/widgetcontainer")
local UpdateCheck = require("mouseion_update_check")
local Version = require("mouseion_version")
local _ = require("gettext")

local Mouseion = WidgetContainer:extend{
    name = "mouseion",
    is_doc_only = false,
}

function Mouseion:init()
    self.settings = Settings:new()
    self.client = Client:new(self.settings)
    self.update_check = UpdateCheck:new(self.settings, Version)
    self.ui.menu:registerToMainMenu(self)
end

function Mouseion:addToMainMenu(menu_items)
    menu_items.mouseion = {
        text = _("Mouseion"),
        sorting_hint = "tools",
        sub_item_table = {
            {
                text = _("Settings"),
                keep_menu_open = true,
                callback = function()
                    self:showSettings()
                end,
            },
            {
                text = _("Test connection"),
                keep_menu_open = true,
                callback = function()
                    self:testConnection()
                end,
            },
            {
                text = _("Plugin version: ") .. Version,
                enabled = false,
            },
        },
    }
end

function Mouseion:showSettings()
    local dialog
    dialog = MultiInputDialog:new{
        title = _("Mouseion"),
        fields = {
            { text = self.settings:serverUrl(), hint = _("Server address, such as http://mouseion:8080") },
            { text = self.settings:username(), hint = _("Username") },
            { text = self.settings:password(), hint = _("Password"), text_type = "password" },
        },
        buttons = {
            {
                {
                    text = _("Cancel"),
                    callback = function()
                        UIManager:close(dialog)
                    end,
                },
                {
                    text = _("Save"),
                    callback = function()
                        local fields = dialog:getFields()
                        self.settings:save(fields[1], fields[2], fields[3])
                        UIManager:close(dialog)
                    end,
                },
            },
        },
    }
    UIManager:show(dialog)
    dialog:onShowKeyboard()
end

--- The text Test connection shows for an outcome of Client:checkConnection.
local function connectionMessage(outcome)
    if outcome == Client.OK then
        return _("Connected to Mouseion.")
    elseif outcome == Client.UNAUTHORIZED then
        return _("Mouseion refused the username or password.")
    end
    return _("Could not reach Mouseion. Check the server address and the network.")
end

function Mouseion:testConnection()
    if not self.settings:isConfigured() then
        UIManager:show(InfoMessage:new{ text = _("Enter the server address, username and password in Settings first.") })
        return
    end
    if not NetworkMgr:isConnected() then
        UIManager:show(InfoMessage:new{ text = connectionMessage(Client.UNREACHABLE) })
        return
    end
    local outcome, expected = self.client:checkConnection()
    UIManager:show(InfoMessage:new{ text = connectionMessage(outcome) })
    if outcome == Client.OK then
        self.update_check:recordCheck()
        self:announceUpdate(expected)
    end
end

--- Shows the update notice when the plugin is behind, at most once a day.
--- Capture and send do not depend on it.
function Mouseion:announceUpdate(expected)
    if self.update_check:shouldAnnounce(expected) then
        UIManager:show(InfoMessage:new{ text = _("Mouseion plugin update available") })
    end
end

--- Asks Mouseion for the expected version when a day has passed since the last
--- ask. Quiet when unconfigured or offline; never raises.
function Mouseion:checkForUpdate()
    if not self.settings:isConfigured() or not NetworkMgr:isConnected() or not self.update_check:due() then
        return
    end
    self.update_check:recordCheck() -- also when the server is unreachable
    local outcome, expected = self.client:checkConnection()
    if outcome == Client.OK then
        self:announceUpdate(expected)
    end
end

function Mouseion:onReaderReady()
    -- After the book is on screen: the request can wait on a slow network.
    UIManager:nextTick(function()
        self:checkForUpdate()
    end)
end

return Mouseion
