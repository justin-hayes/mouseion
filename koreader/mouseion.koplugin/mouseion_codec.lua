-- The one place the plugin encodes and decodes JSON, so tests can substitute a codec.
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

--- Encodes a value as a JSON string; returns nil when it cannot be encoded.
function Codec.encode(value)
    local json = require("json")
    local ok, text = pcall(json.encode, value)
    if ok then
        return text
    end
    return nil
end

return Codec
