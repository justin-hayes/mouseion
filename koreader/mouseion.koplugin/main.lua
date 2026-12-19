local Backfill = require("mouseion_backfill")
local Batch = require("mouseion_batch")
local BookStatus = require("mouseion_bookstatus")
local Client = require("mouseion_client")
local Highlights = require("mouseion_highlights")
local HighlightsBackfill = require("mouseion_highlights_backfill")
local Language = require("mouseion_language")
local Limits = require("mouseion_limits")
local DataStorage = require("datastorage")
local InfoMessage = require("ui/widget/infomessage")
local MultiInputDialog = require("ui/widget/multiinputdialog")
local NetworkMgr = require("ui/network/manager")
local Queue = require("mouseion_queue")
local ReadSpans = require("mouseion_readspans")
local Settings = require("mouseion_settings")
local Statistics = require("mouseion_statistics")
local UIManager = require("ui/uimanager")
local WidgetContainer = require("ui/widget/container/widgetcontainer")
local UpdateCheck = require("mouseion_update_check")
local Version = require("mouseion_version")
local util = require("util")
local _ = require("gettext")

local Mouseion = WidgetContainer:extend{
    name = "mouseion",
    is_doc_only = false,
}

--- Lookups go out in batches of this many events.
local BATCH_SIZE = 50
--- Seconds after the last lookup before the queue is sent: the reader is idle.
local IDLE_SECONDS = 5
--- Highlights go out in batches of this many events, so a batch of long
--- passages stays within the server's body cap.
local HIGHLIGHT_BATCH_SIZE = 25
--- Page visits go out in batches of this many.
local STATISTICS_BATCH_SIZE = 500
--- Read spans go out in batches of this many.
local READ_SPAN_BATCH_SIZE = 200
--- Book statuses go out in batches of this many, the server's most per batch.
local BOOK_STATUS_BATCH_SIZE = 200

Language.registerGreekAlias()

--- The clock, in Unix seconds. Specs replace it.
Mouseion.now = os.time

function Mouseion:init()
    self.settings = Settings:new()
    self.client = Client:new(self.settings)
    self.queue = Queue:new()
    self.update_check = UpdateCheck:new(self.settings, Version)
    self.read_spans = ReadSpans:new(self.ui, function() return self.now() end)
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
                    local waiting = string.format(_("Waiting to send: %d"), self.queue:count())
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
            { text = self.settings:serverUrl(), hint = _("Server address, such as https://mouseion.example.ts.net") },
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
        self:backfillHighlights()
        self:backfillBookStatuses()
        self:startStatisticsCursor()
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
        self:backfillHighlights()
        self:backfillBookStatuses()
        self:startStatisticsCursor()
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

--- Runs each item one per scheduled tick, so a long backfill does not hold the
--- reader, and calls done once the last one is handled. A tick that raises is
--- logged with failure and the run goes on. Never raises.
local function stepThrough(items, tick, done, failure)
    local index = 0
    local function step()
        local ok = pcall(function()
            index = index + 1
            tick(items[index])
        end)
        if not ok then
            require("logger").warn(failure)
        end
        if index < #items then
            UIManager:scheduleIn(0, step)
        else
            done()
        end
    end
    if #items == 0 then
        done()
    else
        UIManager:scheduleIn(0, step)
    end
end

--- The setting that records the Highlights backfill as done for this server and
--- username.
function Mouseion:highlightsBackfillKey()
    return "highlights_backfill_done:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- On the first successful connection for a server and username, queues the
