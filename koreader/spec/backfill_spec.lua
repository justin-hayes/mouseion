local Support = require("support")
local json = require("dkjson")

--- A shared contract fixture, decoded.
local function fixture(name)
    local file = assert(io.open("contract/" .. name .. ".json", "r"))
    local text = file:read("*a")
    file:close()
    return assert(json.decode(text))
end

describe("backfilling Vocabulary Builder words", function()
    local stubs, plugin, SQ3, db_path
    local FAUST, ROMEO = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"

    local function sql(text)
        local conn = SQ3.open(db_path)
        conn:exec(text)
        conn:close()
    end

    --- Vocabulary Builder's database at its schema version, with the words below.
    local function vocabularyBuilder(version)
        sql([[
            CREATE TABLE vocabulary (word TEXT NOT NULL UNIQUE, title_id INTEGER, create_time INTEGER NOT NULL,
                review_time INTEGER, due_time INTEGER NOT NULL, review_count INTEGER NOT NULL DEFAULT 0,
                prev_context TEXT, next_context TEXT, streak_count INTEGER NOT NULL DEFAULT 0, highlight TEXT,
                PRIMARY KEY(word));
            CREATE TABLE title (id INTEGER NOT NULL UNIQUE, name TEXT UNIQUE, filter INTEGER NOT NULL DEFAULT 1, PRIMARY KEY(id));
            INSERT INTO title (id, name) VALUES (1, 'Faust'), (2, 'Lost Book'), (3, 'Romeo und Julia');
            INSERT INTO vocabulary (word, title_id, create_time, due_time, review_count, streak_count, review_time, prev_context, next_context, highlight)
                VALUES ('Gelehrte', 1, 1790000000, 5, 9, 9, 1790000500, 'Habe nun, ach!', 'und bin so klug', 'Gelehrten'),
                       ('Bemühn', 1, 1790000060, 5, 0, 0, NULL, 'mit heißem', 'Da steh ich nun', NULL),
                       ('verloren', 2, 1790000100, 5, 0, 0, NULL, NULL, NULL, NULL),
                       ('Liebe', 3, 1790000200, 5, 0, 0, NULL, NULL, NULL, 'Liebe');
        ]])
        sql(string.format("PRAGMA user_version=%d;", version or 20240905))
    end

    --- KOReader remembers Faust (with a title) and Romeo (untitled: its file name is its title).
    local function history()
        local books = {
            ["/books/faust.epub"] = { partial_md5_checksum = FAUST, doc_props = { display_title = "Faust", authors = "Johann Wolfgang von Goethe" } },
            ["/books/Romeo und Julia.epub"] = { partial_md5_checksum = ROMEO, doc_props = { authors = "Shakespeare" } },
            ["/books/notes.pdf"] = { partial_md5_checksum = "ffffffffffffffffffffffffffffffff", doc_props = { display_title = "Lost Book" } },
        }
        package.loaded["readhistory"] = { hist = {
            { file = "/books/faust.epub" }, { file = "/books/Romeo und Julia.epub" }, { file = "/books/notes.pdf" },
        } }
        package.loaded["docsettings"] = { open = function(_, file)
            local data = books[file]
            return { readSetting = function(_, key) return data[key] end }
        end }
    end

    local function connect()
        stubs.response = { code = 200, body = '{"expected_version":"0.1.0"}' }
        plugin:testConnection()
    end

    local function queued()
        return plugin.queue:peek(100)
    end

    before_each(function()
        stubs = Support.install()
        SQ3 = require("sqlite_shim")
        db_path = os.tmpname()
        os.remove(db_path)
        package.loaded["lua-ljsqlite3/init"] = SQ3
        package.loaded["datastorage"] = { getSettingsDir = function() return "/settings" end }
        -- The database lives in the settings directory; the shim reads the temp file.
        local real = SQ3.open
        package.loaded["lua-ljsqlite3/init"] = { open = function(_, mode) return real(db_path, mode) end }
        history()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = { menu = { registerToMainMenu = function() end } } }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
    end)

    after_each(function()
        os.remove(db_path)
        os.remove(db_path .. "-journal")
    end)

    it("queues mapped words with their context and time, and ignores review fields", function()
        vocabularyBuilder()

        connect()

        local events = queued()
        assert.equals(3, #events)
        assert.same({
            digest = FAUST, word = "Gelehrte", selection = "Gelehrten", context_before = "Habe nun, ach!",
            context_after = "und bin so klug", looked_up_at = 1790000000, title = "Faust", authors = "Johann Wolfgang von Goethe",
        }, events[1])
        assert.equals("Bemühn", events[2].selection, "no highlight: the word")
        assert.equals("Da steh ich nun", events[2].context_after)
        assert.equals(ROMEO, events[3].digest, "an untitled book is matched by its file name")
        assert.equals("Romeo und Julia", events[3].title)
    end)

    it("writes the queue file once for all the words", function()
        vocabularyBuilder()

        connect()

        assert.equals(3, #queued())
        assert.equals(1, stubs.settings_files["/settings/mouseion_queue.lua"].flushed)
    end)

    it("waits for a real connection: a captive portal's 200 does not mark it done", function()
        vocabularyBuilder()
        stubs.response = { code = 200, body = "<html>Sign in</html>" }

        plugin:testConnection()

        assert.equals(0, #queued())
        assert.is_nil(plugin.settings:readNumber(plugin:backfillKey()))
    end)

    it("counts a word whose book is unknown and tells the learner", function()
        vocabularyBuilder()

        connect()

        local message = stubs.shown[#stubs.shown].text
        assert.matches("could not match 1 earlier", message)
    end)

    it("sends the words in the shape the server takes", function()
        vocabularyBuilder()
        connect()
        local Batch = require("mouseion_batch")

        local batch = Batch.build(queued())

        assert.equals(2, #batch.documents)
        assert.equals(1790000000, batch.lookups[1].looked_up_at)
        local fixed = fixture("backfill_vocabulary_builder").request
        assert.same(fixed.documents[1], batch.documents[1])
        assert.same(fixed.lookups[1], batch.lookups[1])
        assert.same(fixed.lookups[2], batch.lookups[2])
    end)

    it("runs once for a server and username", function()
        vocabularyBuilder()
        connect()
        plugin.queue:remove(100)

        connect()

        assert.equals(0, #queued())
    end)

    it("runs again for another username", function()
        vocabularyBuilder()
        connect()
        plugin.queue:remove(100)
        plugin.settings:save("http://mouseion", "other-user", "password")

        connect()

        assert.equals(3, #queued())
    end)

    it("waits for a successful connection", function()
        vocabularyBuilder()
        stubs.response = { fail = "timeout" }

        plugin:testConnection()

        assert.equals(0, #queued())
        connect()
        assert.equals(3, #queued())
    end)

    it("counts a word with no title as unmapped", function()
        vocabularyBuilder()
        sql("UPDATE vocabulary SET title_id = NULL WHERE word = 'Liebe'")

        connect()

        assert.matches("could not match 2 earlier", stubs.shown[#stubs.shown].text)
    end)

    it("skips safely when there is no database", function()
        connect()

        assert.equals(0, #queued())
        assert.is_nil(plugin.settings:readNumber(plugin:backfillKey()))
    end)

    it("skips safely a schema newer than it knows", function()
        vocabularyBuilder(20990101)

        connect()

        assert.equals(0, #queued())
        assert.is_nil(plugin.settings:readNumber(plugin:backfillKey()))
    end)

    it("skips safely a database that is not SQLite", function()
        local file = assert(io.open(db_path, "w"))
        file:write(string.rep("not a database", 100))
        file:close()

        connect()

        assert.equals(0, #queued())
    end)
end)
