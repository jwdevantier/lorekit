package neolore

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

// StyleSpec is the user-facing schema for one semantic UI group. Nil boolean
// pointers mean "inherit"; explicit false disables a default attribute.
type StyleSpec struct {
	Foreground       string
	Background       string
	Bold             *bool
	Faint            *bool
	Italic           *bool
	Underline        *bool
	Reverse          *bool
	Border           string
	BorderForeground string
}

type Theme struct {
	groups                   map[string]StyleSpec
	popupActionHasBackground bool
}

func boolean(value bool) *bool { return &value }

// DefaultTheme is deliberately centralized: controls never contain color
// decisions. The dark neutrals and single orange accent favor readability.
func DefaultTheme() Theme {
	orange := "#D78700"
	orangeLight := "#E0963D"
	background := "#2A2F35"
	selectionBackground := "#3A2A0C"
	panel := background
	darkText := "#111315"
	text := "#D4D8DC"
	subtle := "#7F8C8D"
	groups := map[string]StyleSpec{
		"app":                     {Foreground: text, Background: background},
		"text":                    {Foreground: text},
		"text_subtle":             {Foreground: subtle},
		"border":                  {Foreground: orange},
		"sidebar":                 {Foreground: text, Background: panel},
		"sidebar_title":           {Foreground: orangeLight, Background: panel, Bold: boolean(true)},
		"sidebar_profile":         {Foreground: text, Background: panel},
		"sidebar_view":            {Foreground: subtle, Background: panel},
		"sidebar_selected":        {Foreground: orangeLight, Background: selectionBackground, Bold: boolean(true)},
		"thread_list":             {Foreground: text},
		"thread_header":           {Foreground: darkText, Background: orange, Bold: boolean(true)},
		"thread_subject":          {Foreground: text},
		"thread_from":             {Foreground: subtle},
		"thread_date":             {Foreground: subtle},
		"thread_selected":         {Foreground: orangeLight, Background: selectionBackground, Bold: boolean(true)},
		"status":                  {Foreground: orangeLight, Bold: boolean(true)},
		"status_keys":             {Foreground: subtle, Background: panel},
		"action_key":              {Foreground: orangeLight, Background: panel, Bold: boolean(true)},
		"popup":                   {Foreground: text, Border: "rounded", BorderForeground: orange},
		"popup_title":             {Foreground: orangeLight, Bold: boolean(true)},
		"popup_description":       {Foreground: text},
		"help":                    {Foreground: text},
		"message_header_label":    {Foreground: orangeLight, Bold: boolean(true)},
		"message_header_value":    {Foreground: text},
		"message_body":            {Foreground: text},
		"message_quote":           {Foreground: "#86A8C8"},
		"message_diff_add":        {Foreground: "#A6C88F"},
		"message_diff_delete":     {Foreground: "#E06C60"},
		"message_diff_meta":       {Foreground: orangeLight},
		"message_scrollbar_track": {Foreground: subtle},
		"message_scrollbar_thumb": {Foreground: orangeLight, Bold: boolean(true)},
		"search_panel":            {Foreground: text, Border: "rounded", BorderForeground: orange},
		"search_input":            {Foreground: text},
		"search_error":            {Foreground: "#E06C60", Bold: boolean(true)},
		"search_icon":             {Foreground: orangeLight, Bold: boolean(true)},
		"whichkey_panel":          {Foreground: text},
		"whichkey_arrow":          {Foreground: orangeLight},
		"whichkey_footer":         {Foreground: subtle},
		"loading":                 {Foreground: orangeLight, Background: panel},
		"error":                   {Foreground: "#E06C60", Bold: boolean(true)},
	}
	return Theme{groups: groups}
}

func ThemeFromConfig(config map[string]map[string]any) (Theme, error) {
	theme := DefaultTheme()
	apply := func(group string, values map[string]any) error {
		if group != "popup_action_key" {
			if _, ok := theme.groups[group]; !ok {
				return fmt.Errorf("unknown theme style group %q", group)
			}
		}
		base := theme.groups[group]
		if group == "popup_action_key" {
			base = theme.groups["action_key"]
		}
		for property, value := range values {
			if err := setStyleProperty(&base, property, value); err != nil {
				return fmt.Errorf("theme.%s.%s: %w", group, property, err)
			}
		}
		theme.groups[group] = base
		return nil
	}
	// Popup actions must always inherit the user's action_key, independent
	// of Go's deliberately randomized map iteration order.
	if values, ok := config["action_key"]; ok {
		if err := apply("action_key", values); err != nil {
			return theme, err
		}
	}
	if values, ok := config["popup_action_key"]; ok {
		_, theme.popupActionHasBackground = values["bg"]
	}
	for group, values := range config {
		if group == "action_key" {
			continue
		}
		if err := apply(group, values); err != nil {
			return theme, err
		}
	}
	return theme, nil
}