--- Highlights in the settings files of the EPUBs KOReader remembers, once. The
--- files are read as data, never run, one book per scheduled tick so the reader
--- stays responsive; the once-only flag is recorded when every book is done.
--- Never raises.
function Mouseion:backfillHighlights()
    if self.highlights_backfilling then
        return
    end
    local ok = pcall(function()
        local key = self:highlightsBackfillKey()
        if self.settings:readNumber(key) then
            return
        end
        local files = HighlightsBackfill.books()
        if not files then
            return
        end
        self.highlights_backfilling = true
        local seen = {}
        stepThrough(files, function(file)
            local snapshot = self.settings:readTable(self:highlightsKey()) or {}
            local refused = self.settings:readTable(self:highlightsRefusedKey()) or {}
            local queued = Highlights.queuedKeys(self.queue:peek(self.queue:count()))
            local events = HighlightsBackfill.bookHighlights(file, snapshot, queued, seen, refused)
            -- The Highlights are in the persisted queue now; the server upserts by key.
            if #events > 0 then
                self.queue:pushAll(events)
                self:scheduleFlush()
            end
        end, function()
            self.highlights_backfilling = false
            self.settings:saveNumber(key, 1)
        end, "Mouseion: could not backfill earlier Highlights")
    end)
    if not ok then
        self.highlights_backfilling = false
        require("logger").warn("Mouseion: could not backfill earlier Highlights")
    end
end

--- The setting that records the Book status backfill as done for this server and
--- username.
function Mouseion:bookStatusBackfillKey()
    return "book_status_backfill_done:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- On the first successful connection for a server and username, queues the
--- status every EPUB in KOReader's reading history holds, marked as a backfill,
--- once. The files are read as data, never run, one book per scheduled tick so
--- the reader stays responsive; the cache is filled as it goes, so a restarted
--- plugin does not queue them again, and the once-only flag is recorded when
--- every book is done. Never raises.
function Mouseion:backfillBookStatuses()
    if self.book_status_backfilling then
        return
    end
    local ok = pcall(function()
        local key = self:bookStatusBackfillKey()
        if self.settings:readNumber(key) then
            return
        end
        local entries = HighlightsBackfill.history()
        if not entries then
            return
        end
        self.book_status_backfilling = true
        -- The open Book's status comes from its live settings in
        -- queueBookStatuses. Its sidecar may still hold the previous status
        -- until KOReader flushes it, so the backfill leaves that digest out.
        local open = self.ui.document and self.ui.doc_settings
            and self.ui.doc_settings:readSetting("partial_md5_checksum")
        -- Several files can share one digest, so the first file's status wins,
        -- as in the file-browser sweep.
        local seen = {}
        stepThrough(entries, function(entry)
            local event = BookStatus.sidecarEvent(entry.file, self.now(), BookStatus.openedDate(entry.time))
            if not event or event.digest == open or seen[event.digest] then
                return
            end
            seen[event.digest] = true
            local snapshot = self.settings:readTable(self:bookStatusKey()) or {}
            if BookStatus.changed(snapshot, event) then
                event.backfill = true
                self.queue:push(event)
                -- The event is in the persisted queue now, and the cache
                -- holds its state, so a restart does not queue it again.
                self.settings:saveTable(self:bookStatusKey(), BookStatus.remember(snapshot, { event }))
                self:scheduleFlush()
            end
        end, function()
            self.book_status_backfilling = false
            self.settings:saveNumber(key, 1)
        end, "Mouseion: could not backfill a Book status")
    end)
    if not ok then
        self.book_status_backfilling = false
        require("logger").warn("Mouseion: could not backfill Book statuses")
    end
end

--- The setting that holds the statistics cursor for this server and username:
--- { rowid, digest, page, start } of the last Page visit row Mouseion settled.
function Mouseion:statisticsKey()
    return "statistics_cursor:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- KOReader's statistics database, which the plugin only ever reads.
local function statisticsPath()
    return DataStorage:getSettingsDir() .. "/statistics.sqlite3"
end

--- On the first successful connection for a server and username, starts the
--- statistics cursor at rowid 0, so the whole statistics history is sent in
--- batches (the backfill) and a flush is scheduled for it. A missing or unknown
--- database leaves it for a later connection. Never raises.
function Mouseion:startStatisticsCursor()
    if self:ensureStatisticsCursor() then
        self:scheduleFlush()
    end
end

--- Makes sure the statistics cursor exists for this server and username,
--- starting it at rowid 0 when it does not, so a flush after an upgrade or a
--- first connection does not wait for the once-a-day update check. Returns
--- whether a cursor exists afterwards. A missing or unknown database leaves it
--- for later. Never raises.
function Mouseion:ensureStatisticsCursor()
    local ok, started = pcall(function()
        local key = self:statisticsKey()
        if self.settings:readTable(key) then
            return true
        end
        -- highestRowid is nil only when the database cannot be read (0 when empty).
        if Statistics.highestRowid(statisticsPath()) then
            self.settings:saveTable(key, { rowid = 0 })
            return true
        end
        return false
    end)
    if not ok then
        require("logger").warn("Mouseion: could not start the statistics cursor")
        return false
    end
    return started
