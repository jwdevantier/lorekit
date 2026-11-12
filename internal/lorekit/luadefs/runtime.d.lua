---@meta

---@class lorekit.Mail
---@field from string
---@field to string
---@field cc string
---@field bcc string
---@field subject string
---@field date string
---@field message_id string
---@field in_reply_to string
---@field references string
---@field body_text string
---@field headers table<string, string>

---@class lorekit.SHOptions
---@field cwd? string
---@field stdin? string
---@field stdin_file? string
---@field env? table<string, string>
---@field interactive? boolean Attach terminal stdin/stderr; keep stdout captured

---@class lorekit.SHResult
---@field ok boolean
---@field exit_code integer
---@field stdout string
---@field stderr string

---@class lorekit.FetchResult
---@field ok boolean
---@field count? integer
---@field new? integer
---@field timed_out? boolean
---@field error? string

---@class lorekit.SendResult
---@field ok boolean
---@field error? string

---Runs a program without a shell. Command elements are passed as separate
---arguments, so Message-IDs and paths do not need shell quoting.
---@param cmd string[]
---@param opts? lorekit.SHOptions
---@return lorekit.SHResult
function sh(cmd, opts) end

---Reads a file and returns its contents. Raises a Lua error on failure.
---@param path string
---@return string
function read_file(path) end

---Writes contents to a temporary file and returns its path. The file is
---removed when the Lua runtime closes.
---@param contents string
---@return string
function write_tmpfile(contents) end

---Serializes a mail table as an RFC 2822 message.
---@param mail lorekit.Mail
---@return string
function mail_to_rfc2822(mail) end

---Fetches public-inbox threads into a maildir and updates the fetch cache.
---@param maildir string
---@param query string
---@return lorekit.FetchResult
function lorefetch(maildir, query) end

---Sends an RFC 2822 message using the current profile's SMTP configuration.
---@param message string
---@return lorekit.SendResult
function send_smtp(message) end

---Reports progress, or emits a one-line status message when called with text.
---@overload fun(text: string)
---@param done integer
---@param total? integer
---@param note? string
function status(done, total, note) end

---Emits a front-end event. Data must be nil or a JSON-compatible Lua value.
---@param name string
---@param data? any
function event(name, data) end
