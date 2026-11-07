package lorekit

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Expr is the local query AST. Keeping dates and booleans in the tree avoids
// the Rust implementation's lossy "one FTS string plus one date" lowering.
type Expr struct {
	Kind        ExprKind
	Prefix      string
	Value       string
	Left, Right *Expr
	Date        *DateRange
}

type ExprKind int

const (
	WordExpr ExprKind = iota
	PhraseExpr
	FieldExpr
	DateExpr
	AndExpr
	OrExpr
	NotExpr
)

type DateRange struct {
	StartSecs *int64
	EndSecs   *int64
}

func ParseQuery(input string) (*Expr, error) {
	p := queryParser{s: input}
	p.space()
	if p.eof() {
		return nil, p.err("empty query")
	}
	e, err := p.orExpr()
	if err != nil {
		return nil, err
	}
	p.space()
	if !p.eof() {
		return nil, p.err("unexpected trailing input (implicit AND is not supported)")
	}
	return e, nil
}

type queryParser struct {
	s   string
	pos int
}

func (p *queryParser) eof() bool { return p.pos >= len(p.s) }
func (p *queryParser) err(msg string) error {
	return fmt.Errorf("query byte %d: %s", p.pos, msg)
}
func (p *queryParser) space() {
	for !p.eof() && unicode.IsSpace(rune(p.s[p.pos])) {
		p.pos++
	}
}
func (p *queryParser) keyword(word string) bool {
	if len(p.s)-p.pos < len(word) || !strings.EqualFold(p.s[p.pos:p.pos+len(word)], word) {
		return false
	}
	end := p.pos + len(word)
	return end < len(p.s) && unicode.IsSpace(rune(p.s[end]))
}
func (p *queryParser) orExpr() (*Expr, error) {
	left, err := p.andExpr()
	if err != nil {
		return nil, err
	}
	for {
		p.space()
		if !p.keyword("OR") {
			return left, nil
		}
		p.pos += 2
		right, err := p.andExpr()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: OrExpr, Left: left, Right: right}
	}
}
func (p *queryParser) andExpr() (*Expr, error) {
	left, err := p.notExpr()
	if err != nil {
		return nil, err
	}
	for {
		p.space()
		if !p.keyword("AND") {
			return left, nil
		}
		p.pos += 3
		right, err := p.notExpr()
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: AndExpr, Left: left, Right: right}
	}
}
func (p *queryParser) notExpr() (*Expr, error) {
	p.space()
	if p.keyword("NOT") {
		p.pos += 3
		inner, err := p.notExpr()
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: NotExpr, Left: inner}, nil
	}
	return p.atom()
}
func (p *queryParser) atom() (*Expr, error) {
	p.space()
	if p.eof() {
		return nil, p.err("expected term")
	}
	if p.s[p.pos] == '(' {
		p.pos++
		inner, err := p.orExpr()
		if err != nil {
			return nil, err
		}
		p.space()
		if p.eof() || p.s[p.pos] != ')' {
			return nil, p.err("unclosed parenthesis")
		}
		p.pos++
		return inner, nil
	}
	if p.s[p.pos] == '"' {
		s, err := p.quoted()
		if err != nil {
			return nil, err
		}
		return &Expr{Kind: PhraseExpr, Value: s}, nil
	}

	start := p.pos
	for !p.eof() {
		c := p.s[p.pos]
		if unicode.IsSpace(rune(c)) || c == '(' || c == ')' || c == '"' || c == ':' {
			break
		}
		p.pos++
	}
	if !p.eof() && p.s[p.pos] == ':' {
		prefix := p.s[start:p.pos]
		if prefix == "" {
			return nil, p.err("empty field prefix")
		}
		p.pos++
		var value string
		var err error
		if !p.eof() && p.s[p.pos] == '"' && !strings.EqualFold(prefix, "date") {
			value, err = p.quoted()
		} else {
			value, err = p.unquoted()
		}
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(prefix, "date") {
			d, err := parseDateRange(value)
			if err != nil {
				return nil, p.err(err.Error())
			}
			return &Expr{Kind: DateExpr, Date: d}, nil
		}
		return &Expr{Kind: FieldExpr, Prefix: prefix, Value: value}, nil
	}

	p.pos = start
	word, err := p.unquoted()
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(word, "\"") {
		return nil, p.err("unclosed quote")
	}
	if strings.EqualFold(word, "AND") || strings.EqualFold(word, "OR") || strings.EqualFold(word, "NOT") {
		return nil, p.err("boolean operator needs operands")
	}
	return &Expr{Kind: WordExpr, Value: word}, nil
}
func (p *queryParser) quoted() (string, error) {
	p.pos++
	start := p.pos
	for !p.eof() && p.s[p.pos] != '"' {
		p.pos++
	}
	if p.eof() {
		return "", p.err("unclosed quote")
	}
	if p.pos == start {
		return "", p.err("empty quoted string")
	}
	value := p.s[start:p.pos]
	p.pos++
	return value, nil
}
func (p *queryParser) unquoted() (string, error) {
	start := p.pos
	for !p.eof() {
		c := p.s[p.pos]
		if unicode.IsSpace(rune(c)) || c == '(' || c == ')' {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", p.err("expected value")
	}
	return p.s[start:p.pos], nil
}

func parseDateRange(value string) (*DateRange, error) {
	parts := strings.Split(value, "..")
	if len(parts) != 2 || (parts[0] == "" && parts[1] == "") {
		return nil, fmt.Errorf("invalid date range %q", value)
	}
	d := &DateRange{}
	var err error
	if parts[0] != "" {
		v, e := parseOffset(parts[0])
		err = e
		d.StartSecs = &v
	}
	if err != nil {
		return nil, err
	}
	if parts[1] != "" {
		v, e := parseOffset(parts[1])
		err = e
		d.EndSecs = &v
	}
	if err != nil {
		return nil, err
	}
	if d.StartSecs != nil && d.EndSecs != nil && *d.StartSecs < *d.EndSecs {
		d.StartSecs, d.EndSecs = d.EndSecs, d.StartSecs
	}
	return d, nil
}
func parseOffset(s string) (int64, error) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("missing date offset in %q", s)
	}
	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid date offset: %w", err)
	}
	unit := s[i:]
	seconds := map[string]int64{"m": 60, "h": 3600, "d": 86400, "w": 604800, "mo": 2592000, "y": 31536000}[unit]
	if seconds == 0 {
		return 0, fmt.Errorf("unknown date unit in %q", s)
	}
	if n > math.MaxInt64/seconds {
		return math.MaxInt64, nil
	}
	return n * seconds, nil
}
func (d *DateRange) Resolve(now time.Time) (int64, int64) {
	n := now.Unix()
	start, end := int64(0), n
	if d.StartSecs != nil {
		start = saturatingSub(n, *d.StartSecs)
	}
	if d.EndSecs != nil {
		end = saturatingSub(n, *d.EndSecs)
	}
	if start > end {
		start, end = end, start
	}
	return start, end
}
func saturatingSub(a, b int64) int64 {
	if b > a {
		return 0
	}
	return a - b
}