end

local clip = Limits.clip

--- The partial MD5 of the open document when it is an EPUB, or nil.
function Mouseion:epubDigest()
    local document = self.ui.document
    local file = document and document.file
    if type(file) ~= "string" or not file:lower():match("%.epub$") then
        return nil
    end
    local digest = self.ui.doc_settings and self.ui.doc_settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    return digest
end

--- The event for the word the learner just looked up, or nil when it is not
--- worth sending: not an EPUB, or no partial MD5 in the document settings.
function Mouseion:captureLookup(word)
    if type(word) ~= "string" or word == "" then
        return nil
    end
    local digest = self:epubDigest()
    if not digest then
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
        kind = "lookup",
        digest = digest,
        word = clip(word, Limits.WORD),
        selection = clip(selected and selected.text or "", Limits.SELECTION),
        context_before = clip(before or "", Limits.CONTEXT),
        context_after = clip(after or "", Limits.CONTEXT),
        looked_up_at = self.now(),
        title = clip(props.display_title or props.title or "", Limits.TITLE),
        authors = clip(props.authors or "", Limits.TITLE),
    }
end

--- The Highlight events a document's annotations make (an upsert for each new
--- or changed one, a delete for each one gone), or nil when the open
--- document is not an EPUB with a partial MD5 in its settings.
function Mouseion:captureHighlights()
    local document = self.ui.document
    local file = document and document.file
    if type(file) ~= "string" or not file:lower():match("%.epub$") then
        return nil
    end
    local digest = self.ui.doc_settings and self.ui.doc_settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    local props = self.ui.doc_props or {}
    local info = { digest = digest, title = props.display_title or props.title or "", authors = props.authors or "" }
    local annotations = self.ui.annotation and self.ui.annotation.annotations
    local snapshot = (self.settings:readTable(self:highlightsKey()) or {})[digest]
    local refused = (self.settings:readTable(self:highlightsRefusedKey()) or {})[digest]
    local queued = Highlights.queuedKeys(self.queue:peek(self.queue:count()))
    if type(annotations) ~= "table" then
        return nil
    end
    -- Until the reader is ready the annotation list may not be loaded yet, so an
    -- empty one proves nothing: no deletes then. After it, a Highlight removed
    -- (even the last) is a delete.
    return Highlights.reconcile(annotations, info, snapshot, queued, refused, self.highlights_loaded == true)
end

--- The key the states of Highlights the server refused are kept under, per
--- server and username.
function Mouseion:highlightsRefusedKey()
    return "highlights_refused:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- The key the snapshot of sent Highlights is kept under: per server and
--- username, as the statistics cursor is.
function Mouseion:highlightsKey()
    return "highlights_snapshot:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- The key the last status queued for each Document digest is kept under, per
--- server and username, as the Highlights snapshot is.
function Mouseion:bookStatusKey()
    return "book_status_snapshot:" .. self.settings:serverUrl() .. "|" .. self.settings:username()
end

--- The Book status event for the open document, or nil when it is not an EPUB
--- with a partial MD5 digest, or its summary holds a status Mouseion does not
--- take. A summary with no status is Reading, dated by the Book's last open in
--- KOReader's reading history.
function Mouseion:captureBookStatus()
    local document = self.ui.document
    local file = document and document.file
    if type(file) ~= "string" or not file:lower():match("%.epub$") then
        return nil
    end
    local digest = self.ui.doc_settings and self.ui.doc_settings:readSetting("partial_md5_checksum")
    if type(digest) ~= "string" or digest == "" then
        return nil
    end
    local props = self.ui.doc_props or {}
    return BookStatus.event({
        digest = digest,
        title = props.display_title or props.title or "",
        authors = props.authors or "",
    }, self.ui.doc_settings:readSetting("summary"), self.now(),
        BookStatus.openedDate(HighlightsBackfill.lastOpen(file)))
