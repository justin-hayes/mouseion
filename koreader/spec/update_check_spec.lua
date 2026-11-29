local Support = require("support")

describe("UpdateCheck", function()
    local UpdateCheck, settings, clock

    before_each(function()
        Support.install()
        UpdateCheck = require("mouseion_update_check")
        settings = require("mouseion_settings"):new("/s/mouseion.lua")
        clock = 1000000
        UpdateCheck.now = function() return clock end
    end)

    describe("compare", function()
        it("finds equal versions equal", function()
            assert.equals(0, UpdateCheck.compare("0.1.0", "0.1.0"))
        end)

        it("finds an older version older", function()
            assert.equals(-1, UpdateCheck.compare("0.1.0", "0.2.0"))
            assert.equals(-1, UpdateCheck.compare("0.9.0", "0.10.0")) -- numeric, not textual
            assert.equals(-1, UpdateCheck.compare("0.1.9", "1.0.0"))
        end)

        it("finds a newer version newer", function()
            assert.equals(1, UpdateCheck.compare("0.2.0", "0.1.0"))
            assert.equals(1, UpdateCheck.compare("1.0.0", "0.9.9"))
        end)

        it("cannot compare what is not MAJOR.MINOR.PATCH", function()
            assert.is_nil(UpdateCheck.compare("dev", "0.1.0"))
            assert.is_nil(UpdateCheck.compare("0.1.0", nil))
        end)
    end)

    describe("once a day", function()
        local check

        before_each(function()
            check = UpdateCheck:new(settings, "0.1.0")
        end)

        it("is due until a check is recorded, then not for 24 hours", function()
            assert.is_true(check:due())
            check:recordCheck()
            assert.is_false(check:due())
            clock = clock + 24 * 60 * 60 - 1
            assert.is_false(check:due())
            clock = clock + 1
            assert.is_true(check:due())
        end)

        it("is due again when the clock was set back", function()
            check:recordCheck()
            clock = clock - 3600
            assert.is_true(check:due())
        end)

        it("keeps the last check across restarts", function()
            check:recordCheck()
            local reopened = UpdateCheck:new(require("mouseion_settings"):new("/s/mouseion.lua"), "0.1.0")
            assert.is_false(reopened:due())
        end)

        it("announces an update when behind, but only once in 24 hours", function()
            assert.is_true(check:shouldAnnounce("0.2.0"))
            assert.is_false(check:shouldAnnounce("0.2.0"))
            clock = clock + 24 * 60 * 60
            assert.is_true(check:shouldAnnounce("0.2.0"))
        end)

        it("stays quiet when equal, ahead or unknown", function()
            assert.is_false(check:shouldAnnounce("0.1.0"))
            assert.is_false(UpdateCheck:new(settings, "0.3.0"):shouldAnnounce("0.2.0"))
            assert.is_false(check:shouldAnnounce(nil))
            -- quiet answers must not use up the day's notice
            assert.is_true(check:shouldAnnounce("0.2.0"))
        end)
    end)
end)
