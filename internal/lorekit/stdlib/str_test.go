package stdlib

import "testing"

func TestStr(t *testing.T) {
	runTxtarTests(t, "str",
		"contains",
		"starts_with",
		"ends_with",
		"length",
		"split",
		"join",
		"lstrip",
		"rstrip",
		"strip",
		"lower",
		"upper",
		"replace",
		"slice",
		"extra",
	)
}
