-- workflows/ci.lua -- lorekit CI gate: tests, formatting, build.
--
--   makac run workflows/ci.lua
--
-- Assumes Go is already on PATH: run inside `nix develop` (or any environment
-- with a suitable toolchain). The workflow does not enter a devshell itself.
--
-- Every check runs even if an earlier one fails, so one invocation reports the
-- whole picture; the run exits non-zero with a summary when anything failed.

local root = PROJECT_DIR or makac.fs.path_join(SCRIPT_DIR, "..")

-- Binaries are built into a throwaway directory so the checkout stays clean.
local bindir = makac.fs.mktemp_dir("lorekit-ci-bin-")
local cleanup <close> = makac.defer(function()
    makac.fs.open_dir(bindir):remove(".")
end)

-- Failures are accumulated instead of aborting, then reported together.
local failures = {}
local function fail(fmt, ...)
    failures[#failures + 1] = fmt:format(...)
end

-- CGO off matches the flake's release builds and needs no C toolchain;
-- modernc.org/sqlite is pure Go and already ships FTS5.
local env = { CGO_ENABLED = "0" }

-- Every check is "failure as data": ignore_exit_code keeps makac from
-- aborting so the remaining checks still run.
local function run(name, cmd, opts)
    opts = opts or {}
    return step {
        name = name,
        uses = "shell",
        with = {
            cmd = cmd,
            chdir = root,
            env = env,
            timeout_s = opts.timeout_s or 300,
            ignore_exit_code = true,
            on_line = opts.on_line,
        },
    }
end

local toolchain = run("go version", { "go", "version" }, { timeout_s = 60 })
if toolchain.out.code ~= 0 then
    error("no usable Go toolchain on PATH: " .. (toolchain.out.stderr or ""), 0)
end
io.write(toolchain.out.stdout)
io.stdout:flush()

local tests = run("go test", { "go", "test", "-count=1", "./..." }, {
    timeout_s = 600,
    on_line = function(line) io.stderr:write(line, "\n") end,
})
if tests.out.timed_out then
    fail("go test ./... timed out")
elseif tests.out.code ~= 0 then
    fail("go test ./... failed (exit %d)", tests.out.code)
end

-- Non-mutating check: `gofmt -l` names exactly the files `gofmt -w` would
-- rewrite. A dirty tree is an error, but later checks still run.
local format = run("gofmt check", { "gofmt", "-l", "." }, { timeout_s = 120 })
local unformatted = {}
for line in (format.out.stdout or ""):gmatch("[^\n]+") do
    unformatted[#unformatted + 1] = line
end
if format.out.code ~= 0 then
    local stderr = (format.out.stderr or ""):gsub("%s+$", "")
    fail("gofmt -l . failed (exit %d): %s", format.out.code, stderr)
elseif #unformatted > 0 then
    table.sort(unformatted)
    fail("gofmt: %d file(s) need formatting (run `gofmt -w %s`)", #unformatted, table.concat(unformatted, " "))
end

local build = run("go build", {
    "go", "build", "-trimpath", "-o", tostring(bindir) .. "/", "./cmds/...",
}, { timeout_s = 600 })
if build.out.timed_out then
    fail("go build ./cmds/... timed out")
elseif build.out.code ~= 0 then
    io.stderr:write(build.out.stderr)
    fail("go build ./cmds/... failed (exit %d)", build.out.code)
else
    for _, program in ipairs({ "lorekit", "neolore" }) do
        if makac.fs.stat(makac.fs.path_join(bindir, program)) == nil then
            fail("go build produced no %s binary", program)
        end
    end
end

if #failures > 0 then
    io.stderr:write(("\nci: %d check(s) failed\n"):format(#failures))
    for _, message in ipairs(failures) do
        io.stderr:write("  - ", message, "\n")
    end
    error(("%d check(s) failed"):format(#failures), 0)
end

print("ci: all checks passed")
