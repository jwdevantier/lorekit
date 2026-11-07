package stdlib

import (
	_ "embed"
	"fmt"

	rt "github.com/arnodel/golua/runtime"
)

//go:embed arr.lua
var arrLuaSource string

func registerArr(r *rt.Runtime) {
	chunk, err := r.CompileAndLoadLuaChunk("arr.lua", []byte(arrLuaSource), rt.TableValue(r.GlobalEnv()))
	if err != nil {
		panic(fmt.Sprintf("load embedded arr.lua: %v", err))
	}
	if _, err := rt.Call1(r.MainThread(), rt.FunctionValue(chunk)); err != nil {
		panic(fmt.Sprintf("initialize arr: %v", err))
	}
}
