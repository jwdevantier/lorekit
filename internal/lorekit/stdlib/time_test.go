package stdlib

import "testing"

func TestTime(t *testing.T) {
	runTxtarTests(t, "time", "add_num", "add_str", "now", "parseDuration", "parse", "extra")
}
