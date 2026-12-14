package neolore

import (
	"os"
	"path/filepath"
	"testing"

	"lorebird.dev/lorekit/internal/lorekit"
)

func TestFetchActionRunsLuaIndexesAndReloads(t *testing.T) {
	root := t.TempDir()
	for _, sub := range []string{"cur", "new", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw := []byte("Message-ID: <fetch@example>\nFrom: Alice <alice@example>\nSubject: fetched\nDate: Thu, 01 Jan 2026 00:00:00 +0000\n\nbody\n")
	if err := os.WriteFile(filepath.Join(root, "new", "message"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	vm := lorekit.NewLuaRuntime(nil)
	if err := vm.Load(`return {profiles={test={maildir="` + root + `",on_fetch=function() return true end}}}`); err != nil {
		t.Fatal(err)
	}
	profiles, err := vm.ResolveAllProfiles()
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(&Config{Runtime: startTestLuaWorker(t, vm), Profiles: profiles, Editor: []string{"true"}})
	m.loading = false
	m.activeProfile = "test"
	updated, cmd := m.startFetch()
	m = updated.(Model)
	if cmd == nil || !m.loading {
		t.Fatal("fetch did not start")
	}
	finished := runCmdAs[fetchFinishedMsg](t, cmd)
	if finished.err != nil || finished.indexed != 1 {
		t.Fatalf("finished=%#v", finished)
	}
	updated, reload := m.Update(finished)
	m = updated.(Model)
	if reload == nil {
		t.Fatal("fetch did not schedule reload")
	}
	updated, _ = m.Update(reload())
	m = updated.(Model)
	if len(m.roots) != 1 || firstSubject(m.roots[0]) != "fetched" {
		t.Fatalf("roots=%d status=%q", len(m.roots), m.status)
	}
}

func TestFetchNeedsProfileAndIdleState(t *testing.T) {
	m := NewModel(&Config{Profiles: map[string]lorekit.ResolvedProfile{}, Editor: []string{"true"}})
	updated, cmd := m.startFetch()
	m = updated.(Model)
	if cmd != nil || m.status != "no profile selected" {
		t.Fatalf("status=%q", m.status)
	}
	m = testModel(t)
	m.loading = true
	updated, cmd = m.startFetch()
	m = updated.(Model)
	if cmd != nil || m.status != "another operation is already running" {
		t.Fatalf("status=%q", m.status)
	}
}
