---@meta

---@class map
map = {}

--- Returns true if any element satisfies fn.
---@param m table
---@param fn fun(key: any, value: any): boolean
---@return boolean
function map.any(m, fn) end

--- Returns true if all elements satisfy fn.
---@param m table
---@param fn fun(key: any, value: any): boolean
---@return boolean
function map.all(m, fn) end

--- Applies fn to each value, returns new table.
---@param m table
---@param fn fun(value: any): any
---@return table
function map.mapval(m, fn) end

--- Applies fn to each key, returns new table.
---@param m table
---@param fn fun(key: any): any
---@return table
function map.mapkey(m, fn) end

--- Returns new table of elements satisfying fn.
---@param m table
---@param fn fun(key: any, value: any): boolean
---@return table
function map.filter(m, fn) end

--- Reduces m to single value using fn and init.
---@param m table
---@param fn fun(acc: any, value: any): any
---@param init any
---@return any
function map.reduce(m, fn, init) end