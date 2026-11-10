package stdlib

import "embed"

// DefsFS contains the LuaLS annotations for the additional standard-library
// modules. Neolore installs them alongside its runtime annotations.
//
//go:embed *.d.lua
var DefsFS embed.FS
