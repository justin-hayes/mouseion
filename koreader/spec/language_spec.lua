local Support = require("support")

describe("the Ancient Greek hyphenation alias", function()
    local TYPOGRAPHY = "apps/reader/modules/readertypography"

    before_each(function()
        Support.install()
    end)

    after_each(function()
        package.loaded[TYPOGRAPHY] = nil
    end)

    it("maps grc to el when the plugin loads", function()
        local aliases = { de = "de-1996" }
        package.loaded[TYPOGRAPHY] = { LANG_ALIAS_TO_LANG_TAG = aliases }
        require("main")
        assert.equals("el", aliases.grc)
        assert.equals("de-1996", aliases.de)
        local count = 0
        for _ in pairs(aliases) do count = count + 1 end
        assert.equals(2, count)
    end)

    it("keeps a grc mapping KOReader already has", function()
        local aliases = { grc = "grc-upstream" }
        package.loaded[TYPOGRAPHY] = { LANG_ALIAS_TO_LANG_TAG = aliases }
        require("main")
        assert.equals("grc-upstream", aliases.grc)
    end)
end)
