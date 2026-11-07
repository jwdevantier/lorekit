---@meta

---@class time
time = {}

--- Returns current time (UTC).
---@return time
function time.now() end

--- Parses string using layout into time.
---@param layout string
---@param s string
---@return time|nil value
---@return string|nil error
function time.parse(layout, s) end

--- Parses duration string (e.g. "1h30m") to seconds.
---@param s string
---@return number|nil seconds
---@return string|nil error
function time.parseDuration(s) end

---@class time
--- Time object methods

--- Returns year (e.g. 2026).
---@return integer|nil value
---@return string|nil error
function time:year() end

--- Returns month (1-12).
---@return integer|nil value
---@return string|nil error
function time:month() end

--- Returns day of month (1-31).
---@return integer|nil value
---@return string|nil error
function time:day() end

--- Returns hour (0-23).
---@return integer|nil value
---@return string|nil error
function time:hour() end

--- Returns minute (0-59).
---@return integer|nil value
---@return string|nil error
function time:minute() end

--- Returns second (0-59).
---@return integer|nil value
---@return string|nil error
function time:second() end

--- Returns Unix timestamp in seconds.
---@return integer|nil value
---@return string|nil error
function time:unix() end

--- Formats time using layout.
---@param layout string
---@return string|nil value
---@return string|nil error
function time:format(layout) end

--- Adds duration to time, returns new time.
---@param duration number|string  -- seconds or duration string
---@return time|nil value
---@return string|nil error
function time:add(duration) end