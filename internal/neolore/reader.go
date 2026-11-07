package neolore

import (
	"net/textproto"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

type readerStyle int

const (
	readerBody readerStyle = iota
	readerHeaderLabel
	readerHeaderValue
	readerQuote
	readerDiffAdd
	readerDiffDelete
	readerDiffMeta
)

type readerSpan struct {
	text  string
	style readerStyle
}

type readerLine struct {
	spans []readerSpan
}

type MessageReader struct {
	title   string
	logical []readerLine
	lines   []readerLine
	offset  int
}

func loadMessageReader(profile lorekit.ResolvedProfile, message *lorekit.ThreadMessage, headers []string) (*MessageReader, error) {
	raw, err := lorekit.ReadRawMessage(profile.Maildir, message.Filename)
	if err != nil {
		return nil, err
	}
	return newMessageReader(raw, headers), nil
}

func newMessageReader(message lorekit.RawMessage, headers []string) *MessageReader {
	reader := &MessageReader{title: message.Mail.Subject}
	if reader.title == "" {
		reader.title = "(no subject)"
	}
	for _, name := range headers {
		value := message.Headers[textproto.CanonicalMIMEHeaderKey(name)]
		if value == "" {
			continue
		}
		label := name + ": "
		reader.logical = append(reader.logical, readerLine{spans: []readerSpan{{text: label, style: readerHeaderLabel}, {text: expandTabs(value, 8), style: readerHeaderValue}}})
	}
	reader.logical = append(reader.logical, readerLine{})
	body := strings.ReplaceAll(message.Mail.BodyText, "\r\n", "\n")
	inDiff := false
	for _, line := range strings.Split(body, "\n") {
		line = expandTabs(line, 8)
		style := readerBody
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), ">") {
			style = readerQuote
		} else {
			switch {
			case line == "-- ":
				inDiff = false
			case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "@@ "), strings.HasPrefix(line, "+++ "), strings.HasPrefix(line, "--- "), line == "---":
				inDiff, style = true, readerDiffMeta
			case inDiff && strings.HasPrefix(line, "+"):
				style = readerDiffAdd
			case inDiff && strings.HasPrefix(line, "-"):
				style = readerDiffDelete
			}
		}
		reader.logical = append(reader.logical, readerLine{spans: []readerSpan{{text: line, style: style}}})
	}
	reader.lines = append([]readerLine(nil), reader.logical...)
	return reader
}

func expandTabs(text string, tabWidth int) string {
	if !strings.Contains(text, "\t") {
		return text
	}
	var out strings.Builder
	column := 0
	for _, r := range text {
		if r == '\t' {
			spaces := tabWidth - column%tabWidth
			out.WriteString(strings.Repeat(" ", spaces))
			column += spaces
			continue
		}
		out.WriteRune(r)
		column += lipgloss.Width(string(r))
	}
	return out.String()
}

func wrapPlain(text string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	if text == "" {
		return []string{""}
	}
	lines := make([]string, 0, 1)
	for text != "" {
		if lipgloss.Width(text) <= width {
			lines = append(lines, text)
			break
		}
		runes := []rune(text)
		cells, end := 0, 0
		for end < len(runes) {
			next := lipgloss.Width(string(runes[end]))
			if cells+next > width {
				break
			}
			cells += next
			end++
		}
		if end == 0 {
			end = 1
		}
		breakAt := end
		for i := end - 1; i > end/2; i-- {
			if unicode.IsSpace(runes[i]) {
				breakAt = i + 1
				break
			}
		}
		lines = append(lines, string(runes[:breakAt]))
		text = strings.TrimLeftFunc(string(runes[breakAt:]), unicode.IsSpace)
	}
	return lines
}

