---@meta

---@class json
json = {}

--- Encodes a Lua value as JSON, or returns nil and an error string.
--- Empty tables encode as objects ({}). Arrays must have contiguous, one-based
--- integer keys; objects must have only string keys. Mixed, sparse, cyclic,
--- and unsupported values are rejected.
---@param obj any
---@return string|nil encoded
---@return string|nil error
function json.encode(obj) end

--- Decodes one JSON value, or returns nil and an error string.
--- Integers must fit in signed 64 bits and other numbers must fit in float64.
--- JSON null becomes Lua nil: null object members disappear and null array
--- elements become holes. Empty arrays and objects both decode to empty tables,
--- which re-encode as {}; faithful round trips for these cases are not promised.
---@param s string
---@return any|nil value
---@return string|nil error
function json.decode(s) end