---@meta

---@class path
path = {}

--- Returns true if path points to an existing file or directory.
---@param fpath string
---@return boolean|nil value
---@return string|nil error
function path.exists(fpath) end

--- Returns true if path points to a file (not a directory).
---@param fpath string
---@return boolean|nil value
---@return string|nil error
function path.isfile(fpath) end

--- Returns true if path points to a directory.
---@param fpath string
---@return boolean|nil value
---@return string|nil error
function path.isdir(fpath) end

--- Joins path elements using the platform separator.
---@param fpath_elems string...
---@return string|nil value
---@return string|nil error
function path.join(fpath_elems) end

--- Returns the directory part of path.
---@param fpath string
---@return string|nil value
---@return string|nil error
function path.dirname(fpath) end

--- Returns the base name (last element) of path.
---@param fpath string
---@return string|nil value
---@return string|nil error
function path.basename(fpath) end

--- Lists directory contents.
---@param dpath string
---@return string[]|nil entries
---@return string|nil error
function path.list(dpath) end

--- Creates directory (including parents).
---@param dpath string
---@return boolean|nil success
---@return string|nil error
function path.mkdir(dpath) end

--- Copies file from src to dst.
---@param src string
---@param dst string
---@return boolean|nil success
---@return string|nil error
function path.copy(src, dst) end