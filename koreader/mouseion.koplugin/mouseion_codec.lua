-- The one place the plugin decodes JSON, so tests can substitute a decoder.
local Codec = {}

--- Decodes a JSON string; returns nil when it is not valid JSON.
function Codec.decode(text)
    local json = require("json")
    local ok, value = pcall(json.decode, text)
    if ok then
        return value
    end
    return nil
end

return Codec
