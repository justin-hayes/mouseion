local Support = require("support")

describe("refreshing a document's digest", function()
    local stubs, plugin, clock
    local FAUST, ROMEO = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
    local P1 = "/body/DocFragment[1]/body/p[1]/text()"

    --- A plugin in a paged document reader whose settings hold mutable state.
    local function reader()
        local state = {
            file = "/books/faust.epub",
            digest = FAUST,
            writes = 0,
            flushes = 0,
            range = nil,
        }
        local ui = {
            menu = { registerToMainMenu = function() end },
            paging = {},
            dimen = { w = 600, h = 800 },
            doc_props = {
                display_title = "Faust",
                authors = "Johann Wolfgang von Goethe",
            },
        }
        ui.document = {
            file = state.file,
            _document = {
                getTextFromPositions = function()
                    return state.range
                end,
            },
        }
        ui.doc_settings = {
            readSetting = function(_, key)
                if key == "partial_md5_checksum" then
                    return state.digest
                end
            end,
            saveSetting = function(_, key, value)
                if key == "partial_md5_checksum" then
                    state.digest = value
                    state.writes = state.writes + 1
                end
            end,
            flush = function() state.flushes = state.flushes + 1 end,
        }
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
        clock = 1790000000
        plugin.now = function() return clock end
    end

    it("leaves the saved digest when the file's digest matches", function()
        local ui, state = reader()
        install(ui)
        package.loaded["util"].partialMD5 = function(file)
            assert.equals("/books/faust.epub", file)
            return FAUST
        end

        plugin:onReaderReady()

        assert.equals(0, state.writes)
        assert.equals(0, state.flushes)
        assert.equals(FAUST, state.digest)
        assert.equals(0, #stubs.warnings)
    end)

    it("leaves a missing saved digest alone", function()
        local ui, state = reader()
        state.digest = nil
        install(ui)
        package.loaded["util"].partialMD5 = function() return ROMEO end

        plugin:onReaderReady()

        assert.equals(0, state.writes)
        assert.equals(0, state.flushes)
        assert.is_nil(state.digest)
        assert.equals(0, #stubs.warnings)
    end)

    it("saves and flushes a different digest before the next queued Read span", function()
        local ui, state = reader()
        install(ui)
        package.loaded["util"].partialMD5 = function(file)
            assert.equals("/books/faust.epub", file)
            return ROMEO
        end
        ui.show(P1 .. ".0", P1 .. ".120")

        plugin:onReaderReady()

        assert.equals(1, state.writes)
        assert.equals(1, state.flushes)
        assert.equals(ROMEO, state.digest)

        clock = clock + 5
        plugin:onCloseDocument()

        local span
        for _, event in ipairs(plugin.queue:peek(10)) do
            if event.kind == "read_span" then
                span = event
            end
        end
        assert.is_not_nil(span, "the opened Read span is queued on close")
        assert.equals(ROMEO, span.digest)
    end)

    it("logs one line naming only the old and new digests", function()
        local ui = reader()
        install(ui)
        package.loaded["util"].partialMD5 = function() return ROMEO end

        plugin:onReaderReady()

        assert.equals(1, #stubs.warnings)
        local line = stubs.warnings[1]
        assert.is_truthy(line:find(FAUST, 1, true))
        assert.is_truthy(line:find(ROMEO, 1, true))
        assert.is_nil(line:find("Faust", 1, true))
        assert.is_nil(line:find("/books/faust.epub", 1, true))
    end)
end)
