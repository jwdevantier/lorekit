package neolore

import (
	"strings"
	"testing"

	"lorebird.dev/lorekit/internal/lorekit"
)

func TestStatusEventReachesStatusBar(t *testing.T) {
	vm := lorekit.NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp",on_fetch=function()
		status("fetching qemu-devel")
		event("status", { text = "second message" })
		return true
	end}}}`); err != nil {
		t.Fatal(err)
	}
	m := NewModel(&Config{
		Runtime:  vm,
		Profiles: map[string]lorekit.ResolvedProfile{"p": {Label: "p", Maildir: "/tmp"}},
		Editor:   []string{"vi"},
	})
	if ok, err := vm.CallOnFetch("p", "/tmp"); err != nil || !ok {
		t.Fatalf("on_fetch: ok=%v err=%v", ok, err)
	}
	for _, want := range []string{"fetching qemu-devel", "second message"} {
		text := <-m.statusQueue
		updated, _ := m.Update(statusEventMsg{text: text})
		m = updated.(Model)
		if m.status != want {
			t.Fatalf("status=%q want %q", m.status, want)
		}
		if !strings.Contains(m.View().Content, want) {
			t.Fatalf("status bar missing %q", want)
		}
	}
}
