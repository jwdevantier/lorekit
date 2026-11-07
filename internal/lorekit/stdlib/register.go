// Package stdlib provides Lorekit's additional Lua standard-library modules.
package stdlib

import rt "github.com/arnodel/golua/runtime"

// Register installs the additional standard-library modules into r.
// Individual module registrations are collected here so every Lorekit VM gets
// the same Lua API.
func Register(r *rt.Runtime) {
	registerArr(r)
	registerMap(r)
	registerPath(r)
	registerStr(r)
	registerJSON(r)
	registerTime(r)
	registerRegex(r)
	registerHTTP(r)
}
