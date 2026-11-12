package neolore

import (
	"context"
	"strings"
	"testing"

	"lorebird.dev/lorekit/internal/lorekit"
)

func TestStatusEventReachesStatusBar(t *testing.T) {
	root := t.TempDir()
	vm := lorekit.NewLuaRuntime(nil)
	if err := vm.Load(`return {profiles={p={maildir="` + root + `",on_fetch=function()
		status("fetching qemu-devel")
		event("status", { text = "second message" })
		return true
	end}}}`); err != nil {
		t.Fatal(err)
	}
	worker := startTestLuaWorker(t, vm)
	m := NewModel(&Config{
		Runtime:  worker,
		Profiles: map[string]lorekit.ResolvedProfile{"p": {Label: "p", Maildir: root}},
		Editor:   []string{"vi"},
	})
	if _, err := worker.FetchAndIndex(context.Background(), "p", root, nil); err != nil {
		t.Fatalf("on_fetch: %v", err)
	}
	for _, want := range []string{"fetching qemu-devel", "second message"} {
		event := <-worker.Events()
		updated, _ := m.Update(luaEventMsg{event: event})
		m = updated.(Model)
		if m.status != want {
			t.Fatalf("status=%q want %q", m.status, want)
		}
		if !strings.Contains(m.View().Content, want) {
			t.Fatalf("status bar missing %q", want)
		}
	}
}
