local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/page_visits/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("sending KOReader's statistics", function()
    local stubs, plugin, SQ3, db_path, clock
    local FAUST, ROMEO, LOST = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
    local ACCEPTED = '{"accepted":1,"duplicates":0}'

    local function sql(text)
        local conn = SQ3.open(db_path)
        conn:exec(text)
        conn:close()
    end

    --- KOReader's statistics database at its schema version, with its two tables.
    local function statisticsDatabase(version)
        sql([[
            CREATE TABLE book (id integer PRIMARY KEY autoincrement, title text, authors text, notes integer,
                last_open integer, highlights integer, pages integer, series text, language text, md5 text,
                total_read_time integer, total_read_pages integer);
            CREATE TABLE page_stat_data (id_book integer, page integer NOT NULL DEFAULT 0,
                start_time integer NOT NULL DEFAULT 0, duration integer NOT NULL DEFAULT 0,
                total_pages integer NOT NULL DEFAULT 0, UNIQUE (id_book, page, start_time),
                FOREIGN KEY(id_book) REFERENCES book(id));
            INSERT INTO book (id, title, authors, pages, language, md5) VALUES
                (1, 'Faust', 'Johann Wolfgang von Goethe', 300, 'de', ']] .. FAUST .. [[');
            INSERT INTO book (id, title, authors, pages, language, md5) VALUES
                (2, 'Romeo und Julia', 'Shakespeare', 120, 'de', ']] .. ROMEO .. [[');
            INSERT INTO book (id, title, authors, pages, language, md5) VALUES (3, 'No md5', 'x', 10, 'de', NULL);
            INSERT INTO book (id, title, authors, pages, language, md5) VALUES (4, 'A PDF', 'y', 10, 'en', ']] .. LOST .. [[');
        ]])
        sql(string.format("PRAGMA user_version=%d;", version or 20221111))
    end

    local function visit(book, page, start, duration, total)
        sql(string.format("INSERT INTO page_stat_data (id_book, page, start_time, duration, total_pages) VALUES (%d, %d, %d, %d, %d)",
            book, page, start, duration, total or 300))
    end

    --- KOReader remembers Faust as an EPUB and a PDF; Romeo is not in its history at all.
    local function history()
        local books = {
            ["/books/faust.epub"] = { partial_md5_checksum = FAUST },
            ["/books/notes.pdf"] = { partial_md5_checksum = LOST },
        }
        package.loaded["readhistory"] = { hist = { { file = "/books/faust.epub" }, { file = "/books/notes.pdf" } } }
        package.loaded["docsettings"] = { open = function(_, file)
            local data = books[file]
            return { readSetting = function(_, key) return data[key] end }
        end }
    end

    local function connect()
        stubs.response = { code = 200, body = '{"expected_version":"0.2.0"}' }
        plugin:testConnection()
    end

    local function sentVisits()
        local sent = {}
        for _, req in ipairs(stubs.requests) do
            if req.url:match("/page%-visits$") then
                table.insert(sent, (json.decode(req.sent_body)))
            end
        end
        return sent
    end

    local function cursor()
        return plugin.settings:readTable(plugin:statisticsKey())
    end

    before_each(function()
        stubs = Support.install()
        SQ3 = require("sqlite_shim")
        db_path = os.tmpname()
        os.remove(db_path)
        local real = SQ3.open
        package.loaded["lua-ljsqlite3/init"] = { open = function(_, mode) return real(db_path, mode) end }
        history()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = { menu = { registerToMainMenu = function() end } } }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        clock = 1790000000
        plugin.now = function() return clock end
    end)

    after_each(function()
        os.remove(db_path)
        os.remove(db_path .. "-journal")
    end)

    describe("the cursor", function()
        it("starts at rowid 0 on the first connection, so the whole history is sent", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            visit(1, 2, 1789000030, 30)
            connect()
            assert.equals(0, cursor().rowid)
            stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' }

            plugin:flushStatistics()

            assert.equals(2, #sentVisits()[1].visits)
            assert.equals(2, cursor().rowid)
        end)

        it("runs the backfill from zero once, and later connections continue from the cursor", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            connect()
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)
            visit(1, 2, 1789000030, 30)

            connect() -- a later connection must not rewind
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(2, #sent)
            assert.equals(1, #sent[1].visits)
            assert.same({ 2 }, { sent[2].visits[1].page })
            assert.equals(2, cursor().rowid)
        end)

        it("resumes an interrupted backfill from the accepted cursor", function()
            statisticsDatabase()
            connect()
            local inserts = {}
            for i = 1, 1100 do
                table.insert(inserts, string.format("INSERT INTO page_stat_data VALUES (1, %d, %d, 5, 300);", 1 + i % 300, 1790000000 + i))
            end
            sql(table.concat(inserts))
            stubs.response = { code = 200, body = ACCEPTED }
            local requests = 0
            local original = stubs.response
            -- the first batch is accepted, then the network drops
            plugin.client.sendPageVisits = function(self, batch)
                requests = requests + 1
                if requests == 2 then
                    return "unreachable"
                end
                return getmetatable(self).__index.sendPageVisits(self, batch)
            end
            assert.equals("unreachable", plugin:flushStatistics(true))
            assert.equals(500, cursor().rowid)

            plugin.client.sendPageVisits = nil
            stubs.response = original
            assert.equals("ok", plugin:flushStatistics(true))

            local sent = sentVisits()
            assert.equals(3, #sent) -- the dropped request was never sent
            assert.equals(1790000501, sent[2].visits[1].start)
            assert.equals(1100, cursor().rowid)
        end)

        it("sends the whole history as the backfill fixture says", function()
            statisticsDatabase()
            connect()
            visit(1, 1, 1700000000, 60)
            visit(1, 2, 1700000060, 40)
            visit(2, 7, 1710000000, 25, 120)
            stubs.response = { code = 200, body = '{"accepted":3,"duplicates":0}' }

            plugin:flushStatistics(true)

            assert.same(fixture("backfill").request, sentVisits()[1])
        end)

        it("waits for a database and a real connection", function()
            stubs.response = { code = 200, body = "<html>Sign in</html>" }
            plugin:testConnection()
            assert.is_nil(cursor())

            connect() -- no database yet
            assert.is_nil(cursor())

            statisticsDatabase()
            connect()
            assert.equals(0, cursor().rowid)
        end)

        it("is kept per server and username", function()
            statisticsDatabase()
            connect()
            plugin.settings:save("http://mouseion", "other-user", "password")

            assert.is_nil(cursor())
            connect()
            assert.is_not_nil(cursor())
        end)

        it("sends the visits written after it and advances only once the server accepted them", function()
            statisticsDatabase()
            connect()
            visit(1, 12, 1790000000, 45)
            visit(1, 13, 1790000045, 30)
            stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' }

            local outcome = plugin:flushStatistics(true)

            assert.equals("ok", outcome)
            local sent = sentVisits()
            assert.equals(1, #sent)
            assert.same({ digest = FAUST, page = 12, total_pages = 300, start = 1790000000, duration = 45 }, sent[1].visits[1])
            assert.same({ digest = FAUST, title = "Faust", authors = "Johann Wolfgang von Goethe", language = "de", pages = 300 }, sent[1].documents[1])
            assert.equals(2, cursor().rowid)
            assert.equals(FAUST, cursor().digest)
            assert.equals(13, cursor().page)
            assert.equals(1790000045, cursor().start)
        end)

        it("stays put when Mouseion cannot be reached or refuses the credential, and resends the same rows", function()
            statisticsDatabase()
            connect()
            visit(1, 12, 1790000000, 45)

            stubs.response = { fail = "timeout" }
            assert.equals("unreachable", plugin:flushStatistics(true))
            assert.equals(0, cursor().rowid)
            stubs.response = { code = 401, body = "{}" }
            assert.equals("unauthorized", plugin:flushStatistics(true))
            assert.equals(0, cursor().rowid)
            assert.is_true(plugin.auth_refused)

            stubs.response = { code = 200, body = ACCEPTED }
            assert.equals("ok", plugin:flushStatistics(true))
            assert.equals(1, cursor().rowid)
            local sent = sentVisits()
            assert.same(sent[1], sent[#sent], "the same visit went again")
        end)

        it("sends everything again when a reset removed the row at the cursor", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            visit(1, 2, 1789000030, 30)
            connect()
            stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' }
            plugin:flushStatistics(true)
            sql("DELETE FROM page_stat_data;")
            visit(2, 7, 1790000000, 20) -- rowid 1 again, a different row

            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(2, #sent)
            assert.equals(ROMEO, sent[2].visits[1].digest)
            assert.equals(1, cursor().rowid)
        end)

        it("restarts from zero when the cursor row is gone and nothing replaced it", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            connect()
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)
            sql("DELETE FROM page_stat_data;")

            assert.is_nil(plugin:flushStatistics(true))
            assert.equals(0, cursor().rowid)
            visit(1, 5, 1790000000, 30)
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)

            assert.equals(5, sentVisits()[2].visits[1].page)
            assert.equals(1, cursor().rowid)
        end)

        it("sends everything again when a reused rowid holds another visit of the same book", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            visit(1, 2, 1789000030, 30)
            connect()
            stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' }
            plugin:flushStatistics(true)
            sql("DELETE FROM page_stat_data;")
            visit(1, 9, 1790000000, 30)
            visit(1, 8, 1790000100, 30)
            visit(1, 7, 1790000200, 30)

            stubs.response = { code = 200, body = '{"accepted":3,"duplicates":0}' }
            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(3, #sent[2].visits)
            assert.equals(3, cursor().rowid)
        end)

        it("continues from the cursor when the database is untouched", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            connect()
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)
            visit(1, 2, 1789000030, 30)

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(2, #sent)
            assert.equals(1, #sent[2].visits)
            assert.equals(2, sent[2].visits[1].page)
        end)

        it("counts a batch once when the server stored it and the reply was lost", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            connect()
            stubs.response = { fail = "timeout" } -- stored by the server, reply lost
            assert.equals("unreachable", plugin:flushStatistics(true))
            assert.equals(0, cursor().rowid)

            stubs.response = { code = 200, body = '{"accepted":0,"duplicates":1}' }
            assert.equals("ok", plugin:flushStatistics(true))

            local sent = sentVisits()
            assert.equals(2, #sent)
            assert.same(sent[1], sent[2], "the same visit went again")
            assert.equals(1, cursor().rowid)
            assert.is_nil(plugin:flushStatistics(true))
            assert.equals(2, #sentVisits())
        end)

        it("keeps the cursor when the database cannot be read", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            connect()
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)
            os.remove(db_path)

            assert.is_nil(plugin:flushStatistics(true))
            assert.equals(1, cursor().rowid)
        end)

        it("sends a row KOReader wrote late, with an older start behind a higher rowid", function()
            statisticsDatabase()
            connect()
            visit(1, 12, 1790000000, 45)
            stubs.response = { code = 200, body = ACCEPTED }
            plugin:flushStatistics(true)
            visit(1, 14, 1789999000, 60) -- written later, but read earlier: a lower start time

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(2, #sent)
            assert.equals(1789999000, sent[2].visits[1].start)
            assert.equals(2, cursor().rowid)
        end)

        it("sends nothing and keeps the cursor when no rows are new", function()
            statisticsDatabase()
            connect()

            assert.is_nil(plugin:flushStatistics(true))
            assert.equals(0, #sentVisits())
        end)

        it("sends a long history in batches", function()
            statisticsDatabase()
            connect()
            local inserts = {}
            for i = 1, 1100 do
                table.insert(inserts, string.format("INSERT INTO page_stat_data VALUES (1, %d, %d, 5, 300);", 1 + i % 300, 1790000000 + i))
            end
            sql(table.concat(inserts))
            stubs.response = { code = 200, body = ACCEPTED }

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(3, #sent)
            assert.equals(500, #sent[1].visits)
            assert.equals(100, #sent[3].visits)
            assert.equals(1100, cursor().rowid)
        end)

        it("starts the backfill at rowid 0 in the first flush, without waiting for the update check", function()
            statisticsDatabase()
            visit(1, 1, 1789000000, 30)
            visit(1, 2, 1789000030, 30)
            assert.is_nil(cursor())
            stubs.response = { code = 200, body = '{"accepted":2,"duplicates":0}' }

            plugin:flushStatistics()

            assert.equals(2, #sentVisits()[1].visits)
            assert.equals(2, cursor().rowid)
        end)

        it("stops Send now at the flush budget and goes on in later flushes", function()
            statisticsDatabase()
            connect()
            local inserts = {}
            for i = 1, 1100 do
                table.insert(inserts, string.format("INSERT INTO page_stat_data VALUES (1, %d, %d, 5, 300);", 1 + i % 300, 1790000000 + i))
            end
            sql(table.concat(inserts))
            stubs.response = { code = 200, body = ACCEPTED }
            plugin.now = function()
                clock = clock + 6 -- every look at the clock costs six seconds
                return clock
            end

            plugin:flushStatistics(true)

            assert.is_true(#sentVisits() < 3, "Send now stopped before the whole history")
            assert.is_true(cursor().rowid < 1100)
            local first = cursor().rowid

            plugin:flushStatistics(true)

            assert.is_true(cursor().rowid > first, "the next flush continues")
        end)
    end)

    describe("which rows are sent", function()
        before_each(function()
            statisticsDatabase()
            connect()
            stubs.response = { code = 200, body = ACCEPTED }
        end)

        it("skips rows without an md5 and documents the history says are not EPUBs, and logs the count", function()
            visit(3, 1, 1790000000, 30)
            visit(4, 1, 1790000001, 30)
            visit(1, 5, 1790000002, 30)

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(1, #sent[1].visits)
            assert.equals(5, sent[1].visits[1].page)
            assert.equals(3, cursor().rowid, "the cursor moves past the skipped rows")
            assert.matches("skipped 1 statistics rows without an md5, 1 of other documents and 0 invalid", stubs.warnings[#stubs.warnings])
        end)

        it("keeps a digest that is absent from reading history", function()
            visit(2, 7, 1790000000, 30)

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(ROMEO, sent[1].visits[1].digest)
            assert.equals("Romeo und Julia", sent[1].documents[1].title)
        end)

        it("skips rows the server would refuse, so one bad row never costs a batch, and logs them", function()
            visit(1, 1, 1790000000, 0)
            visit(1, 301, 1790000001, 30)
            visit(1, 2, 1790000002, 100000)
            visit(1, 3, 1790000003, 30)

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(1, #sent[1].visits)
            assert.equals(3, sent[1].visits[1].page)
            assert.matches("3 invalid", stubs.warnings[#stubs.warnings])
        end)

        it("skips a row whose title is not well-formed UTF-8", function()
            sql("UPDATE book SET title = CAST(x'ff66' AS TEXT) WHERE id = 1")
            visit(1, 1, 1790000000, 30)
            visit(2, 1, 1790000001, 30)

            plugin:flushStatistics(true)

            local sent = sentVisits()
            assert.equals(1, #sent[1].visits)
            assert.equals(ROMEO, sent[1].visits[1].digest)
            assert.matches("1 invalid", stubs.warnings[#stubs.warnings])
        end)

        it("moves the cursor past a batch with nothing to send without asking the server", function()
            visit(3, 1, 1790000000, 30)

            local outcome = plugin:flushStatistics(true)

            assert.is_nil(outcome)
            assert.equals(0, #sentVisits())
            assert.equals(1, cursor().rowid)
        end)

        it("names a document once per title and authors", function()
            sql("INSERT INTO book (id, title, authors, pages, language, md5) VALUES (5, 'Faust I', 'Goethe', 300, 'de', '" .. FAUST .. "')")
            visit(1, 1, 1790000000, 30)
            visit(5, 2, 1790000001, 30)
            visit(1, 3, 1790000002, 30)

            plugin:flushStatistics(true)

            local documents = sentVisits()[1].documents
            assert.equals(2, #documents)
            assert.equals("Faust", documents[1].title)
            assert.equals("Faust I", documents[2].title)
        end)

        it("never writes to the statistics database", function()
            visit(1, 1, 1790000000, 30)
            local before = io.open(db_path, "rb"):read("*a")

            plugin:flushStatistics(true)

            assert.equals(before, io.open(db_path, "rb"):read("*a"))
        end)

        it("splits a refused batch and drops only the visit Mouseion refuses", function()
            for i = 1, 3 do visit(1, i, 1790000000 + i, 30) end
            local refused = 0
            plugin.client.sendPageVisits = function(_, batch)
                if #batch.visits > 1 or batch.visits[1].page == 2 then
                    refused = refused + 1
                    return "rejected"
                end
                return "ok"
            end

            local outcome = plugin:flushStatistics(true)

            assert.equals("ok", outcome)
            assert.equals(1, plugin.dropped_visits)
            assert.equals(3, cursor().rowid)
        end)
    end)

    describe("a database it does not understand", function()
        it("skips safely a schema newer than it knows", function()
            statisticsDatabase(20990101)
            connect()
            assert.is_nil(cursor())
        end)

        it("skips safely a database that is not SQLite", function()
            local file = assert(io.open(db_path, "w"))
            file:write(string.rep("not a database", 100))
            file:close()
            connect()
            assert.is_nil(cursor())
        end)
    end)

    describe("when it reads", function()
        before_each(function()
            statisticsDatabase()
            connect()
            visit(1, 1, 1790000000, 30)
            stubs.response = { code = 200, body = ACCEPTED }
        end)

        local function runScheduled()
            local due = stubs.scheduled
            stubs.scheduled = {}
            for _, entry in ipairs(due) do entry.fn() end
        end

        for _, event in ipairs({ "onResume", "onNetworkConnected", "onCloseDocument", "onSuspend" }) do
            it("sends on " .. event .. " once the reader is idle, not at once", function()
                plugin[event](plugin)
                assert.equals(0, #sentVisits())

                runScheduled()

                assert.equals(1, #sentVisits())
            end)
        end

        it("sends from the menu's Send now and says so", function()
            local menu = {}
            plugin:addToMainMenu(menu)
            for _, entry in ipairs(menu.mouseion.sub_item_table) do
                if entry.text == "Send now" then entry.callback() end
            end

            assert.equals(1, #sentVisits())
            assert.equals("Reading statistics sent to Mouseion.", stubs.shown[#stubs.shown].text)
        end)

        it("does not read while offline", function()
            stubs.connected = false

            assert.is_nil(plugin:flushStatistics(true))
            assert.equals(0, #stubs.requests - 1) -- only the connection check went out
            assert.equals(0, cursor().rowid)
        end)

        it("waits out a backoff for automatic reads, and not for Send now", function()
            stubs.response = { fail = "timeout" }
            assert.equals("unreachable", plugin:flushStatistics())
            stubs.response = { code = 200, body = ACCEPTED }

            assert.is_nil(plugin:flushStatistics())
            assert.equals("ok", plugin:flushStatistics(true))
        end)
    end)

    describe("the contract", function()
        it("builds the batch the server takes", function()
            statisticsDatabase()
            connect()
            visit(1, 12, 1790000000, 45)
            visit(1, 13, 1790000045, 30)
            visit(1, 12, 1790000100, 20)
            stubs.response = { code = 200, body = '{"accepted":3,"duplicates":0}' }

            plugin:flushStatistics(true)

            assert.same(fixture("live").request, sentVisits()[1])
        end)

        it("sends a late-written row as the fixture says", function()
            statisticsDatabase()
            connect()
            visit(1, 12, 1790000000, 45)
            visit(1, 13, 1790000045, 30)
            visit(1, 12, 1790000100, 20)
            stubs.response = { code = 200, body = '{"accepted":3,"duplicates":0}' }
            plugin:flushStatistics(true)
            visit(1, 14, 1789999000, 60)
            visit(1, 15, 1790000200, 10)

            plugin:flushStatistics(true)

            assert.same(fixture("late_written").request, sentVisits()[2])
        end)

        it("sends every title KOReader's statistics hold under one digest, as the several-titles fixture says", function()
            -- A stale sidecar cache gave three books the digest FAUST.
            statisticsDatabase()
            sql(string.format([[INSERT INTO book (id, title, authors, pages, language, md5)
                VALUES (5, 'Romeo und Julia', 'Shakespeare', 120, 'de', '%s'), (6, 'Hamlet', 'Shakespeare', 200, 'en', '%s')]], FAUST, FAUST))
            connect()
            visit(1, 12, 1790000000, 45)
            visit(5, 3, 1790000100, 30, 120)
            visit(6, 7, 1790000200, 20, 200)
            stubs.response = { code = 200, body = '{"accepted":3,"duplicates":0}' }

            plugin:flushStatistics(true)

            assert.same(fixture("several_titles").request, sentVisits()[1])
        end)

        it("encodes the batch the client sends as the duplicate and malformed fixtures show", function()
            local Client = require("mouseion_client")
            local client = Client:new(plugin.settings)
            stubs.response = { code = 200, body = '{"accepted":0,"duplicates":3}' }
            assert.equals("ok", client:sendPageVisits(fixture("duplicate").request))
            assert.equals("/koreader/v1/page-visits", stubs.requests[#stubs.requests].url:match("/koreader/v1/.*$"))

            local malformed = fixture("malformed")
            stubs.response = { code = malformed.status, body = json.encode(malformed.answer) }
            assert.equals("rejected", client:sendPageVisits(malformed.request))
        end)

        it("names the document of every visit it sends, as the server requires", function()
            local Batch = require("mouseion_batch")
            local batch = Batch.buildPageVisits({
                { digest = FAUST, title = "Faust", authors = "G", language = "de", pages = 3, page = 1, total_pages = 3, start = 1790000000, duration = 5 },
                { digest = ROMEO, title = "Romeo", authors = "S", language = "de", pages = 3, page = 1, total_pages = 3, start = 1790000010, duration = 5 },
            })
            local named = {}
            for _, document in ipairs(batch.documents) do
                named[document.digest] = true
            end
            for _, v in ipairs(batch.visits) do
                assert.is_true(named[v.digest])
            end

            local missing = fixture("visit_without_document")
            local Client = require("mouseion_client")
            stubs.response = { code = missing.status, body = json.encode(missing.answer) }
            assert.equals("rejected", Client:new(plugin.settings):sendPageVisits(missing.request))
        end)
    end)
end)