end

--- Records the open document's Book status when it changed since the last one
--- queued, appending it to the persisted queue and scheduling a send for when
--- the reader is idle. It never touches the network and never raises, so
--- marking a status is never slowed.
function Mouseion:queueBookStatuses()
    local ok = pcall(function()
        local event = self:captureBookStatus()
        if not event then
            return
        end
        local key = self:bookStatusKey()
        local snapshot = self.settings:readTable(key) or {}
        if BookStatus.changed(snapshot, event) then
            self.queue:push(event)
            -- The event is in the persisted queue now, so an unchanged status is
            -- not queued again even if the send is delayed.
            self.settings:saveTable(key, BookStatus.remember(snapshot, { event }))
            self:scheduleFlush()
        end
    end)
    if not ok then
        require("logger").warn("Mouseion: could not queue a Book status")
    end
end

--- Finds the Book status KOReader's file browser changed without opening the
--- book: sweeps the reading history's sidecars, queues each status the cache
--- does not hold and schedules a send for when the reader is idle. Before the
--- first-run backfill for this server and username has run, the same trigger
--- runs that backfill instead, so the history's statuses are sent as backfill
--- reports the server de-duplicates rather than as live ones. It never touches
--- the network and never raises, so a trigger is never slowed.
function Mouseion:sweepBookStatuses()
    local ok = pcall(function()
        if not self.settings:readNumber(self:bookStatusBackfillKey()) then
            self:backfillBookStatuses()
            return
        end
        -- The open Book's status comes from its live settings in
        -- queueBookStatuses. Its sidecar may still hold the previous status
        -- until KOReader flushes it, so the sweep leaves that digest out.
        local open = self.ui.document and self.ui.doc_settings
            and self.ui.doc_settings:readSetting("partial_md5_checksum")
        local key = self:bookStatusKey()
        local snapshot = self.settings:readTable(key) or {}
        local events = BookStatus.sweep(snapshot, self.now(), open)
        if not events or #events == 0 then
            return
        end
        self.queue:pushAll(events)
        -- The events are in the persisted queue now, so an unchanged status is
        -- not queued again even if the send is delayed.
        self.settings:saveTable(key, BookStatus.remember(snapshot, events))
        self:scheduleFlush()
    end)
    if not ok then
        require("logger").warn("Mouseion: could not sweep Book statuses")
    end
end

--- Diff the open document's Highlights against the snapshot and append an
--- upsert for each new or changed one to the persisted queue, scheduling a send
--- for when the reader is idle. It never touches the network and never raises,
--- so highlighting is never slowed.
function Mouseion:queueHighlights()
    local ok = pcall(function()
        local events = self:captureHighlights()
        if events and #events > 0 then
            self.queue:pushAll(events)
            self:scheduleFlush()
        end
    end)
    if not ok then
        require("logger").warn("Mouseion: could not queue a highlight")
    end
end

--- A Highlight was made, edited or removed. It does not consume the event.
function Mouseion:onAnnotationsModified()
    self:queueHighlights()
end

--- Runs one of the recorder's transitions and queues the Read span it ends, if
--- any, scheduling a send for when the reader is idle. It never touches the
--- network and never raises, so a page turn is never slowed.
function Mouseion:recordReadSpan(action)
    local ok = pcall(function()
        local event = self.read_spans[action](self.read_spans)
        if event then
            self.queue:push(event)
            self:scheduleFlush()
        end
    end)
    if not ok then
        require("logger").warn("Mouseion: could not record a Read span")
    end
end

--- Whether the reader shows text a Read span can record: ReaderPaging for a
--- fixed-layout document, or ReaderRolling for a reflowable one in either its
--- page or scroll view mode. A two-column spread is drawn inside the same
--- full-screen rectangle, so its right column is part of the span already.
local function readable(ui)
    return (ui.paging or ui.rolling) and true or false
end

