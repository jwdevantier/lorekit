# Neolore Lua standard library

The Lua runtime embedded in Neolore provides the global tables `arr`, `map`,
`path`, `str`, `json`, `time`, `regex`, and `http`. They are registered before
configuration or hooks run; no `require` call is needed. Lua's built-in standard
libraries remain available.

LuaLS annotations for these APIs are in `internal/lorekit/stdlib/*.d.lua`.
Neolore embeds them together with runtime and configuration annotations and
installs them into `~/.config/neolore/.lua-defs` on startup. It creates a
workspace `.luarc.json` that points lua-language-server at that directory when
no configuration exists. An existing user-managed `.luarc.json` or
`.luarc.jsonc` is never overwritten; neolore warns if it does not reference
`.lua-defs`.

## Errors and return conventions

Functions with a documented `error` result return either their normal result or
`(nil, error-string)`. This includes invalid arguments, malformed input, and I/O
failures where applicable. Error strings are values, not raised Lua errors, so
callers can handle them directly:

```lua
local value, err = json.decode('{"answer": 42}')
if err ~= nil then
    status("invalid JSON: " .. err)
else
    status(value.answer)
end
```

There are deliberate exceptions:

- `arr` and `map` are pure Lua helpers. Invalid arguments and callback failures
  raise ordinary Lua errors, which can be caught with `pcall`.
- `path.exists`, `path.isfile`, and `path.isdir` return `false` when `stat`
  fails, including when the path does not exist.
- A regex with no match returns `nil` from `match`, without an error string.

## `arr`

Array operations traverse the `ipairs` prefix: integer keys from 1 through the
first absent value. Predicate callbacks use normal Lua truthiness.

* `arr.first(t, fn)`
    * Callback: `fn(value)`
    * First truthy-match value, or `nil`; stops at the first match.
* `arr.any(t, fn)`
    * Callback: `fn(value)`
    * `true` if any callback result is truthy; short-circuits.
* `arr.all(t, fn)`
    * Callback: `fn(value)`
    * `true` if all results are truthy; short-circuits on false/nil.
* `arr.map(t, fn)`
    * Callback: `fn(value)`
    * New array of transformed values; does not mutate `t`.
* `arr.filter(t, fn)`
    * Callback: `fn(value)`
    * New array containing values with truthy callback results.
* `arr.sort(t, fn?)`
    * Callback: `fn(a, b)`
    * Sorts `t` **in place** and returns the same table. Omit `fn` for the
      default Lua ordering.
* `arr.reduce(t, fn, init)`
    * Callback: `fn(accumulator, value)`
    * Final accumulator, starting with `init`.
* `arr.reverse(t)`
    * Reverses `t` **in place** and returns the same table.

For an empty array, `first` returns `nil`, `any` returns `false`, `all` returns
`true`, `map`/`filter` return empty arrays, and `reduce` returns `init`.

```lua
local names = {"delta", "alpha", "charlie"}
local short = arr.filter(names, function(value)
    return str.length(value) < 6
end)
arr.sort(short)
status(table.concat(short, ", ")) -- alpha, delta

local total = arr.reduce({1, 2, 3}, function(acc, value)
    return acc + value
end, 0) -- 6
```

## `map`

`map` helpers traverse all key/value pairs with `pairs`. Iteration order is not
specified; callbacks and reductions must not depend on it. Predicate callbacks
use Lua truthiness.

* `map.any(m, fn)`
    * Callback: `fn(key, value)`
    * `true` if any result is truthy; short-circuits.
* `map.all(m, fn)`
    * Callback: `fn(key, value)`
    * `true` if all results are truthy; short-circuits on false/nil.
* `map.mapval(m, fn)`
    * Callback: `fn(value)`
    * New table with original keys and transformed values.
* `map.mapkey(m, fn)`
    * Callback: `fn(key)`
    * New table with transformed keys and original values.
* `map.filter(m, fn)`
    * Callback: `fn(key, value)`
    * New table retaining pairs with truthy callback results.
* `map.reduce(m, fn, init)`
    * Callback: `fn(accumulator, value)`
    * Final accumulator; keys are not passed to the callback.

These functions return new tables rather than modifying `m` (except for the
scalar results from `any`, `all`, and `reduce`). A transformed key must not be
`nil`; if multiple keys map to the same key, which value wins is unspecified.
For an empty map, `any` is `false`, `all` is `true`, transformations return empty
tables, and `reduce` returns `init`.

```lua
local labels = {personal = "alice@example.test", work = "bob@example.test"}
local upper = map.mapval(labels, function(value)
    return str.upper(value)
end)
local work_only = map.filter(labels, function(key, value)
    return key == "work"
end)
```

## `path`

Paths use Go's `path/filepath` semantics and the host platform's separators.
They are not shell commands and perform no shell expansion.

* `path.exists(path)`
    * `true` if `stat` succeeds, otherwise `false`.
* `path.isfile(path)`
    * `true` if `stat` succeeds and the target is not a directory.
* `path.isdir(path)`
    * `true` if `stat` succeeds and the target is a directory.
* `path.join(...)`
    * Joined/cleaned path. With no elements, returns `""`.
