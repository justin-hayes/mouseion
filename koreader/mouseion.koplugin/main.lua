local Backfill = require("mouseion_backfill")
local Batch = require("mouseion_batch")
local Client = require("mouseion_client")
local Limits = require("mouseion_limits")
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
                text_func = function()
                    local waiting = string.format(_("Lookups waiting: %d"), self.queue:count())
                    if self.auth_refused then
                        return waiting .. _(" (username or password refused)")
                    end
                    return waiting
                end,
                keep_menu_open = true,
                enabled_func = function() return false end,
            },
            {
                text = _("Send now"),
                keep_menu_open = true,
                callback = function(touchmenu_instance)
                    self:sendNow()
                    if touchmenu_instance then
                        touchmenu_instance:updateItems()
                    end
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
    self.auth_refused = false -- the learner is about to change the credential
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
        self.queue:pushAll(events)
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

local clip = Limits.clip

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
        word = clip(word, Limits.WORD),
        selection = clip(selected and selected.text or "", Limits.SELECTION),
        context_before = clip(before or "", Limits.CONTEXT),
        context_after = clip(after or "", Limits.CONTEXT),
        looked_up_at = self.now(),
        title = props.display_title or props.title or "",
        authors = props.authors or "",
    }
end

--- KOReader's dictionary lookup. It only appends to the persisted queue and
--- schedules a send for when the reader is idle; it never touches the network
--- and never raises, so a lookup is never slowed or interrupted. It does not
--- consume the event. Vocabulary Builder's manual add (is_manual) fires it again
--- for a word already looked up, so it is not recorded twice.
function Mouseion:onWordLookedUp(word, _title, is_manual)
    if is_manual then
        return
    end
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

--- Sends the batch and removes what Mouseion settled. A refused batch is
--- split so one bad Lookup does not take the good ones with it; a Lookup it
--- refuses on its own is dropped and logged. Returns OK, REJECTED (a single
--- Lookup was dropped), UNAUTHORIZED or UNREACHABLE. Splitting stops once
--- over_budget() says so, leaving the rest of the events queued.
local function deliver(self, events, over_budget)
    local outcome = self.client:sendLookups(Batch.build(events))
    if outcome == Client.REJECTED and #events > 1 then
        for i, event in ipairs(events) do
            local single = deliver(self, { event }, over_budget)
            if single ~= Client.OK and single ~= Client.REJECTED then
                return single
            end
            if i < #events and over_budget() then
                break
            end
        end
        return Client.OK
    end
    if outcome == Client.REJECTED then
        require("logger").warn("Mouseion: dropped a lookup the server refused:", tostring(events[1].word))
        self.dropped = (self.dropped or 0) + 1
    end
    if outcome == Client.OK or outcome == Client.REJECTED then
        self.queue:remove(#events)
    end
    return outcome
end

--- Seconds to wait before the next automatic send after a network failure:
--- doubling from the first to the last, so repeated triggers do not keep
--- blocking the reader while Mouseion is unreachable.
local BACKOFF_FIRST, BACKOFF_LAST = 60, 15 * 60
--- An automatic send stops after this many seconds and goes on when the reader
--- is next idle, so a long queue or a slow server cannot hold the reader.
local FLUSH_BUDGET = 10

--- Sends the queued Lookups in batches while the network is up. An event leaves
--- the queue only once Mouseion settled its batch (accepted it, or refused
--- it for good); a network failure or a refused credential keeps it. It never asks to turn Wi-Fi on. After a network
--- failure the automatic triggers wait out a backoff; force (Send now) does not.
--- Returns the outcome, or nil when nothing was attempted.
function Mouseion:flush(force)
    if self.flushing or self.queue:count() == 0 or not self.settings:isConfigured() or not NetworkMgr:isConnected() then
        return nil
    end
    if not force and self.retry_at and self.now() < self.retry_at then
        return nil
    end
    self.flushing = true
    self.dropped = 0
    local started = self.now()
    local function over_budget()
        return not force and self.now() - started >= FLUSH_BUDGET
    end
    local outcome = Client.OK
    local ok = pcall(function()
        while self.queue:count() > 0 do
            outcome = deliver(self, self.queue:peek(BATCH_SIZE), over_budget)
            if outcome ~= Client.OK and outcome ~= Client.REJECTED then
                return
            end
            if self.queue:count() > 0 and over_budget() then
                self:scheduleFlush()
                break
            end
        end
        outcome = Client.OK
    end)
    self.flushing = false
    if not ok then
        outcome = Client.UNREACHABLE
    end
    self.auth_refused = outcome == Client.UNAUTHORIZED
    if outcome == Client.UNREACHABLE then
        self.backoff = math.min((self.backoff or BACKOFF_FIRST / 2) * 2, BACKOFF_LAST)
        self.retry_at = self.now() + self.backoff
    else
        self.backoff, self.retry_at = nil, nil
    end
    return outcome
end

--- Wi-Fi came up: a fresh chance, so the backoff is forgotten.
function Mouseion:onNetworkConnected()
    self.backoff, self.retry_at = nil, nil
    self:scheduleFlush()
end

--- The device woke up: send what is waiting once the reader is idle.
function Mouseion:onResume()
    self:scheduleFlush()
end

--- The menu's Send now: tries even during a backoff and says what happened.
function Mouseion:sendNow()
    if not self.settings:isConfigured() then
        UIManager:show(InfoMessage:new{ text = _("Enter the server address, username and password in Settings first.") })
        return
    end
    if self.queue:count() == 0 then
        UIManager:show(InfoMessage:new{ text = _("No lookups are waiting.") })
        return
    end
    if not NetworkMgr:isConnected() then
        UIManager:show(InfoMessage:new{ text = _("Wi-Fi is off. The lookups stay queued until it is on.") })
        return
    end
    local outcome = self:flush(true)
    local text
    if (outcome == Client.OK or outcome == Client.REJECTED) and (self.dropped or 0) > 0 then
        text = _("Lookups sent to Mouseion. Some were refused and dropped; see KOReader's log.")
    elseif outcome == Client.OK or outcome == Client.REJECTED then
        text = _("Lookups sent to Mouseion.")
    elseif outcome == Client.UNAUTHORIZED then
        text = _("Mouseion refused the username or password. The lookups stay queued.")
    else
        text = _("Could not reach Mouseion. The lookups stay queued.")
    end
    UIManager:show(InfoMessage:new{ text = text })
end

function Mouseion:onReaderReady()
    -- After the book is on screen: the request can wait on a slow network.
    UIManager:nextTick(function()
        self:checkForUpdate()
    end)
end

return Mouseion
