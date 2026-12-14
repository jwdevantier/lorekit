# Debugging UI glitches in neolore

An outline of how to attack "the screen looks wrong" reports. The order matters:
each step is cheaper and more decisive than the next, so stop as soon as one
answers the question.

## 0. Classify before touching code

Every TUI glitch is one of three things. Naming the class decides the whole
workflow.

- **Frame bug** — `Model.View()` returns the wrong string (wrong line count,
  wrong line width, missing rows, control characters). Reproducible in a unit
  test, no terminal involved.
- **Layout-transition bug** — the frame is correct but the renderer was asked to
  turn the *previous* frame into this one by diffing, and it failed across a
  shape change (panel open/close, sidebar toggle, popup, resize).
- **Terminal/renderer bug** — the frame was emitted correctly and the terminal
  dropped or misplaced cells (hardware scroll, erase-in-line/display, wrap,
  cursor desync).

Write down which one you think it is, and what evidence would disprove it.

## 1. Prove or disprove a frame bug first (minutes)

- Look at the pixels/geometry, not the prose: count *cell rows*, not pixels.
  (An 18 px cell height on a 1063 px screenshot = 59 rows; derive the cell grid
  from a known glyph column and work in cells from there.)
- In a test, render the state and assert the *invariant*, not the pixels:
  - `strings.Split(view.Content, "\n")` has exactly `m.height` lines;
  - every line is exactly `m.width` cells (`lipgloss.Width`, after stripping
    ANSI) — wider means the terminal wraps it, shorter means the renderer pads
    or erases;
  - no control characters outside escape sequences (a TAB or ESC in a subject
    desyncs the terminal while the frame math still counts one cell);
  - expected panels sit at the expected rows (status above the bottom panel,
    which-key footer on the last row).
- Do it over a matrix: sizes (`200x59`, `120x40`, `80x24`, odd, tiny) × states
  (default, sidebar off, menu, submenu, search, help, reader, draft menu).
  `internal/neolore/frame_test.go` is the template; extend it, don't replace it.
- If the invariant fails, the bug is in Go, and you are done without a terminal.

## 2. Reproduce end to end, headlessly (the pty + emulator harness)

Keep this out of the repo (it would add a dependency and churn `vendorHash`).
A scratch module in `/tmp` is enough.

Recipe that works:

- `open("/dev/ptmx")`, `TIOCSPTLCK` unlock, `TIOCGPTN` for the slave name.
- `TIOCSWINSZ` on the master to set rows/cols *before* starting the child.
- Spawn the real binary with `stdin/stdout/stderr = slave` and
  `SysProcAttr{Setsid: true, Setctty: true}`; `TERM` set explicitly.
- Feed the master through a VT emulator (`github.com/charmbracelet/x/vt`,
  `NewEmulator(w, h)`, `CellAt(x, y)`).
- **Drain the emulator's reply pipe back into the master**
  (`io.Copy(master, emu)`). Without this the emulator blocks on the first
  terminal query (DA1, DECRQM, OSC 11) and everything hangs.
- Snapshot the cell grid **before** sending `q`: leaving the alt screen wipes
  the emulator's screen and you will only see blank rows.
- Check the invariant on the *settled* grid (after ~1 s of quiescence), not on
  every read chunk: mid-flush chunks legitimately show half-painted frames. Log
  transient frames separately if a glitch may be sticky-after-transient.
- Skip frames until the first one containing the element you are checking (the
  very first frames are partially painted by design).

Then vary one axis at a time:

- **size** — every row/column boundary you can think of, including sizes below
  the model's placeholder size (`NewModel` starts at 100x30).
- **state sequence** — the keys that reach the layout in question, and always
  both directions (open *and* close), because the artifact usually lives in the
  transition.
- **timing** — launch, then resize (`TIOCSWINSZ` + SIGWINCH) at 40 ms, 200 ms, …
- **environment** — `TERM` (`xterm-256color`, `kitty`, `ghostty`, `tmux-256color`,
  `linux`), `COLORTERM`, colour profile, `LANG`.
- **repetition** — if it is a race, run ≥10 iterations; one clean run proves
  nothing.

## 3. Shrink to a fake model

If the real app reproduces it but the cause is unclear, replace the app with a
~100-line `tea.Program` that renders the same *shape* (N body lines with a
`│` column, status row, keybar or panel) and nothing else. This removes mail,
Lua and timing noise, and lets you bisect the exact transition (line-count
change, panel height change, width change) in seconds. If the fake model
reproduces it, the trigger is a pure rendering pattern; if not, it is app state.

## 4. Read the renderer before blaming the app

The stack is `charm.land/bubbletea/v2` → `cursed_renderer.go` →
`ultraviolet/terminal_renderer.go`. The parts that actually matter:

- `cursedRenderer.flush`: rebuilds the whole `cellbuf` every frame
  (`Clear()` + `content.Draw`), compares `View` values for the early return,
  and calls `scr.Render`.
- `TerminalRenderer.Render`: only rows that are *touched* or *damaged* get
  `paintLine`d; `clearBottom` may emit a trailing `ED0`; `scrollOptimize` may
  replace a diff with a hardware scroll + region repaint.
- `paintLine` → `transformLine` (cell diff, `ECH`/`EL0`/`ICH`/`DCH`
  optimisations, which assume background-colour erase) or `repaintLine` (drift
  rows: wide cells, glyphs the two width models disagree about).
- Known sharp edges: erases (`EL0`, `ECH`, `ED0`, `IL`/`DL`, DECSTBM scrolling)
  and any cursor move the model believes but the terminal did not perform. A
  desync is usually *sticky*, because the model keeps claiming the cells are
  correct.
- Check which path the app takes: `tFullscreen` (set when alt screen is
  entered), `tRelativeCursor`, hard tabs, sync updates (mode 2026). If the app's
  frame is exactly the terminal size, `partialClear` (inline shrink) should never
  fire — if it does, the app is drawing a frame of the wrong height.

## 5. Then fix, in this order

1. Make the *frame* correct and invariant (exact `width`×`height`, ANSI-aware
   clipping of popups, sanitised text, no line wider than the terminal).
2. Never ask the renderer to diff across a layout change: compute a layout
   signature (width, height, body height, sidebar, popup) and request a full
   repaint (`tea.ClearScreen`) whenever it changes — **batched with whatever
   work the update also scheduled**; a layout change and "work to do" are
   independent.
3. Guarantee one full repaint after the startup placeholder frame is replaced by
   real data.
4. Only then consider working around renderer behaviour, and say clearly in the
   commit message which upstream assumption you are avoiding.

## 6. Regressions

- Add the case to the frame-invariant matrix (cheap, deterministic).
- If the bug was a transition, add a test that asserts the *repaint request*
  (e.g. the update returns a batch containing `tea.ClearScreen`), because the
  visual outcome cannot be asserted without a terminal.
- Do not add a VT-emulator dependency for tests; if a black-box test ever becomes
  necessary, propose it explicitly (it changes `go.mod` and `vendorHash`).

## 7. What to ask for when someone reports a glitch

- Raw capture of the session (`script -f out.log -c neolore`, or
  `tmux capture-pane -e -p`) plus the same session from a fixed size.
- Terminal emulator + `TERM` + `COLORTERM`, terminal size in cells, and whether
  the terminal is under tmux/screen.
- The exact keystrokes (and whether the artifact is sticky, or disappears after
  the next keypress).
- Ideally two screenshots at different times, so "transient" vs "stuck" is known
  without guessing.