func setStyleProperty(style *StyleSpec, property string, value any) error {
	switch property {
	case "border", "border_fg":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("expected string")
		}
		if property == "border" {
			switch text {
			case "rounded", "single", "double", "thick":
			default:
				return fmt.Errorf("unknown border style %q", text)
			}
			style.Border = text
		} else {
			style.BorderForeground = text
		}
		return nil
	case "fg", "bg":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("expected string")
		}
		if property == "fg" {
			style.Foreground = text
		} else {
			style.Background = text
		}
		return nil
	case "bold", "faint", "italic", "underline", "reverse":
		flag, ok := value.(bool)
		if !ok {
			return fmt.Errorf("expected boolean")
		}
		switch property {
		case "bold":
			style.Bold = &flag
		case "faint":
			style.Faint = &flag
		case "italic":
			style.Italic = &flag
		case "underline":
			style.Underline = &flag
		case "reverse":
			style.Reverse = &flag
		}
		return nil
	default:
		return fmt.Errorf("unknown style property")
	}
}

type Styles struct {
	App                   lipgloss.Style
	Sidebar               lipgloss.Style
	SidebarTitle          lipgloss.Style
	SidebarSelected       lipgloss.Style
	ThreadList            lipgloss.Style
	ThreadHeader          lipgloss.Style
	ThreadSelected        lipgloss.Style
	Border                lipgloss.Style
	StatusBar             lipgloss.Style
	KeyBar                lipgloss.Style
	ActionKey             lipgloss.Style
	Popup                 lipgloss.Style
	PopupTitle            lipgloss.Style
	PopupActionKey        lipgloss.Style
	PopupDescription      lipgloss.Style
	Help                  lipgloss.Style
	MessageHeaderLabel    lipgloss.Style
	MessageHeaderValue    lipgloss.Style
	MessageBody           lipgloss.Style
	MessageQuote          lipgloss.Style
	MessageDiffAdd        lipgloss.Style
	MessageDiffDelete     lipgloss.Style
	MessageDiffMeta       lipgloss.Style
	MessageScrollbarTrack lipgloss.Style
	MessageScrollbarThumb lipgloss.Style
	SearchPanel           lipgloss.Style
	SearchInput           lipgloss.Style
	SearchError           lipgloss.Style
	SearchIcon            lipgloss.Style
	WhichKeyPanel         lipgloss.Style
	WhichKeyArrow         lipgloss.Style
	WhichKeyFooter        lipgloss.Style
	Loading               lipgloss.Style
	Error                 lipgloss.Style
}

