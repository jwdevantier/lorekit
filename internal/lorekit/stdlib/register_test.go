package stdlib

import (
	"bytes"
	"testing"

	"github.com/arnodel/golua/lib"
	rt "github.com/arnodel/golua/runtime"
)

func TestRegisterPreservesExistingRuntime(t *testing.T) {
	var output bytes.Buffer
	r := rt.New(&output)
	cleanup := lib.LoadAll(r)
	defer func() {
		cleanup()
		r.Close(nil)
	}()
	r.SetEnv(r.GlobalEnv(), "existing_global", rt.StringValue("unchanged"))

	Register(r)
	for _, name := range []string{"arr", "map", "path", "str", "json", "time", "regex", "http"} {
		if _, ok := r.GlobalEnv().Get(rt.StringValue(name)).TryTable(); !ok {
			t.Fatalf("global %s is not a registered table", name)
		}
	}

	chunk, err := r.CompileAndLoadLuaChunk("registration", []byte(`
print(existing_global, 2 + 2)
return existing_global
`), rt.TableValue(r.GlobalEnv()))
	if err != nil {
		t.Fatal(err)
	}
	value, err := rt.Call1(r.MainThread(), rt.FunctionValue(chunk))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := value.TryString(); !ok || got != "unchanged" {
		t.Fatalf("existing global = %q, %v; want unchanged", got, ok)
	}
	if got, want := output.String(), "unchanged\t4\n"; got != want {
		t.Fatalf("print output = %q; want %q", got, want)
	}
}
