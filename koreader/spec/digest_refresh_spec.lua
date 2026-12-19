local Support = require("support")

describe("refreshing a replaced file's Document digest", function()
    local stubs, plugin, clock
    local SAVED, FRESH = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
    local FILE = "/books/faust.epub"
    local TITLE = "Faust"
    local P1 = "/body/DocFragment[1]/body/p[1]/text()"

    --- A plugin in a paged document reader whose settings record saves and
    --- flushes.
    local function reader(options)
        options = options or {}
        local state = {
            digest = options.digest,
            range = nil,
            saves = {},
            flushes = 0,
        }
        local ui = {
            menu = { registerToMainMenu = function() end },
            paging = {},
            dimen = { w = 600, h = 800 },
            doc_props = {
                display_title = options.title or TITLE,
                authors = "Johann Wolfgang von Goethe",
            },
        }
        if not options.no_document then
            ui.document = {
                file = options.file or FILE,
                _document = {
                    getTextFromPositions = function()
                        return state.range
                    end,
                },
            }
        end
        ui.doc_settings = {
            readSetting = function(_, key)
                if key == "partial_md5_checksum" then
                    return state.digest
                end
            end,
            saveSetting = function(_, key, value)
                table.insert(state.saves, { key = key, value = value })
                if key == "partial_md5_checksum" then
                    state.digest = value
                end
            end,
            flush = function()
                state.flushes = state.flushes + 1
                if options.flush_fails then
                    return nil
                end
                return true
            end,
        }
        --- Shows the given positions on the screen.
        function ui.show(start_xpointer, end_xpointer)
            state.range = { pos0 = start_xpointer, pos1 = end_xpointer }
        end
        return ui, state
    end

    local function install(ui)
        stubs = Support.install()
        local Mouseion = require("main")
        plugin = setmetatable({ ui = ui }, { __index = Mouseion })
        plugin:init()
        plugin.settings:save("http://mouseion", "palma-a1b2", "password")
        clock = 1790000000
        plugin.now = function() return clock end
    end

    it("leaves the settings alone when the saved digest matches the file", function()
        local ui, state = reader({ digest = SAVED })
        install(ui)
        stubs.md5_by_path[FILE] = SAVED

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
        assert.equals(0, #stubs.infos)
    end)

    it("does not write when no digest was saved", function()
        local ui, state = reader()
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
        assert.equals(0, #stubs.infos)
    end)

    it("does not write when the file has no computed digest", function()
        local ui, state = reader({ digest = SAVED })
        install(ui)

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
    end)

    it("does not write when the document has no file", function()
        local ui, state = reader({ digest = SAVED })
        ui.document.file = nil
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
    end)

    it("does not write when there is no document", function()
        local ui, state = reader({ digest = SAVED, no_document = true })
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
    end)

    it("saves the fresh digest, flushes once and logs only the two digests", function()
        local ui, state = reader({ digest = SAVED })
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.same({ { key = "partial_md5_checksum", value = FRESH } }, state.saves)
        assert.equals(1, state.flushes)
        assert.equals(0, #stubs.warnings)
        assert.same({ "Mouseion: Document digest refreshed " .. SAVED .. " -> " .. FRESH }, stubs.infos)
        assert.is_nil(stubs.infos[1]:find(TITLE, 1, true))
        assert.is_nil(stubs.infos[1]:find(FILE, 1, true))
    end)

    it("does not log a malformed saved digest, and still saves and flushes the fresh one", function()
        local malformed = TITLE .. "\n" .. FILE .. "\nsecond line"
        local ui, state = reader({ digest = malformed })
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.same({ { key = "partial_md5_checksum", value = FRESH } }, state.saves)
        assert.equals(1, state.flushes)
        assert.equals(1, #stubs.infos)
        assert.is_truthy(stubs.infos[1]:find(FRESH, 1, true))
        assert.is_nil(stubs.infos[1]:find(TITLE, 1, true))
        assert.is_nil(stubs.infos[1]:find(FILE, 1, true))
        assert.is_nil(stubs.infos[1]:find("\n", 1, true))
        assert.is_nil(stubs.infos[1]:find("second line", 1, true))
    end)

    it("warns without the success line when the flush fails", function()
        local ui, state = reader({ digest = SAVED, flush_fails = true })
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.same({ { key = "partial_md5_checksum", value = FRESH } }, state.saves)
        assert.equals(1, state.flushes)
        assert.equals(0, #stubs.infos)
        assert.equals(1, #stubs.warnings)
        assert.is_truthy(stubs.warnings[1]:find(SAVED, 1, true))
        assert.is_truthy(stubs.warnings[1]:find(FRESH, 1, true))
        assert.is_nil(stubs.warnings[1]:find(TITLE, 1, true))
        assert.is_nil(stubs.warnings[1]:find(FILE, 1, true))
    end)

    it("does not write for a document that is not an EPUB", function()
        local pdf = "/books/faust.pdf"
        local ui, state = reader({ digest = SAVED, file = pdf })
        install(ui)
        stubs.md5_by_path[pdf] = FRESH

        plugin:onReadSettings(ui.doc_settings)

        assert.equals(0, #state.saves)
        assert.equals(0, state.flushes)
        assert.equals(0, #stubs.infos)
        assert.equals(0, #stubs.warnings)
    end)

    it("queues the next Read span with the fresh digest", function()
        local ui = reader({ digest = SAVED })
        install(ui)
        stubs.md5_by_path[FILE] = FRESH

        plugin:onReadSettings(ui.doc_settings)
        ui.show(P1 .. ".0", P1 .. ".120")
        plugin:onPageUpdate(1)
        clock = clock + 10
        plugin:onCloseDocument()

        assert.equals(1, plugin.queue:count())
        local spans = plugin.queue:peek(1)
        assert.equals(FRESH, spans[1].digest)
    end)
end)
