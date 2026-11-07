package stdlib

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	rt "github.com/arnodel/golua/runtime"
)

func TestPath(t *testing.T) {
	runTxtarTestsWithSetup(t, "path", setupPathExample,
		"exists",
		"join",
		"dirname",
		"basename",
		"extra",
	)
}

func setupPathExample(t *testing.T, r *rt.Runtime, tmpdir string) {
	t.Helper()
	source := filepath.Join(tmpdir, "source.txt")
	if err := os.WriteFile(source, []byte("copied contents"), 0o640); err != nil {
		t.Fatalf("create path fixture: %v", err)
	}
	// WriteFile is subject to umask; the mode comparison must be exact.
	if err := os.Chmod(source, 0o640); err != nil {
		t.Fatalf("set path fixture mode: %v", err)
	}
	r.SetEnvGoFunc(r.GlobalEnv(), "_test_file_mode", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		path, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		mode := fmt.Sprintf("%04o", info.Mode().Perm())
		return c.PushingNext1(t.Runtime, rt.StringValue(mode)), nil
	}, 1, false)
}
