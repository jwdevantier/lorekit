---@meta

---@class regex
regex = {}

--- Compiles regex pattern.
---@param pattern string
---@return regex|nil value
---@return string|nil error
function regex.compile(pattern) end

---@class regex
--- Regex object methods

--- Returns true if s matches the pattern. Non-string values return false.
---@param s string
---@return boolean|nil  -- nil only for an invalid receiver
function regex:test(s) end

--- Returns the first match, or nil for no match or a non-string value.
--- Numeric keys contain the full match at 0 followed by capture groups.
--- Non-empty named captures are also available by name.
---@param s string
---@return table|nil
function regex:match(s) end