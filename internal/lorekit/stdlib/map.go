package stdlib

import (
	_ "embed"
	"fmt"

	rt "github.com/arnodel/golua/runtime"
)

//go:embed map.lua
var mapLuaSource string

func registerMap(r *rt.Runtime) {
	chunk, err := r.CompileAndLoadLuaChunk("map.lua", []byte(mapLuaSource), rt.TableValue(r.GlobalEnv()))
	if err != nil {
		panic(fmt.Sprintf("load embedded map.lua: %v", err))
	}
	if _, err := rt.Call1(r.MainThread(), rt.FunctionValue(chunk)); err != nil {
		panic(fmt.Sprintf("initialize map: %v", err))
	}
}
