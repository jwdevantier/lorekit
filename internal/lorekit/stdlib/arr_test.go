package stdlib

import "testing"

func TestArr(t *testing.T) {
	runTxtarTests(t, "arr",
		"first",
		"any",
		"all",
		"map",
		"filter",
		"sort",
		"reduce",
		"reverse",
		"extra",
	)
}
