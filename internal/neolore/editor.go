package neolore

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"lorebird.dev/lorekit/internal/lorekit"
)

var (
	rfcHeaderSeparator    = []byte("\n\n")
	editorHeaderSeparator = []byte("\n---\n")
)

// draftForEditor makes the RFC header/body boundary visible without storing the
// marker in the draft or putting it on the wire.
func draftForEditor(raw []byte) ([]byte, error) {
	index := bytes.Index(raw, rfcHeaderSeparator)
	if index < 0 {
		return nil, fmt.Errorf("draft has no RFC header/body separator")
	}
	result := make([]byte, 0, len(raw)+3)
	result = append(result, raw[:index]...)
	result = append(result, editorHeaderSeparator...)
	result = append(result, raw[index+len(rfcHeaderSeparator):]...)
	return result, nil
}

// draftFromEditor restores the standard RFC separator. Only the first marker
// is special, so a body may itself contain lines consisting of "---".
func draftFromEditor(edited []byte) ([]byte, error) {
	index := bytes.Index(edited, editorHeaderSeparator)
	if index < 0 {
		return nil, fmt.Errorf("edited draft is missing the --- header/body separator")
	}
	raw := make([]byte, 0, len(edited)-3)
	raw = append(raw, edited[:index]...)
	raw = append(raw, rfcHeaderSeparator...)
	raw = append(raw, edited[index+len(editorHeaderSeparator):]...)
	if _, err := lorekit.MailFromRaw(raw); err != nil {
		return nil, fmt.Errorf("invalid edited draft: %w", err)
	}
	return raw, nil
}

func prepareDraftEditor(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	edited, err := draftForEditor(raw)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".edit-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(edited); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	ok = true
	return tmpPath, nil
}

func finishDraftEditor(path, editPath string, editorErr error) error {
	if editorErr != nil {
		return editorErr
	}
	edited, err := os.ReadFile(editPath)
	if err != nil {
		return err
	}
	raw, err := draftFromEditor(edited)
	if err != nil {
		return err
	}
	_, err = lorekit.SaveDraft(filepath.Dir(path), filepath.Base(path), raw)
	return err
}
