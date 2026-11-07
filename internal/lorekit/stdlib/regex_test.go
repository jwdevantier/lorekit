package stdlib

import "testing"

func TestRegex(t *testing.T) {
	runTxtarTests(t, "regex", "match", "extra")
}
