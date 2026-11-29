-- Tells the learner when the installed plugin is older than the version
-- Mouseion expects. A signal only: it never blocks capture or send.
local UpdateCheck = {}
UpdateCheck.__index = UpdateCheck

local DAY = 24 * 60 * 60

--- The clock, in Unix seconds. Specs replace it.
UpdateCheck.now = os.time

local function parse(version)
    if type(version) ~= "string" then
        return nil
    end
    local major, minor, patch = version:match("^(%d+)%.(%d+)%.(%d+)$")
    if not major then
        return nil
    end
    return { tonumber(major), tonumber(minor), tonumber(patch) }
end

--- -1, 0 or 1 when installed is older than, equal to or newer than expected;
--- nil when either is not MAJOR.MINOR.PATCH.
function UpdateCheck.compare(installed, expected)
    local a, b = parse(installed), parse(expected)
    if not a or not b then
        return nil
    end
    for i = 1, 3 do
        if a[i] ~= b[i] then
            return a[i] < b[i] and -1 or 1
        end
    end
    return 0
end

function UpdateCheck:new(settings, installed_version)
    return setmetatable({ settings = settings, installed = installed_version }, self)
end

local function elapsed(self, key)
    local last = self.settings:readNumber(key)
    local gap = last and UpdateCheck.now() - last
    -- a negative gap means the clock was set back: treat it as due
    return gap == nil or gap < 0 or gap >= DAY
end

--- True when the version was last asked for at least a day ago.
function UpdateCheck:due()
    return elapsed(self, "update_checked_at")
end

--- Records that the version was asked for now, whatever the answer.
function UpdateCheck:recordCheck()
    self.settings:saveNumber("update_checked_at", UpdateCheck.now())
end

--- True, and records it, when the plugin is behind expected and no notice was
--- shown in the last day.
function UpdateCheck:shouldAnnounce(expected)
    if UpdateCheck.compare(self.installed, expected) ~= -1 or not elapsed(self, "update_noticed_at") then
        return false
    end
    self.settings:saveNumber("update_noticed_at", UpdateCheck.now())
    return true
end

return UpdateCheck