--- The page changed or was redrawn: the digest is refreshed first, since a page
--- event can arrive before ReaderReady when KOReader restores position, then the
--- recorder keeps one span for the screen. It does not consume the event.
function Mouseion:onPageUpdate()
    self:refreshDocumentDigest()
    if readable(self.ui) then
        self:recordReadSpan("pageChanged")
    end
end

--- The text scrolled. Scroll mode emits this and often a PageUpdate for the same
--- movement; the digest is refreshed first, then both go through the recorder,
--- which keys on the text on screen, so the pair opens one span. It does not
--- consume the event.
function Mouseion:onPosUpdate()
    self:refreshDocumentDigest()
    if readable(self.ui) then
        self:recordReadSpan("pageChanged")
    end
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
        self:flushStatistics()
    end
    UIManager:unschedule(self.flush_callback)
    UIManager:scheduleIn(IDLE_SECONDS, self.flush_callback)
end

--- The endpoints an event can go to: how to recognise one, the client call that
--- sends its batch, the batch builder, and the most one batch holds. Lookups
--- catch every event the other kinds do not.
local DISPATCH = {
    highlights = {
        matches = Highlights.isHighlightEvent,
        build = Batch.buildHighlights,
        send = function(client, batch) return client:sendHighlights(batch) end,
        limit = HIGHLIGHT_BATCH_SIZE,
    },
    read_spans = {
        matches = ReadSpans.isEvent,
        build = Batch.buildReadSpans,
        send = function(client, batch) return client:sendReadSpans(batch) end,
        limit = READ_SPAN_BATCH_SIZE,
    },
    book_statuses = {
        matches = BookStatus.isEvent,
        build = Batch.buildBookStatuses,
        send = function(client, batch) return client:sendBookStatuses(batch) end,
        limit = BOOK_STATUS_BATCH_SIZE,
    },
    lookups = {
        build = Batch.build,
        send = function(client, batch) return client:sendLookups(batch) end,
        limit = BATCH_SIZE,
    },
}

--- The endpoint an event goes to.
local function kindOf(event)
    for kind, dispatch in pairs(DISPATCH) do
        if dispatch.matches and dispatch.matches(event) then
            return kind
        end
    end
    return "lookups"
end

--- Splits a refused batch and sends each event on its own, so one bad Lookup
--- does not take the good ones with it. Stops once over_budget() says so.
local deliver
local function deliverSplit(self, events, over_budget)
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

--- Logs and drops the one event the server refused on its own, remembering a
--- refused Highlight's state so it is not queued again unchanged.
local function dropRejected(self, event, highlights)
    require("logger").warn("Mouseion: dropped an event the server refused:",
        tostring(event.word or event.key or event.start_xpointer or event.status))
    self.dropped = (self.dropped or 0) + 1
    if highlights and event.kind == Highlights.UPSERT then
        -- Remember the refused state, so the unchanged Highlight is not
        -- queued again at every close; a changed one is sent anew.
        local refusedKey = self:highlightsRefusedKey()
        self.settings:saveTable(refusedKey, Highlights.refuse(self.settings:readTable(refusedKey) or {}, event))
    end
end

--- Moves the snapshot for the Highlights the server accepted.
local function acceptHighlights(self, events)
    -- The snapshot moves only for what Mouseion accepted.
    local key, refusedKey = self:highlightsKey(), self:highlightsRefusedKey()
    self.settings:saveTable(key, Highlights.accept(self.settings:readTable(key) or {}, events))
    self.settings:saveTable(refusedKey, Highlights.clearRefused(self.settings:readTable(refusedKey) or {}, events))
end

