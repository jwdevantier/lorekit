package lorekit

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Key sequences use Bubble Tea's canonical keystroke names internally. Special
// key notation is case-insensitive; ordinary printable characters retain case.
var keyNames = map[string]string{
	"spc": "space", "space": "space",
	"tab": "tab", "cr": "enter", "enter": "enter", "return": "enter",
	"esc": "esc", "escape": "esc", "bs": "backspace", "backspace": "backspace",
	"up": "up", "down": "down", "left": "left", "right": "right",
	"pgup": "pgup", "pgdn": "pgdown", "pgdown": "pgdown",
	"home": "home", "end": "end", "del": "delete", "delete": "delete",
	"insert": "insert",
	"f1":     "f1", "f2": "f2", "f3": "f3", "f4": "f4", "f5": "f5", "f6": "f6",
	"f7": "f7", "f8": "f8", "f9": "f9", "f10": "f10", "f11": "f11", "f12": "f12",
}

var modifierNames = map[string]string{
	"c": "ctrl", "ctrl": "ctrl",
	"a": "alt", "alt": "alt", "m": "alt", "meta": "meta",
	"s": "shift", "shift": "shift",
}

// ParseKeySequence converts notation such as "b<spc>c", "<C-x>", and
// "<S-Tab>" into canonical Bubble Tea keystrokes.
func ParseKeySequence(input string) ([]string, error) {
	if input == "" {
		return nil, fmt.Errorf("key sequence must not be empty")
	}
	var sequence []string
	for offset := 0; offset < len(input); {
		if input[offset] != '<' {
			r, size := utf8.DecodeRuneInString(input[offset:])
			if r == utf8.RuneError && size == 1 {
				return nil, fmt.Errorf("invalid UTF-8 at byte %d", offset)
			}
			if r == '\n' || r == '\r' || r == '\t' {
				return nil, fmt.Errorf("control character at byte %d must use <...> notation", offset)
			}
			if r == ' ' {
				sequence = append(sequence, "space")
			} else {
				sequence = append(sequence, string(r))
			}
			offset += size
			continue
		}

		end := strings.IndexByte(input[offset+1:], '>')
		if end < 0 {
			return nil, fmt.Errorf("unterminated special key at byte %d", offset)
		}
		end += offset + 1
		token, err := parseSpecialKey(input[offset+1 : end])
		if err != nil {
			return nil, fmt.Errorf("special key at byte %d: %w", offset, err)
		}
		sequence = append(sequence, token)
		offset = end + 1
	}
	return sequence, nil
}

func parseSpecialKey(input string) (string, error) {
	if input == "" {
		return "", fmt.Errorf("empty key name")
	}
	parts := strings.Split(input, "-")
	base := strings.ToLower(parts[len(parts)-1])
	if base == "lt" && len(parts) == 1 {
		return "<", nil
	}
	if named, ok := keyNames[base]; ok {
		base = named
	} else if len(parts) > 1 {
		raw := parts[len(parts)-1]
		r, size := utf8.DecodeRuneInString(raw)
		if raw == "" || size != len(raw) || r == '\n' || r == '\r' || r == '\t' {
			return "", fmt.Errorf("modified key must be one printable character or a named key")
		}
		base = strings.ToLower(raw)
	} else {
		return "", fmt.Errorf("unknown key %q", input)
	}

	if len(parts) == 1 {
		return base, nil
	}
	seen := make(map[string]bool)
	modifiers := make([]string, 0, len(parts)-1)
	for _, part := range parts[:len(parts)-1] {
		modifier, ok := modifierNames[strings.ToLower(part)]
		if !ok {
			return "", fmt.Errorf("unknown modifier %q", part)
		}
		if seen[modifier] {
			return "", fmt.Errorf("duplicate modifier %q", modifier)
		}
		seen[modifier] = true
	}
	for _, modifier := range []string{"ctrl", "alt", "shift", "meta"} {
		if seen[modifier] {
			modifiers = append(modifiers, modifier)
		}
	}
	if seen["shift"] && len([]rune(base)) == 1 && base >= "a" && base <= "z" {
		return "", fmt.Errorf("use an uppercase character instead of shift+%s", base)
	}
	return strings.Join(append(modifiers, base), "+"), nil
}

// FormatKeySequence returns canonical Vim-style notation for errors and help.
func FormatKeySequence(sequence []string) string {
	var out strings.Builder
	for _, key := range sequence {
		switch {
		case key == "space":
			out.WriteString("<spc>")
		case key == "<":
			out.WriteString("<lt>")
		case len([]rune(key)) == 1 && !strings.Contains(key, "+"):
			out.WriteString(key)
		default:
			out.WriteByte('<')
			out.WriteString(key)
			out.WriteByte('>')
		}
	}
	return out.String()
}
