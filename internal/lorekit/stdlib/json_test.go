package stdlib

import "testing"

func TestJSON(t *testing.T) {
	runTxtarTests(t, "json", "encode", "decode", "extra")
}
