---@meta

---@class str
str = {}

--- Returns true if s contains substr.
---@param s string
---@param substr string
---@return boolean|nil value
---@return string|nil error
function str.contains(s, substr) end

--- Returns the number of Unicode code points (runes) in s.
---@param s string
---@return integer|nil value
---@return string|nil error
function str.length(s) end

--- Returns true if s starts with prefix.
---@param s string
---@param prefix string
---@return boolean|nil value
---@return string|nil error
function str.starts_with(s, prefix) end

--- Returns true if s ends with suffix.
---@param s string
---@param suffix string
---@return boolean|nil value
---@return string|nil error
function str.ends_with(s, suffix) end

--- Splits s by sep into an array.
---@param s string
---@param sep string
---@return string[]|nil value
---@return string|nil error
function str.split(s, sep) end

--- Joins array of strings with sep.
---@param strs string[]
---@param sep string
---@return string|nil value
---@return string|nil error
function str.join(strs, sep) end

--- Strips leading whitespace.
---@param s string
---@return string|nil value
---@return string|nil error
function str.lstrip(s) end

--- Strips trailing whitespace.
---@param s string
---@return string|nil value
---@return string|nil error
function str.rstrip(s) end

--- Strips leading and trailing whitespace.
---@param s string
---@return string|nil value
---@return string|nil error
function str.strip(s) end

--- Returns lowercase s.
---@param s string
---@return string|nil value
---@return string|nil error
function str.lower(s) end

--- Returns uppercase s.
---@param s string
---@return string|nil value
---@return string|nil error
function str.upper(s) end

--- Replaces up to n occurrences of old with new.
---@param s string
---@param old string
---@param new string
---@param n? integer  -- omitted or any negative value means all
---@return string|nil value
---@return string|nil error
function str.replace(s, old, new, n) end

--- Extracts a substring using a one-based rune start and exclusive rune end.
--- Negative indexes are converted as length + index + 1. The default end is
--- length + 1. Out-of-range endpoints are clamped.
---@param s string
---@param start integer
---@param end_idx? integer
---@return string|nil value
---@return string|nil error
function str.slice(s, start, end_idx) end