func wrapReaderLines(logical []readerLine, width int) []readerLine {
	wrapped := make([]readerLine, 0, len(logical))
	for _, line := range logical {
		if len(line.spans) == 0 {
			wrapped = append(wrapped, readerLine{})
			continue
		}
		var plain strings.Builder
		for _, span := range line.spans {
			plain.WriteString(span.text)
		}
		isHeader := len(line.spans) > 1 && line.spans[0].style == readerHeaderLabel
		wrapWidth := width
		if isHeader {
			wrapWidth = max(1, width-2)
		}
		parts := wrapPlain(plain.String(), wrapWidth)
		if isHeader {
			label := line.spans[0].text
			for i, part := range parts {
				if i == 0 {
					wrapped = append(wrapped, readerLine{spans: []readerSpan{{text: label, style: readerHeaderLabel}, {text: strings.TrimPrefix(part, label), style: readerHeaderValue}}})
				} else {
					wrapped = append(wrapped, readerLine{spans: []readerSpan{{text: "  " + part, style: readerHeaderValue}}})
				}
			}
			continue
		}
		for _, part := range parts {
			wrapped = append(wrapped, readerLine{spans: []readerSpan{{text: part, style: line.spans[0].style}}})
		}
	}
	return wrapped
}

func (r *MessageReader) maxOffset(height int) int {
	return max(0, len(r.lines)-height)
}

func (r *MessageReader) scroll(delta, height int) {
	r.offset = max(0, min(r.offset+delta, r.maxOffset(height)))
}

func (r *MessageReader) scrollbar(height int) (start, size int) {
	if height <= 0 || len(r.lines) <= height {
		return 0, height
	}
	size = max(1, height*height/len(r.lines))
	start = r.offset * (height - size) / r.maxOffset(height)
	return start, size
}

func clipReaderSpans(spans []readerSpan, width int) []readerSpan {
	clipped := make([]readerSpan, 0, len(spans))
	remaining := width
	for _, span := range spans {
		if remaining <= 0 {
			break
		}
		text := span.text
		if lipgloss.Width(text) > remaining {
			var out strings.Builder
			for _, r := range text {
				runeWidth := lipgloss.Width(string(r))
				if runeWidth > remaining {
					break
				}
				out.WriteRune(r)
				remaining -= runeWidth
			}
			text = out.String()
		} else {
			remaining -= lipgloss.Width(text)
		}
		clipped = append(clipped, readerSpan{text: text, style: span.style})
	}
	return clipped
}

func (r *MessageReader) render(width, height int, styles Styles) string {
	textWidth := max(1, width-2)
	r.lines = wrapReaderLines(r.logical, textWidth)
	r.offset = min(r.offset, r.maxOffset(height))
	start, size := r.scrollbar(height)
	lines := make([]string, height)
	for row := 0; row < height; row++ {
		index := r.offset + row
		var content strings.Builder
		if index < len(r.lines) {
			for _, span := range clipReaderSpans(r.lines[index].spans, textWidth) {
				style := styles.MessageBody
				switch span.style {
				case readerHeaderLabel:
					style = styles.MessageHeaderLabel
				case readerHeaderValue:
					style = styles.MessageHeaderValue
				case readerQuote:
					style = styles.MessageQuote
				case readerDiffAdd:
					style = styles.MessageDiffAdd
				case readerDiffDelete:
					style = styles.MessageDiffDelete
				case readerDiffMeta:
					style = styles.MessageDiffMeta
				}
				content.WriteString(style.Render(span.text))
			}
		}
		if padding := textWidth - lipgloss.Width(content.String()); padding > 0 {
			content.WriteString(styles.MessageBody.Render(strings.Repeat(" ", padding)))
		}
		thumb := row >= start && row < start+size
		scrollbarStyle, glyph := styles.MessageScrollbarTrack, "│"
		if thumb {
			scrollbarStyle, glyph = styles.MessageScrollbarThumb, "█"
		}
		lines[row] = content.String() + styles.MessageBody.Render(" ") + scrollbarStyle.Render(glyph)
	}
	return strings.Join(lines, "\n")
}
