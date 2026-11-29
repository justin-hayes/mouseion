local Backfill = require("mouseion_backfill")
local Batch = require("mouseion_batch")
local Client = require("mouseion_client")
local DataStorage = require("datastorage")
local InfoMessage = require("ui/widget/infomessage")
local MultiInputDialog = require("ui/widget/multiinputdialog")
local NetworkMgr = require("ui/network/manager")
local Queue = require("mouseion_queue")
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

--- Lookups go out in batches of this many events.
local BATCH_SIZE = 50
--- Seconds after the last lookup before the queue is sent: the reader is idle.
local IDLE_SECONDS = 5

--- The clock, in Unix seconds. Specs replace it.
Mouseion.now = os.time

function Mouseion:init()
    self.settings = Settings:new()
    self.client = Client:new(self.settings)
    self.queue = Queue:new()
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
        self:backfillEarlierWords()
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
        self:backfillEarlierWords()
    end
end

--- The setting that records the backfill as done for this server and username.
function Mouseion:backfillKey()
    return "backfill_done:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- On the first successful connection for a server and username, queues the
--- words Vocabulary Builder already holds, once. A missing database or an
--- unknown schema leaves it for a later connection. Never raises.
function Mouseion:backfillEarlierWords()
    local ok = pcall(function()
        local key = self:backfillKey()
        if self.settings:readNumber(key) then
            return
        end
        local events, unmapped = Backfill.collect(DataStorage:getSettingsDir() .. "/vocabulary_builder.sqlite3")
        if not events then
            return
        end
        for _, event in ipairs(events) do
            self.queue:push(event)
        end
        -- The words are in the persisted queue now; the server drops any it has.
        self.settings:saveNumber(key, 1)
        if #events > 0 then
            self:scheduleFlush()
        end
        if unmapped > 0 then
            UIManager:show(InfoMessage:new{ text = string.format(
                _("Mouseion could not match %d earlier words to a book on this device, so they were not sent."), unmapped) })
        end
    end)
    if not ok then
        require("logger").warn("Mouseion: could not backfill earlier words")
    end
end

--- text cut to at most limit characters (UTF-8 aware), so a long selection is
--- shortened instead of refused by the server's bounds.
local function clip(text, limit)
    local count, pos = 0, 1
    while pos <= #text do
        if count == limit then
            return text:sub(1, pos - 1)
        end
        pos = pos + 1
        while text:byte(pos) and text:byte(pos) >= 128 and text:byte(pos) < 192 do
            pos = pos + 1
        end
        count = count + 1
    end
    return text
end

--- The event for the word the learner just looked up, or nil when it is not
--- worth sending: not an EPUB, or no partial MD5 in the document settings.
function Mouseion:captureLookup(word)
    local document = self.ui.document
    local file = document and document.file
    if type(word) ~= "string" or word == "" or type(file) ~= "string" or not file:lower():match("%.epub$") then
        return nil
    end
    local digest = self.ui.doc_settings and self.ui.doc_settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    local highlight = self.ui.highlight
    local before, after
    if highlight then
        before, after = highlight:getSelectedWordContext(15)
    end
    local selected = highlight and highlight.selected_text
    local props = self.ui.doc_props or {}
    return {
        digest = digest,
        word = clip(word, 256),
        selection = clip(selected and selected.text or "", 1024),
        context_before = clip(before or "", 2048),
        context_after = clip(after or "", 2048),
        looked_up_at = self.now(),
        title = props.display_title or props.title or "",
        authors = props.authors or "",
    }
end

--- KOReader's dictionary lookup. It only appends to the persisted queue and
--- schedules a send for when the reader is idle; it never touches the network
--- and never raises, so a lookup is never slowed or interrupted. It does not
--- consume the event.
function Mouseion:onWordLookedUp(word)
    local ok = pcall(function()
        local event = self:captureLookup(word)
        if event then
            self.queue:push(event)
            self:scheduleFlush()
        end
    end)
    if not ok then
        require("logger").warn("Mouseion: could not queue a lookup")
    end
end

--- Sends the queue once the reader has been idle for a few seconds.
function Mouseion:scheduleFlush()
    self.flush_callback = self.flush_callback or function()
        self:flush()
    end
    UIManager:unschedule(self.flush_callback)
    UIManager:scheduleIn(IDLE_SECONDS, self.flush_callback)
end

--- Sends the queued Lookups in batches while the network is up. An event leaves
--- the queue only once Mouseion accepted its batch; anything else keeps it. It
--- never asks to turn Wi-Fi on.
function Mouseion:flush()
    if self.flushing or not self.settings:isConfigured() or not NetworkMgr:isConnected() then
        return
    end
    self.flushing = true
    pcall(function()
        while self.queue:count() > 0 do
            local events = self.queue:peek(BATCH_SIZE)
            if self.client:sendLookups(Batch.build(events)) ~= Client.OK then
                return
            end
            self.queue:remove(#events)
        end
    end)
    self.flushing = false
end

function Mouseion:onReaderReady()
    -- After the book is on screen: the request can wait on a slow network.
    UIManager:nextTick(function()
        self:checkForUpdate()
    end)
end

return Mouseion