--- Sends the batch and removes what Mouseion settled. A refused batch is
--- split so one bad Lookup does not take the good ones with it; a Lookup it
--- refuses on its own is dropped and logged. Returns OK, REJECTED (a single
--- Lookup was dropped), UNAUTHORIZED or UNREACHABLE. Splitting stops once
--- over_budget() says so, leaving the rest of the events queued.
function deliver(self, events, over_budget)
    local kind = kindOf(events[1])
    local highlights = kind == "highlights"
    local outcome = DISPATCH[kind].send(self.client, DISPATCH[kind].build(events))
    if outcome == Client.REJECTED and #events > 1 then
        return deliverSplit(self, events, over_budget)
    end
    if outcome == Client.REJECTED then
        dropRejected(self, events[1], highlights)
    end
    if highlights and outcome == Client.OK then
        acceptHighlights(self, events)
    end
    if outcome == Client.OK or outcome == Client.REJECTED then
        self.queue:remove(#events)
    end
    return outcome
end

--- The first events of the queue that go to one endpoint: Lookups, Highlight
--- upserts and deletes (mixed, in queue order), Read spans or Book statuses, at
--- most a batch of them.
local function nextRun(queue)
    local first = queue:peek(READ_SPAN_BATCH_SIZE)
    local run = {}
    local kind = first[1] and kindOf(first[1])
    for _, event in ipairs(first) do
        if kindOf(event) ~= kind or #run >= DISPATCH[kind].limit then
            break
        end
        table.insert(run, event)
    end
    return run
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
            outcome = deliver(self, nextRun(self.queue), over_budget)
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
    self:settleBackoff(outcome)
    return outcome
end

--- Waits out a backoff after a network failure and forgets it otherwise.
function Mouseion:settleBackoff(outcome)
    if outcome == Client.UNREACHABLE then
        self.backoff = math.min((self.backoff or BACKOFF_FIRST / 2) * 2, BACKOFF_LAST)
        self.retry_at = self.now() + self.backoff
    else
        self.backoff, self.retry_at = nil, nil
    end
end

--- Moves the statistics cursor past the rows Mouseion settled.
local function advanceStatisticsCursor(self, cursor)
    if cursor then
        self.settings:saveTable(self:statisticsKey(), cursor)
    end
end

--- Splits a refused batch in half and sends each half, returning "paused" when
--- over_budget() says to stop first: what is left is read again later.
local deliverStatistics
local function deliverStatisticsSplit(self, visits, last, over_budget)
    local middle = math.floor(#visits / 2)
    local first, second = {}, {}
    for i, visit in ipairs(visits) do
        table.insert(i <= middle and first or second, visit)
    end
    if over_budget() then
        return "paused"
    end
    local single = deliverStatistics(self, first, first[#first].cursor, over_budget)
    if single ~= Client.OK and single ~= Client.REJECTED then
        return single
    end
    if over_budget() then
        return "paused"
    end
    single = deliverStatistics(self, second, last, over_budget)
    if single ~= Client.OK and single ~= Client.REJECTED then
        return single
    end
    return Client.OK
end

--- Sends the visits, and moves the cursor to `last` once Mouseion settled them
--- (accepted, or refused for good). A refused batch is split so one bad visit
--- does not take the good ones with it; a visit it refuses on its own is dropped
--- and logged. Returns OK, REJECTED (a single visit was dropped), UNAUTHORIZED or
--- UNREACHABLE; the cursor stays put for the last two. It returns "paused" when
--- over_budget() says so while splitting: what is left is read again later.
function deliverStatistics(self, visits, last, over_budget)
    local outcome = self.client:sendPageVisits(Batch.buildPageVisits(visits))
    if outcome == Client.REJECTED and #visits > 1 then
        return deliverStatisticsSplit(self, visits, last, over_budget)
    end
    if outcome == Client.REJECTED then
        require("logger").warn("Mouseion: dropped a page visit the server refused")
        self.dropped_visits = (self.dropped_visits or 0) + 1
    end
    if outcome == Client.OK or outcome == Client.REJECTED then
        advanceStatisticsCursor(self, last)
    end
    return outcome
end

--- Reads the Page visits KOReader's statistics hold past the cursor and sends
--- them in batches while the network is up. The statistics database is the queue:
--- the cursor moves only once Mouseion settled a batch, so a network failure or a
--- refused credential resends the same rows. Rows that cannot be sent (no md5,
--- not an EPUB, outside the server's bounds) are skipped and counted in the log.
--- It never runs inside a page turn and never asks to turn Wi-Fi on. Returns the
--- outcome, or nil when nothing was attempted.
function Mouseion:flushStatistics(force)
    if self.flushing_statistics or not self.settings:isConfigured() or not NetworkMgr:isConnected() then
        return nil
    end
    if not self:ensureStatisticsCursor() then
        return nil
    end
    if not force and self.retry_at and self.now() < self.retry_at then
        return nil
    end
    self.flushing_statistics = true
    self.dropped_visits = 0
    local started = self.now()
    local outcome
    local history = {}
    -- Send now also stops at the budget and goes on in later flushes, so a long
    -- history never holds KOReader; only the backoff is skipped.
    local function over_budget()
        return self.now() - started >= FLUSH_BUDGET
    end
    local ok = pcall(function()
        local start = self.settings:readTable(self:statisticsKey())
        if start.rowid > 0 and Statistics.cursorIntact(statisticsPath(), start) == false then
            -- The learner reset the statistics: the row at the cursor is gone or
            -- another row reuses its rowid. Send it all again; the server counts
            -- each visit once. What Mouseion already holds stays.
            self.settings:saveTable(self:statisticsKey(), { rowid = 0 })
        end
        while true do
            local cursor = self.settings:readTable(self:statisticsKey())
            local chunk = Statistics.read(statisticsPath(), cursor.rowid, STATISTICS_BATCH_SIZE, history)
            if not chunk or chunk.scanned == 0 then
                return
            end
            local skipped = chunk.skipped
            if skipped.no_md5 + skipped.not_epub + skipped.invalid > 0 then
                require("logger").warn(string.format("Mouseion: skipped %d statistics rows without an md5, %d of other documents and %d invalid",
                    skipped.no_md5, skipped.not_epub, skipped.invalid))
            end
            if #chunk.visits == 0 then
                advanceStatisticsCursor(self, chunk.last)
            else
                outcome = deliverStatistics(self, chunk.visits, chunk.last, over_budget)
                if outcome == "paused" then
                    outcome = nil
                    self:scheduleFlush()
                    return
                end
                if outcome ~= Client.OK and outcome ~= Client.REJECTED then
                    return
                end
            end
            if chunk.scanned < STATISTICS_BATCH_SIZE then
                return
            end
            if over_budget() then
                self:scheduleFlush()
                return
            end
        end
    end)
    self.flushing_statistics = false
    if not ok then
        outcome = Client.UNREACHABLE
    end
    if outcome == Client.REJECTED then
        outcome = Client.OK
    end
    if outcome then
        self.auth_refused = outcome == Client.UNAUTHORIZED
        self:settleBackoff(outcome)
    end
    return outcome
end

--- Wi-Fi came up: a fresh chance, so the backoff is forgotten, and Book
--- statuses are checked since marking one is not broadcast.
function Mouseion:onNetworkConnected()
    self.backoff, self.retry_at = nil, nil
    self:queueBookStatuses()
    self:sweepBookStatuses()
    self:scheduleFlush()
end

--- The device woke up: the ongoing Read span starts again, Book statuses are
--- checked, and what is waiting is sent once the reader is idle.
function Mouseion:onResume()
    if readable(self.ui) then
        self:recordReadSpan("resume")
    end
    self:queueBookStatuses()
    self:sweepBookStatuses()
    self:scheduleFlush()
end

--- A document closed: its Book status is read before it goes, and KOReader
--- writes its statistics rows on close, so read them once the reader has been
--- idle for a few seconds, not now.
function Mouseion:onCloseDocument()
    -- A text edit is not broadcast, so closing is when it is found.
    self:queueHighlights()
    self:queueBookStatuses()
    self:recordReadSpan("documentClosed")
    self:scheduleFlush()
end

--- The device is going to sleep: the open Read span ends, the Book's status is
--- checked, and KOReader writes its statistics rows now, so send them shortly
--- after, once the reader is idle.
function Mouseion:onSuspend()
    self:queueHighlights()
    self:queueBookStatuses()
    self:recordReadSpan("suspend")
    self:scheduleFlush()
end

--- The message Send now shows for what the flushes settled.
local function sendNowText(lookups_outcome, outcome, dropped)
    if lookups_outcome == nil and outcome == Client.OK then
        return _("Reading statistics sent to Mouseion.")
    elseif (outcome == Client.OK or outcome == Client.REJECTED) and dropped > 0 then
        return _("Lookups sent to Mouseion. Some were refused and dropped; see KOReader's log.")
    elseif outcome == Client.OK or outcome == Client.REJECTED then
        return _("Lookups sent to Mouseion.")
    elseif outcome == Client.UNAUTHORIZED then
        return _("Mouseion refused the username or password. What is waiting stays queued.")
    end
    return _("Could not reach Mouseion. What is waiting stays queued.")
end

--- The menu's Send now: checks the open Book's and every remembered Book's
--- status, tries even during a backoff and says what happened.
function Mouseion:sendNow()
    if not self.settings:isConfigured() then
        UIManager:show(InfoMessage:new{ text = _("Enter the server address, username and password in Settings first.") })
        return
    end
    self:queueBookStatuses()
    self:sweepBookStatuses()
    if self.queue:count() == 0 and not self:ensureStatisticsCursor() then
        UIManager:show(InfoMessage:new{ text = _("No lookups are waiting.") })
        return
    end
    if not NetworkMgr:isConnected() then
        UIManager:show(InfoMessage:new{ text = _("Wi-Fi is off. What is waiting stays queued until it is on.") })
        return
    end
    local lookups_outcome = self:flush(true)
    local statistics_outcome = self:flushStatistics(true)
    local outcome = lookups_outcome
    if outcome == nil or statistics_outcome == Client.UNAUTHORIZED or statistics_outcome == Client.UNREACHABLE then
        outcome = statistics_outcome
    end
    if outcome == nil then
        UIManager:show(InfoMessage:new{ text = _("No lookups are waiting.") })
        return
    end
    local text = sendNowText(lookups_outcome, outcome, self.dropped or 0)
    UIManager:show(InfoMessage:new{ text = text })
end

--- A Document digest safe to name in a log line: lower-case hex as ADR 0142
--- records it. Anything else is labelled invalid, so malformed settings cannot
--- echo a title, path or other text.
local function logDigest(value)
    if type(value) == "string" and value:match("^[0-9a-f]+$") then
        return value
    end
    return "invalid"
end

--- Recomputes the open Document's partial MD5 and, when the document settings
--- hold a different digest, replaces and flushes it so later reports and
--- KOReader's progress sync name the file on the device. A missing saved digest
--- is left to KOReader, and a file whose digest cannot be computed is left
--- alone. Runs once per document and settings pair, so repeated reader events
--- do not recompute or rewrite it. Never raises.
function Mouseion:refreshDocumentDigest()
    local ok = pcall(function()
        local document = self.ui.document
        local file = document and document.file
        local doc_settings = self.ui.doc_settings
        if type(file) ~= "string" or not doc_settings then
            return
        end
        local checked = self.digest_checked
        if checked and checked.file == file and checked.doc_settings == doc_settings then
            return
        end
        self.digest_checked = { file = file, doc_settings = doc_settings }
        local saved = doc_settings:readSetting("partial_md5_checksum")
        if type(saved) ~= "string" or saved == "" then
            return
        end
        local fresh = util.partialMD5(file)
        if type(fresh) ~= "string" or fresh == "" or fresh == saved then
            return
        end
        doc_settings:saveSetting("partial_md5_checksum", fresh)
        if not doc_settings:flush() then
            require("logger").warn("Mouseion: could not save the Document digest")
            return
        end
        require("logger").warn(string.format(
            "Mouseion: refreshed the Document digest from %s to %s",
            logDigest(saved), logDigest(fresh)))
    end)
    if not ok then
        require("logger").warn("Mouseion: could not refresh the Document digest")
    end
end

function Mouseion:onReaderReady()
    -- The open file may have been replaced in place: refresh the saved digest
    -- before any report is queued under the old one.
    self:refreshDocumentDigest()
    -- After the book is on screen: the request can wait on a slow network.
    UIManager:nextTick(function()
        -- The annotations are loaded now, so a missing one is a deleted one. A book
        -- opened for the first time since install has no snapshot, so all of its
        -- Highlights are new.
        self.highlights_loaded = true
        self:queueHighlights()
        self:queueBookStatuses()
        if readable(self.ui) then
            self:recordReadSpan("pageChanged")
        end
        self:checkForUpdate()
    end)
end

return Mouseion
