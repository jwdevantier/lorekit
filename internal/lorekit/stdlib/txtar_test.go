package stdlib

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/arnodel/golua/lib"
	rt "github.com/arnodel/golua/runtime"
)

var errDuplicateTxtarFile = errors.New("duplicate file name in archive")

type txtarArchive map[string]string

// parseTxtar parses Phlu's "-- input1 --" / "-- expected1 --" archive format.
func parseTxtar(data []byte) (txtarArchive, error) {
	archive := make(txtarArchive)
	parts := strings.Split(string(data), "\n-- ")
	for _, part := range parts {
		part = strings.TrimPrefix(part, "-- ")
		part = strings.TrimPrefix(part, "--")
		if part == "" {
			continue
		}

		lines := strings.SplitN(part, "--\n", 2)
		if len(lines) < 2 {
			continue
		}
		name := strings.TrimSpace(lines[0])
		contents := strings.TrimPrefix(lines[1], "\n")
		contents = strings.TrimRight(contents, "\n")
		if _, exists := archive[name]; exists {
			return nil, fmt.Errorf("%s: %w", name, errDuplicateTxtarFile)
		}
		archive[name] = contents
	}
	return archive, nil
}

type txtarSetupFunc func(t *testing.T, r *rt.Runtime, tmpdir string)

// runTxtarTests runs suites as module/suite/inputN, for example
// arr/map/input2. Each suite name maps to <module>_<suite>.txtar.
func runTxtarTests(t *testing.T, module string, suites ...string) {
	t.Helper()
	runTxtarTestsWithSetup(t, module, nil, suites...)
}

func runTxtarTestsWithSetup(t *testing.T, module string, setup txtarSetupFunc, suites ...string) {
	t.Helper()
	t.Run(module, func(t *testing.T) {
		for _, suite := range suites {
			t.Run(suite, func(t *testing.T) {
				runTxtarTestWithSetup(t, module+"_"+suite+".txtar", setup)
			})
		}
	})
}

// runTxtarTest executes every consecutive numbered pair in filename in a fresh
// VM. {{TMPDIR}} in inputs and expectations is replaced with a per-example
// temporary directory. Like Phlu's harness, outer whitespace is ignored.
func runTxtarTest(t *testing.T, filename string) {
	t.Helper()
	runTxtarTestWithSetup(t, filename, nil)
}

func runTxtarTestWithSetup(t *testing.T, filename string, setup txtarSetupFunc) {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read txtar: %v", err)
	}
	archive, err := parseTxtar(data)
	if err != nil {
		t.Fatalf("parse txtar: %v", err)
	}

	pairs := 0
	for i := 1; ; i++ {
		// Decimal formatting is required for input10 and later examples.
		suffix := strconv.Itoa(i)
		input, hasInput := archive["input"+suffix]
		expected, hasExpected := archive["expected"+suffix]
		if !hasInput || !hasExpected {
			break
		}
		pairs++
		t.Run("input"+suffix, func(t *testing.T) {
			runTxtarExampleWithSetup(t, filename+"#input"+suffix, input, expected, setup)
		})
	}
	if pairs == 0 {
		t.Fatal("txtar contains no complete input1/expected1 pair")
	}
}

func runTxtarExample(t *testing.T, name, input, expected string) {
	t.Helper()
	runTxtarExampleWithSetup(t, name, input, expected, nil)
}

func runTxtarExampleWithSetup(t *testing.T, name, input, expected string, setup txtarSetupFunc) {
	t.Helper()
	tmpdir := t.TempDir()
	input = strings.ReplaceAll(input, "{{TMPDIR}}", tmpdir)
	expected = strings.ReplaceAll(expected, "{{TMPDIR}}", tmpdir)

	var output bytes.Buffer
	r := rt.New(&output)
	cleanup := lib.LoadAll(r)
	Register(r)
	if setup != nil {
		setup(t, r, tmpdir)
	}
	// Phlu's harness uses lua.State.ToString for each argument: strings and
	// numbers are printed, while other values (including nil) become empty.
	r.SetEnvGoFunc(r.GlobalEnv(), "print", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		for i, value := range c.Etc() {
			if i > 0 {
				output.WriteString("\t")
			}
			if s, ok := value.ToString(); ok {
				output.WriteString(s)
			}
		}
		output.WriteString("\n")
		return c.Next(), nil
	}, 0, true)
	defer func() {
		cleanup()
		r.Close(nil)
	}()

	chunk, err := r.CompileAndLoadLuaChunk(name, []byte(input), rt.TableValue(r.GlobalEnv()))
	if err != nil {
		t.Fatalf("load Lua: %v", err)
	}
	if _, err := rt.Call1(r.MainThread(), rt.FunctionValue(chunk)); err != nil {
		t.Fatalf("run Lua: %v", err)
	}

	got := strings.TrimSpace(output.String())
	want := strings.TrimSpace(expected)
	if got != want {
		t.Fatalf("output mismatch:\n got: %q\nwant: %q", got, want)
	}
}
