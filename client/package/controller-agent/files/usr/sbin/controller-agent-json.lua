-- Documentation: docs_dev/client/agent.md#json
local cjson = require("cjson")

local M = {}

function M.encode(value)
    return cjson.encode(value)
end

local null = cjson.null

local function strip_nulls(v)
    if type(v) ~= "table" or next(v) == nil then return v end
    local out = {}
    local n = #v
    if n > 0 then
        for i = 1, n do
            if v[i] ~= null then out[#out + 1] = strip_nulls(v[i]) end
        end
    else
        for k, val in pairs(v) do
            if val ~= null then out[k] = strip_nulls(val) end
        end
    end
    return out
end

function M.decode(s)
    if type(s) ~= "string" then return nil, "not a string" end
    local ok, value = pcall(cjson.decode, s)
    if not ok then return nil, tostring(value) end
    return strip_nulls(value)
end

return M
