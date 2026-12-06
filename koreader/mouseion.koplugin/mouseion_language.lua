--- Hyphenation for Ancient Greek.
---
--- KOReader picks typography rules and hyphenation patterns from a Book's
--- language tag. Its `el` entry loads the Ancient Greek patterns, but `grc`
--- maps to nothing, so such a Book falls back to English patterns. Aliasing
--- `grc` to `el` fixes that. KOReader reads the aliases when a book opens, so
--- registering this when the plugin loads is early enough.
local Language = {}

--- Adds `grc` -> `el` to KOReader's language aliases unless `grc` already has a
--- mapping. Returns true when it added one.
function Language.registerGreekAlias()
    local ok, ReaderTypography = pcall(require, "apps/reader/modules/readertypography")
    if not ok or type(ReaderTypography) ~= "table" then
        return false
    end
    local aliases = ReaderTypography.LANG_ALIAS_TO_LANG_TAG
    if type(aliases) ~= "table" or aliases.grc ~= nil then
        return false
    end
    aliases.grc = "el"
    return true
end

return Language
