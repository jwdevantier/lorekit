package neolore

import (
	"image/color"
	"reflect"
	"testing"
)

type backgroundStyle interface {
	GetBackground() color.Color
}

func TestThemeMergesPropertiesAndPopupActionInheritance(t *testing.T) {
	theme, err := ThemeFromConfig(map[string]map[string]any{
		"action_key":       {"fg": "#FF8800", "bold": false},
		"popup_action_key": {"underline": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	action := theme.groups["action_key"]
	popup := theme.groups["popup_action_key"]
	if action.Foreground != "#FF8800" || action.Bold == nil || *action.Bold {
		t.Fatalf("action override: %#v", action)
	}
	if popup.Foreground != action.Foreground || popup.Bold == nil || *popup.Bold || popup.Underline == nil || !*popup.Underline {
		t.Fatalf("popup inheritance: %#v", popup)
	}
}

func TestThemeRejectsUnknownGroupPropertyAndType(t *testing.T) {
	for _, config := range []map[string]map[string]any{
		{"not_a_group": {"fg": "#fff"}},
		{"popup_key": {"fg": "#fff"}},
		{"action_key": {"colour": "#fff"}},
		{"action_key": {"bold": "yes"}},
		{"popup": {"border": "octagonal"}},
	} {
		if _, err := ThemeFromConfig(config); err == nil {
			t.Fatalf("accepted invalid theme: %#v", config)
		}
	}
}

func TestFloatingWindowsUseAppBackground(t *testing.T) {
	for _, theme := range []Theme{DefaultTheme(), func() Theme {
		got, err := ThemeFromConfig(map[string]map[string]any{
			"app":              {"bg": "#010203"},
			"action_key":       {"bg": "#445566"},
			"popup_action_key": {"underline": true},
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}()} {
		styles := theme.Styles()
		background := styles.App.GetBackground()
		if !reflect.DeepEqual(styles.Popup.GetBorderTopBackground(), background) {
			t.Errorf("popup border background=%v app=%v", styles.Popup.GetBorderTopBackground(), background)
		}
		for name, style := range map[string]backgroundStyle{
			"message header":    styles.MessageHeaderLabel,
			"message value":     styles.MessageHeaderValue,
			"message body":      styles.MessageBody,
			"message quote":     styles.MessageQuote,
			"scrollbar track":   styles.MessageScrollbarTrack,
			"scrollbar thumb":   styles.MessageScrollbarThumb,
			"thread list":       styles.ThreadList,
			"status":            styles.StatusBar,
			"border":            styles.Border,
			"popup":             styles.Popup,
			"popup title":       styles.PopupTitle,
			"popup description": styles.PopupDescription,
			"popup action":      styles.PopupActionKey,
			"help":              styles.Help,
		} {
			if !reflect.DeepEqual(style.GetBackground(), background) {
				t.Errorf("%s background=%v app=%v", name, style.GetBackground(), background)
			}
		}
	}
}

func TestDefaultThemeUsesReadableOrangeContrast(t *testing.T) {
	theme := DefaultTheme()
	header := theme.groups["thread_header"]
	if header.Background != "#D78700" || header.Foreground != "#111315" || header.Bold == nil || !*header.Bold {
		t.Fatalf("column-header contrast: %#v", header)
	}
	selected := theme.groups["thread_selected"]
	if selected.Foreground != "#E0963D" || selected.Background != "#3A2A0C" || selected.Bold == nil || !*selected.Bold {
		t.Fatalf("mail selection: %#v", selected)
	}
	sidebarSelected := theme.groups["sidebar_selected"]
	if sidebarSelected.Foreground != "#E0963D" || sidebarSelected.Background != "#3A2A0C" || sidebarSelected.Bold == nil || !*sidebarSelected.Bold {
		t.Fatalf("sidebar selection: %#v", sidebarSelected)
	}
	if theme.groups["app"].Background != "#2A2F35" {
		t.Fatalf("app background: %#v", theme.groups["app"])
	}
	if _, overridden := theme.groups["popup_action_key"]; overridden {
		t.Fatal("default popup_action_key should inherit action_key")
	}
}
