---@meta

---@class arr
arr = {}

--- Returns first element satisfying fn, or nil.
---@param t any[]
---@param fn fun(value: any): boolean
---@return any|nil
function arr.first(t, fn) end

--- Returns true if any element satisfies fn.
---@param t any[]
---@param fn fun(value: any): boolean
---@return boolean
function arr.any(t, fn) end

--- Returns true if all elements satisfy fn.
---@param t any[]
---@param fn fun(value: any): boolean
---@return boolean
function arr.all(t, fn) end

--- Applies fn to each element, returns new array.
---@param t any[]
---@param fn fun(value: any): any
---@return any[]
function arr.map(t, fn) end

--- Returns new array of elements satisfying fn.
---@param t any[]
---@param fn fun(value: any): boolean
---@return any[]
function arr.filter(t, fn) end

--- Sorts t in place using optional cmp fn.
---@param t any[]
---@param fn? fun(a: any, b: any): boolean
---@return any[]
function arr.sort(t, fn) end

--- Reduces t to single value using fn and init.
---@param t any[]
---@param fn fun(acc: any, value: any): any
---@param init any
---@return any
function arr.reduce(t, fn, init) end

--- Reverses t in place and returns it.
---@param t any[]
---@return any[]
function arr.reverse(t) end