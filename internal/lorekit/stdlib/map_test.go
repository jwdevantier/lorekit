package stdlib

import "testing"

func TestMap(t *testing.T) {
	runTxtarTests(t, "map",
		"any",
		"all",
		"mapval",
		"mapkey",
		"filter",
		"reduce",
		"extra",
	)
}