func ftsQuote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// FTSLeaf translates a text leaf. Boolean and date nodes are deliberately
// rejected; Search preserves those operators outside FTS5.
func FTSLeaf(e *Expr) (string, error) {
	switch e.Kind {
	case WordExpr:
		return ftsQuote(e.Value) + "*", nil
	case PhraseExpr:
		return ftsQuote(e.Value), nil
	case FieldExpr:
		prefix := strings.ToLower(e.Prefix)
		switch prefix {
		case "a", "addr":
			q := ftsQuote(e.Value)
			return "(from:" + q + " OR to:" + q + " OR cc:" + q + ")", nil
		case "dfn", "file", "path":
			path := strings.TrimRight(strings.TrimRight(e.Value, "*"), "/")
			if path == "" {
				return "", fmt.Errorf("empty diff path")
			}
			return "body:" + ftsQuote(path), nil
		}
		column := map[string]string{
			"s": "subject", "subject": "subject", "f": "from", "from": "from",
			"b": "body", "body": "body", "to": "to", "cc": "cc", "l": "list_id", "list": "list_id",
		}[prefix]
		if column != "" {
			return column + ":" + ftsQuote(e.Value), nil
		}
		words := strings.Fields(e.Value)
		for i := range words {
			words[i] = ftsQuote(words[i]) + "*"
		}
		return strings.Join(words, " "), nil
	default:
		return "", fmt.Errorf("not a text leaf")
	}
}

// Search evaluates each leaf through SQLite, then applies AND/OR/NOT as set
// operations. This is intentionally simple spike code; a production port can
// lower the same AST to recursive SQL without changing its semantics.
func Search(ctx context.Context, db *sql.DB, e *Expr, now time.Time, limit int) ([]string, error) {
	ids, err := evalQuery(ctx, db, e, now)
	if err != nil {
		return nil, err
	}
	return sortAndLimitIDs(ctx, db, ids, limit)
}

func evalQuery(ctx context.Context, db *sql.DB, e *Expr, now time.Time) (map[string]struct{}, error) {
	switch e.Kind {
	case AndExpr:
		left, err := evalQuery(ctx, db, e.Left, now)
		if err != nil {
			return nil, err
		}
		right, err := evalQuery(ctx, db, e.Right, now)
		if err != nil {
			return nil, err
		}
		for id := range left {
			if _, ok := right[id]; !ok {
				delete(left, id)
			}
		}
		return left, nil
	case OrExpr:
		left, err := evalQuery(ctx, db, e.Left, now)
		if err != nil {
			return nil, err
		}
		right, err := evalQuery(ctx, db, e.Right, now)
		if err != nil {
			return nil, err
		}
		for id := range right {
			left[id] = struct{}{}
		}
		return left, nil
	case NotExpr:
		inner, err := evalQuery(ctx, db, e.Left, now)
		if err != nil {
			return nil, err
		}
		all, err := allMessageIDs(ctx, db)
		if err != nil {
			return nil, err
		}
		for id := range inner {
			delete(all, id)
		}
		return all, nil
	case DateExpr:
		start, end := e.Date.Resolve(now)
		return idSetQuery(ctx, db,
			"SELECT message_id FROM mail_ndx WHERE received_ts >= ? AND received_ts <= ?", start, end)
	default:
		fts, err := FTSLeaf(e)
		if err != nil {
			return nil, err
		}
		return idSetQuery(ctx, db, "SELECT message_id FROM mail_fts WHERE mail_fts MATCH ?", fts)
	}
}

func idSetQuery(ctx context.Context, db *sql.DB, query string, args ...any) (map[string]struct{}, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}
func allMessageIDs(ctx context.Context, db *sql.DB) (map[string]struct{}, error) {
	return idSetQuery(ctx, db, "SELECT message_id FROM mail_ndx")
}
func sortAndLimitIDs(ctx context.Context, db *sql.DB, ids map[string]struct{}, limit int) ([]string, error) {
	if len(ids) == 0 || limit <= 0 {
		return []string{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+1)
	for id := range ids {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, "SELECT message_id FROM mail_ndx WHERE message_id IN ("+
		strings.Join(placeholders, ",")+") ORDER BY received_ts DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