func (t Theme) Styles() Styles {
	groups := t.groups
	if groups == nil {
		groups = DefaultTheme().groups
	}
	style := func(group string) lipgloss.Style { return makeLipgloss(groups[group]) }
	appBackground := groups["app"].Background
	border := groups["border"]
	if border.Background == "" {
		border.Background = appBackground
	}
	threadList := groups["thread_list"]
	if threadList.Background == "" {
		threadList.Background = appBackground
	}
	threadHeader := groups["thread_header"]
	if threadHeader.Background == "" {
		threadHeader.Background = appBackground
	}
	threadSelected := groups["thread_selected"]
	if threadSelected.Background == "" {
		threadSelected.Background = appBackground
	}
	sidebarSelected := groups["sidebar_selected"]
	if sidebarSelected.Background == "" {
		sidebarSelected.Background = groups["sidebar"].Background
	}
	status := groups["status"]
	if status.Background == "" {
		status.Background = appBackground
	}
	popupBackground := groups["popup"].Background
	if popupBackground == "" {
		popupBackground = groups["app"].Background
	}
	popupAction := groups["action_key"]
	popupActionOverride, hasPopupActionOverride := groups["popup_action_key"]
	if hasPopupActionOverride {
		popupAction = popupActionOverride
	}
	if !t.popupActionHasBackground {
		popupAction.Background = popupBackground
	}
	popup := groups["popup"]
	popup.Background = popupBackground
	popupTitle := groups["popup_title"]
	if popupTitle.Background == "" {
		popupTitle.Background = popupBackground
	}
	popupDescription := groups["popup_description"]
	if popupDescription.Background == "" {
		popupDescription.Background = popupBackground
	}
	help := groups["help"]
	if help.Background == "" {
		help.Background = popupBackground
	}
	whichKeyStyles := make(map[string]StyleSpec)
	for _, group := range []string{"whichkey_panel", "whichkey_arrow", "whichkey_footer"} {
		spec := groups[group]
		if spec.Background == "" {
			spec.Background = appBackground
		}
		whichKeyStyles[group] = spec
	}
	searchStyles := make(map[string]StyleSpec)
	for _, group := range []string{"search_panel", "search_input", "search_error", "search_icon"} {
		spec := groups[group]
		if spec.Background == "" {
			spec.Background = appBackground
		}
		searchStyles[group] = spec
	}
	messageStyles := make(map[string]StyleSpec)
	for _, group := range []string{"message_header_label", "message_header_value", "message_body", "message_quote", "message_diff_add", "message_diff_delete", "message_diff_meta", "message_scrollbar_track", "message_scrollbar_thumb"} {
		spec := groups[group]
		if spec.Background == "" {
			spec.Background = popupBackground
		}
		messageStyles[group] = spec
	}
	return Styles{
		App:                   style("app"),
		Sidebar:               style("sidebar"),
		SidebarTitle:          style("sidebar_title"),
		SidebarSelected:       makeLipgloss(sidebarSelected),
		ThreadList:            makeLipgloss(threadList),
		ThreadHeader:          makeLipgloss(threadHeader),
		ThreadSelected:        makeLipgloss(threadSelected),
		Border:                makeLipgloss(border),
		StatusBar:             makeLipgloss(status),
		KeyBar:                style("status_keys"),
		ActionKey:             style("action_key"),
		Popup:                 makeLipgloss(popup),
		PopupTitle:            makeLipgloss(popupTitle),
		PopupActionKey:        makeLipgloss(popupAction),
		PopupDescription:      makeLipgloss(popupDescription),
		Help:                  makeLipgloss(help),
		MessageHeaderLabel:    makeLipgloss(messageStyles["message_header_label"]),
		MessageHeaderValue:    makeLipgloss(messageStyles["message_header_value"]),
		MessageBody:           makeLipgloss(messageStyles["message_body"]),
		MessageQuote:          makeLipgloss(messageStyles["message_quote"]),
		MessageDiffAdd:        makeLipgloss(messageStyles["message_diff_add"]),
		MessageDiffDelete:     makeLipgloss(messageStyles["message_diff_delete"]),
		MessageDiffMeta:       makeLipgloss(messageStyles["message_diff_meta"]),
		MessageScrollbarTrack: makeLipgloss(messageStyles["message_scrollbar_track"]),
		MessageScrollbarThumb: makeLipgloss(messageStyles["message_scrollbar_thumb"]),
		SearchPanel:           makeLipgloss(searchStyles["search_panel"]),
		SearchInput:           makeLipgloss(searchStyles["search_input"]),
		SearchError:           makeLipgloss(searchStyles["search_error"]),
		SearchIcon:            makeLipgloss(searchStyles["search_icon"]),
		WhichKeyPanel:         makeLipgloss(whichKeyStyles["whichkey_panel"]),
		WhichKeyArrow:         makeLipgloss(whichKeyStyles["whichkey_arrow"]),
		WhichKeyFooter:        makeLipgloss(whichKeyStyles["whichkey_footer"]),
		Loading:               style("loading"),
		Error:                 style("error"),
	}
}

func makeLipgloss(spec StyleSpec) lipgloss.Style {
	style := lipgloss.NewStyle()
	if spec.Foreground != "" {
		style = style.Foreground(lipgloss.Color(spec.Foreground))
	}
	if spec.Background != "" {
		style = style.Background(lipgloss.Color(spec.Background))
	}
	if spec.Bold != nil {
		style = style.Bold(*spec.Bold)
	}
	if spec.Faint != nil {
		style = style.Faint(*spec.Faint)
	}
	if spec.Italic != nil {
		style = style.Italic(*spec.Italic)
	}
	if spec.Underline != nil {
		style = style.Underline(*spec.Underline)
	}
	if spec.Reverse != nil {
		style = style.Reverse(*spec.Reverse)
	}
	if spec.Border != "" {
		border := lipgloss.RoundedBorder()
		switch spec.Border {
		case "rounded":
		case "single":
			border = lipgloss.NormalBorder()
		case "double":
			border = lipgloss.DoubleBorder()
		case "thick":
			border = lipgloss.ThickBorder()
		}
		style = style.Border(border)
		if spec.Background != "" {
			style = style.BorderBackground(lipgloss.Color(spec.Background))
		}
	}
	if spec.BorderForeground != "" {
		style = style.BorderForeground(lipgloss.Color(spec.BorderForeground))
	}
	return style
}