* `path.dirname(path)`
    * Directory portion of the path.
* `path.basename(path)`
    * Final path element.
* `path.list(dir)`
    * Array of entry names, sorted by filename, or `(nil, error)`.
    * Entries are names, not full paths.
* `path.mkdir(dir)`
    * Creates the directory and missing parents with mode `0755`.
    * Returns `true` or `(nil, error)`. Existing directories succeed.
* `path.copy(src, dst)`
    * Copies file contents, creates or truncates `dst`, preserves the source
      mode.
    * Returns `true` or `(nil, error)`. Parent directories are not created.

```lua
local cache = path.join("/tmp", "neolore-example")
local ok, err = path.mkdir(cache)
if not ok then
    status(err)
end

if path.isdir(cache) then
    for _, name in ipairs(path.list(cache)) do
        print(path.join(cache, name))
    end
end
```

## `str`

String replacement and separators are **literal**, not Lua patterns or regular
expressions.

* `str.contains(s, substr)`
    * Whether `s` contains `substr`.
* `str.starts_with(s, prefix)`
    * Whether `s` starts with `prefix`.
* `str.ends_with(s, suffix)`
    * Whether `s` ends with `suffix`.
* `str.length(s)`
    * Number of Unicode code points (runes), not bytes.
* `str.split(s, sep)`
    * Array of pieces around every literal `sep`.
* `str.join(strs, sep)`
    * Array elements joined by `sep`.
* `str.lstrip(s)`
    * Removes leading space, tab, LF, and CR characters.
* `str.rstrip(s)`
    * Removes trailing space, tab, LF, and CR characters.
* `str.strip(s)`
    * Removes leading and trailing Unicode whitespace.
* `str.lower(s)`
    * Unicode lowercase mapping.
* `str.upper(s)`
    * Unicode uppercase mapping.
* `str.replace(s, old, new, n?)`
    * Replaces at most `n` literal occurrences.
    * Omitted or negative `n` replaces all; `0` replaces none.
* `str.slice(s, start, end?)`
    * Rune substring described below.

`length` and `slice` operate on Unicode code points, not UTF-8 bytes. A code
point is not necessarily a user-perceived grapheme cluster.

`slice` uses a one-based, inclusive `start` and an exclusive `end`. Omitting
`end` uses `length + 1`, so the remainder of the string is returned. Negative
indexes are converted as `length + index + 1`; endpoints are clamped to the
available range. An empty or reversed range returns `""`.

```lua
print(str.length("aé🙂z"))          -- 4
print(str.slice("aé🙂z", 2, 3))     -- é🙂
print(str.slice("aé🙂z", -2))       -- 🙂z
print(str.replace("a.b a.b", ".", ":")) -- a:b a:b
print(table.concat(str.split("a,b,c", ","), "|")) -- a|b|c
```

## `json`

### `json.encode(value) -> string | nil, error`

Encodes Lua nil, booleans, integers, floats, strings, arrays, and string-keyed
objects. Array keys must be positive, contiguous integers `1..n`; JSON arrays
decode to this same one-based representation.

The encoder rejects, rather than silently dropping or corrupting:

- cyclic tables;
- functions, userdata, threads, and other unsupported values;
- sparse or non-positive integer array keys;
- tables mixing string and integer keys;
- float, boolean, or other non-string object keys;
- numbers that the JSON encoder cannot represent, such as NaN or infinity.

An **empty Lua table encodes as `{}`**. Shared non-cyclic table references are
encoded as repeated JSON values.

### `json.decode(s) -> value | nil, error`

Decodes exactly one JSON value, rejecting trailing non-whitespace data. JSON
objects become string-keyed tables and arrays become one-based tables. Integer
numbers must fit in signed 64 bits; fractional/exponent numbers are decoded as
float64.

JSON `null` becomes Lua `nil`. Consequently, null object members disappear and
null array elements become holes; a resulting sparse array is rejected if it is
encoded again. A top-level `null` returns `nil` with no error.

Empty arrays and objects both decode to empty Lua tables. Since every empty Lua
table encodes as `{}`, an empty array does not round-trip as `[]`. These empty
table, empty array, and null conversions are intentionally lossy.

```lua
local encoded, encode_err = json.encode({items = {1, 2}, enabled = true})
-- {"enabled":true,"items":[1,2]} (object key order is not significant)

local decoded, decode_err = json.decode(encoded)
print(decoded.items[2]) -- 2

print(json.encode({}))                 -- {}
print(tostring(json.decode("null"))) -- nil
```

## `time`

