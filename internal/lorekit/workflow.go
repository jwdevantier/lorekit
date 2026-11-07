package lorekit

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
)

// FetchAndIndex is the non-GUI fetch workflow used by CLI and TUI:
// install the progress sink, run the effective on_fetch hook, skip indexing
// when it returns false, otherwise update the profile index and report
// scanner progress with the Lorebird "indexing" note.
func (vm *LuaRuntime) FetchAndIndex(ctx context.Context, label, maildir string, progress ProgressSink) (int, error) {
	if progress != nil {
		previous := vm.progress
		vm.progress = progress
		defer func() { vm.progress = previous }()
	}
	sink := vm.progress

	ok, err := vm.CallOnFetch(label, maildir)
	if err != nil || !ok {
		return 0, err
	}
	db, err := OpenIndex(IndexPath(maildir))
	if err != nil {
		return 0, err
	}
	defer db.Close()

	var last time.Time
	return IndexMaildir(ctx, db, maildir, func(scanned, total int) {
		if sink == nil {
			return
		}
		// Throttle like the Lorebird frontend: always report the final
		// batch, otherwise at most ~10 Hz.
		now := time.Now()
		if scanned < total && now.Sub(last) < 100*time.Millisecond {
			return
		}
		last = now
		totalValue := uint64(total)
		sink(Progress{Done: uint64(scanned), Total: &totalValue, Note: "indexing"})
	})
}

// SendMail is the non-GUI send lifecycle used by CLI and TUI. It mirrors
// Lorebird's lua_thread send dispatch:
//
//  1. autosave the composed mail as a draft before invoking the hook, so a
//     failed delivery does not lose the message;
//  2. run the effective on_send hook (profile, then global), or fall back to
//     the profile's SMTP config when no hook is defined;
//  3. on success, append the delivered message to Sent and delete the draft;
//  4. on failure/error, retain the draft.
//
// Hook modifications to the mail table are used for the delivered message,
// including the copy appended to Sent.
func (vm *LuaRuntime) SendMail(label string, message Mail) (Mail, bool, error) {
	profile, err := vm.ResolveProfile(label)
	if err != nil {
		return message, false, err
	}

	var draftsDir, sentDir, draftID string
	if profile.Maildir != "" {
		draftsDir = filepath.Join(profile.Maildir, DraftsSubdir)
		sentDir = filepath.Join(profile.Maildir, SentSubdir)
		draftID = message.DraftID()
		// Best effort, matching Lorebird: a draft failure must not prevent
		// the user from sending.
		_, _ = SaveDraft(draftsDir, draftID, []byte(message.ToRFC2822()))
	}

	delivered, ok, err := vm.DeliverOnSend(label, message)
	if err != nil {
		return delivered, false, err
	}
	if !ok {
		return delivered, false, fmt.Errorf("on_send hook returned false — delivery failed")
	}
	if profile.Maildir != "" {
		// The message is already delivered; keep going even if the Sent
		// copy or draft cleanup fails.
		_, _ = AppendSent(sentDir, []byte(delivered.ToRFC2822()))
		_ = DeleteDraft(draftsDir, draftID)
	}
	return delivered, true, nil
}
