---@meta

---@class http
http = {}

---@class http.response
---@field status integer
---@field headers table<string, string>  -- first value for each response header
---@field body string

---@class http.request.options
---@field query? table<string|number, string|number>
---@field headers? table<string|number, string|number>
---@field body? string  -- used by PUT and POST

---@class http.client.options
---@field timeout? number  -- positive finite seconds; default 30
---@field max_response_size? integer  -- positive bytes; default 8388608

---@class http.client
local client = {}

--- Creates an opaque reusable HTTP client. Omitting options uses the defaults.
---@param opts? http.client.options
---@return http.client|nil client
---@return string|nil error
function http.client(opts) end

--- HTTP GET request through the reusable default client.
---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function http.get(uri, opts) end

--- HTTP DELETE request through the reusable default client.
---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function http.delete(uri, opts) end

--- HTTP PUT request through the reusable default client.
---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function http.put(uri, opts) end

--- HTTP POST request through the reusable default client.
---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function http.post(uri, opts) end

---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function client:get(uri, opts) end

---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function client:delete(uri, opts) end

---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function client:put(uri, opts) end

---@param uri string
---@param opts? http.request.options
---@return http.response|nil response
---@return string|nil error
function client:post(uri, opts) end