Time parsing and formatting use [Go time layouts](https://pkg.go.dev/time#pkg-constants),
where the reference date is `Mon Jan 2 15:04:05 MST 2006`.

* `time.now()`
    * Opaque time object for the current time in **UTC**.
* `time.parse(layout, value)`
    * Parsed time object or `(nil, error)`.
* `time.parseDuration(value)`
    * Duration in seconds, or `(nil, error)`.
    * Whole seconds are returned as integers; fractional seconds as floats.

When `time.parse` parses a layout/value without zone information, Go returns
UTC. If the layout includes an explicit zone or numeric offset, the parsed
object retains that location/offset; it is not implicitly converted to UTC.
Lua's `os.date` remains available separately for local-time formatting.

Duration strings use Go syntax such as `"500ms"`, `"1.25s"`, `"-15m"`, or
`"1h30m"`. Invalid or out-of-range durations return `(nil, error)`.

Time objects support these methods:

* `t:year()`, `t:month()`, `t:day()`
    * Calendar year, numeric month (1–12), and day of month.
* `t:hour()`, `t:minute()`, `t:second()`
    * Clock components.
* `t:unix()`
    * Unix timestamp in whole seconds.
* `t:format(layout)`
    * Formatted string using a Go layout.
* `t:add(duration)`
    * A **new** time object. Numeric durations are seconds (fractions allowed);
      strings use duration syntax. The original object is unchanged.

Time objects are opaque userdata with protected metatables. They expose no
mutable `_time` field.

```lua
local t = assert(time.parse("2006-01-02 15:04", "2026-02-25 10:00"))
local later = assert(t:add("1h30m"))
print(later:format("2006-01-02 15:04")) -- 2026-02-25 11:30
print(time.parseDuration("500ms"))       -- 0.5
print(time.now():format("MST"))         -- UTC
```

## `regex`

### `regex.compile(pattern) -> regex | nil, error`

Compiles Go's RE2 regular-expression syntax. RE2 provides Unicode character
classes and bounded execution, but does not support backreferences or
lookaround assertions. Lua's built-in pattern functions such as `string.match`
and `string.gsub` are independent and remain unchanged.

Compiled objects provide:

- `re:test(value) -> boolean`: returns whether the first match exists. Strings
  and numbers are tested after string conversion; other non-string values
  return `false`.
- `re:match(value) -> table | nil`: returns the first match, or `nil` if there
  is no match. Non-string values other than numbers return `nil`.

A successful match table contains the full match at numeric index `0`, followed
by capture groups at indexes `1`, `2`, and so on. Non-empty named captures are
also available under their names. Unmatched or empty named captures are not
added as named fields. An empty overall match still returns a table whose `[0]`
value is `""`.

Regex objects are opaque userdata with protected metatables and no mutable
`_regex` field.

```lua
local re = assert(regex.compile("(?P<year>\\d+)-(\\d+)-(?P<day>\\d+)"))
local match = re:match("2026-02-25")
print(match[0])   -- 2026-02-25
print(match.year) -- 2026
print(match[2])   -- 02
print(match.day)  -- 25
print(re:test("not a date")) -- false
```

## `http`

`http` is a synchronous HTTP **client-only** API. It has no server, router,
cookie, or session API and does not expose a Go client object. All requests use
request contexts, reusable Go clients, and shared transport connection pooling.

### Requests

```text
http.get(url, opts?)    -> response | nil, error
http.delete(url, opts?) -> response | nil, error
http.put(url, opts?)    -> response | nil, error
http.post(url, opts?)   -> response | nil, error
```

`opts` is an optional table:

- `query`: table of query keys/values. Strings and numbers are converted to
  strings and URL-encoded. These parameters are added to existing URL query
  parameters rather than replacing them.
- `headers`: table of request header keys/values; strings and numbers are
  converted to strings.
- `body`: request body string, used by `put` and `post`.

A successful exchange returns a response table even for a non-2xx status:

```lua
response = {
    status = 200,                 -- integer HTTP status
    headers = {["Content-Type"] = "text/plain"}, -- first value per header
    body = "response body",
}
```

Malformed URLs/options, request construction failures, transport errors,
cancellation/timeouts, body-read errors, and oversized bodies return
`(nil, error)`. A response with status 404, 500, etc. is not itself an error.

```lua
local response, err = http.post("http://127.0.0.1:8080/search", {
    query = {list = "linux-mm", limit = 20},
    headers = {["X-Client"] = "neolore"},
    body = "literal request body",
})
if response == nil then
    status(err)
else
    print(response.status, response.body)
end
```

### Reusable clients

```text
http.client(opts?) -> client | nil, error
```

Creates an opaque reusable client with methods `client:get(url, opts?)`,
`client:delete(url, opts?)`, `client:put(url, opts?)`, and
`client:post(url, opts?)`. Their request options and results are identical to
the top-level functions. Top-level `http.get`/`delete`/`put`/`post` are shortcuts
through a reusable default client.

Client options are:

* `timeout`
    * Positive finite number of seconds for the total request, including
      reading the body. Fractions are allowed.
    * Default: 30 seconds.
* `max_response_size`
    * Positive integer maximum response-body size in bytes.
    * Default: 8 MiB (`8388608` bytes).

Omit either option to inherit its default. Zero/negative values, NaN, infinity,
wrong types, fractional byte limits, and numeric overflow are rejected with
`(nil, error)`. The body reader reads at most one byte beyond the configured
limit, closes the body on every path, and returns an error rather than silently
truncating an oversized response.

```lua
local client = assert(http.client({
    timeout = 2.5,
    max_response_size = 1024 * 1024,
}))
local response, err = client:get("http://127.0.0.1:8080/health")
```
