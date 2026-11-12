package lorekit

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"sort"
	"strings"
)

type ThreadMessage struct {
	MessageID  string
	References []string
	Subject    string
	From       string
	Date       string
	Filename   string
	ReceivedTS int64
}
type ThreadNode struct {
	Message  *ThreadMessage
	Children []*ThreadNode
}
type container struct {
	message  int
	parent   int
	children []int
}

// ThreadMessages implements Lorebird's JWZ-style References linking, ghost
// pruning, subject grouping, and oldest-first sibling order. Malformed cycles
// are broken instead of hanging traversal.
func ThreadMessages(messages []ThreadMessage) []*ThreadNode {
	containers := make([]container, 0, len(messages))
	seen := make(map[string]int)
	newContainer := func() int {
		containers = append(containers, container{message: -1, parent: -1})
		return len(containers) - 1
	}
	for i := range messages {
		msg := &messages[i]
		cidx := -1
		if msg.MessageID != "" {
			if existing, ok := seen[msg.MessageID]; ok {
				cidx = existing
			} else {
				cidx = newContainer()
				seen[msg.MessageID] = cidx
			}
		} else {
			cidx = newContainer()
		}
		prev := -1
		for _, id := range msg.References {
			ridx, ok := seen[id]
			if !ok {
				ridx = newContainer()
				seen[id] = ridx
			}
			if prev >= 0 && ridx != prev && containers[ridx].parent < 0 &&
				!isAncestor(containers, prev, ridx) && !isAncestor(containers, ridx, prev) {
				containers[ridx].parent = prev
				containers[prev].children = append(containers[prev].children, ridx)
			}
			prev = ridx
		}
		if prev >= 0 && prev != cidx && !isAncestor(containers, cidx, prev) {
			if old := containers[cidx].parent; old >= 0 {
				containers[old].children = removeIndex(containers[old].children, cidx)
			}
			containers[cidx].parent = prev
			containers[prev].children = append(containers[prev].children, cidx)
		}
		containers[cidx].message = i
	}
	roots := make([]*ThreadNode, 0)
	for i := range containers {
		if containers[i].parent < 0 {
			visited := make(map[int]bool)
			roots = append(roots, buildSubtree(containers, i, messages, visited)...)
		}
	}
	roots = groupBySubject(roots)
	sortThreadDates(roots)
	return roots
}
func isAncestor(containers []container, ancestor, descendant int) bool {
	current := containers[descendant].parent
	for steps := 0; current >= 0 && steps <= len(containers); steps++ {
		if current == ancestor {
			return true
		}
		current = containers[current].parent
	}
	return false
}
func removeIndex(values []int, remove int) []int {
	out := values[:0]
	for _, value := range values {
		if value != remove {
			out = append(out, value)
		}
	}
	return out
}
func buildSubtree(containers []container, root int, messages []ThreadMessage, visited map[int]bool) []*ThreadNode {
	if visited[root] {
		return nil
	}
	visited[root] = true
	children := make([]*ThreadNode, 0)
	for _, child := range containers[root].children {
		children = append(children, buildSubtree(containers, child, messages, visited)...)
	}
	messageIndex := containers[root].message
	isRootGhost := containers[root].parent < 0
	if messageIndex >= 0 {
		return []*ThreadNode{{Message: &messages[messageIndex], Children: children}}
	}
	if len(children) <= 1 || !isRootGhost {
		return children
	}
	return []*ThreadNode{{Children: children}}
}
func BareSubject(raw string) string {
	s := strings.TrimSpace(raw)
	for {
		trimmed := strings.TrimLeftFunc(s, func(r rune) bool { return r == ' ' || r == '\t' })
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "re:") {
			s = strings.TrimSpace(trimmed[3:])
			continue
		}
		if strings.HasPrefix(lower, "re") {
			rest := strings.TrimSpace(lower[2:])
			if strings.HasPrefix(rest, "[") {
				if close := strings.Index(rest, "]:"); close >= 0 {
					s = strings.TrimSpace(trimmed[len(trimmed)-len(rest[close+2:]):])
					continue
				}
			}
		}
		return strings.TrimSpace(s)
	}
}
func subtreeSubject(node *ThreadNode) (string, bool) {
	if node.Message != nil {
		return node.Message.Subject, true
	}
	for _, child := range node.Children {
		if subject, ok := subtreeSubject(child); ok {
			return subject, true
		}
	}
	return "", false
}
func reDepth(subject string) int {
	depth := 0
	s := subject
	for {
		next := BareSubject(s)
		if next == s {
			return depth
		}
		depth++
		s = next
	}
}
func subjectOrder(a, b *ThreadNode) int {
	if a.Message == nil && b.Message != nil {
		return -1
	}
	if a.Message != nil && b.Message == nil {
		return 1
	}
	if a.Message == nil {
		return 0
	}
	aDepth, bDepth := reDepth(a.Message.Subject), reDepth(b.Message.Subject)
	if aDepth < bDepth {
		return -1
	}
	if aDepth > bDepth {
		return 1
	}
	return 0
}
func groupBySubject(threads []*ThreadNode) []*ThreadNode {
	bySubject := make(map[string]*ThreadNode)
	orphans := make([]*ThreadNode, 0)
	for _, node := range threads {
		subject, ok := subtreeSubject(node)
		if !ok || BareSubject(subject) == "" {
			orphans = append(orphans, node)
			continue
		}
		bare := BareSubject(subject)
		existing := bySubject[bare]
		if existing == nil {
			bySubject[bare] = node
			continue
		}
		winner, loser := existing, node
		if subjectOrder(node, existing) < 0 {
			winner, loser = node, existing
		}
		bySubject[bare] = mergeThreads(winner, loser)
	}
	out := make([]*ThreadNode, 0, len(bySubject)+len(orphans))
	for _, node := range bySubject {
		out = append(out, node)
	}
	return append(out, orphans...)
}
func mergeThreads(winner, loser *ThreadNode) *ThreadNode {
	if winner.Message == nil && loser.Message == nil {
		winner.Children = append(winner.Children, loser.Children...)
		return winner
	}
	if winner.Message == nil {
		winner.Children = append(winner.Children, loser)
		return winner
	}
	if loser.Message == nil {
		loser.Children = append(loser.Children, winner)
		return loser
	}
	return &ThreadNode{Children: []*ThreadNode{winner, loser}}
}
func sortThreadDates(threads []*ThreadNode) {
	for _, node := range threads {
		sortThreadDates(node.Children)
	}
	sort.SliceStable(threads, func(i, j int) bool {
		a, b := int64(^uint64(0)>>1), int64(^uint64(0)>>1)
		if threads[i].Message != nil {
			a = threads[i].Message.ReceivedTS
		}
		if threads[j].Message != nil {
			b = threads[j].Message.ReceivedTS
		}
		return a < b
	})
}
func CountMessages(threads []*ThreadNode) int {
	count := 0
	var walk func(*ThreadNode)
	walk = func(node *ThreadNode) {
		if node.Message != nil {
			count++
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range threads {
		walk(root)
	}
	return count
}

func PrintThread(out io.Writer, node *ThreadNode, indent, maxDepth int) error {
	prefix := strings.Repeat("  ", indent)
	if indent > maxDepth {
		_, err := fmt.Fprintln(out, prefix+"... (max depth)")
		return err
	}
	if node.Message != nil {
		if _, err := fmt.Fprintln(out, prefix+node.Message.MessageID); err != nil {
			return err
		}
	} else if subject, ok := subtreeSubject(node); ok {
		if _, err := fmt.Fprintf(out, "%s◌ (grouped by subject: %q)\n", prefix, subject); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintln(out, prefix+"◌ (ghost)"); err != nil {
		return err
	}
	for _, child := range node.Children {
		if err := PrintThread(out, child, indent+1, maxDepth); err != nil {
			return err
		}
	}
	return nil
}

func BuildThreadIndex(threads []*ThreadNode) map[string]int {
	out := make(map[string]int)
	var walk func(*ThreadNode, int)
	walk = func(node *ThreadNode, root int) {
		if node.Message != nil && node.Message.MessageID != "" {
			out[node.Message.MessageID] = root
		}
		for _, child := range node.Children {
			walk(child, root)
		}
	}
	for i, root := range threads {
		walk(root, i)
	}
	return out
}
func ExpandThreads(threads []*ThreadNode, matchedIDs []string) []*ThreadNode {
	index := BuildThreadIndex(threads)
	seen := make(map[int]struct{})
	for _, id := range matchedIDs {
		if root, ok := index[id]; ok {
			seen[root] = struct{}{}
		}
	}
	out := make([]*ThreadNode, 0, len(seen))
	for i, root := range threads {
		if _, ok := seen[i]; ok {
			out = append(out, root)
		}
	}
	return out
}

func LoadThreadMessages(ctx context.Context, db *sql.DB) ([]ThreadMessage, error) {
	rows, err := db.QueryContext(ctx, `SELECT message_id,refs,subject,from_addr,date,filename,received_ts FROM mail_ndx`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []ThreadMessage
	for rows.Next() {
		var id, subject, from, date, filename sql.NullString
		var refs sql.NullString
		var timestamp int64
		if err := rows.Scan(&id, &refs, &subject, &from, &date, &filename, &timestamp); err != nil {
			return nil, err
		}
		messages = append(messages, ThreadMessage{MessageID: id.String, References: strings.Fields(refs.String), Subject: subject.String, From: from.String, Date: date.String, Filename: filename.String, ReceivedTS: timestamp})
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].ReceivedTS < messages[j].ReceivedTS })
	return messages, rows.Err()
}
func DBDataVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var version int64
	err := db.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version)
	return version, err
}

type ThreadCache struct {
	roots    map[string][]*ThreadNode
	versions map[string]int64
	counts   map[string]int
}

func NewThreadCache() *ThreadCache {
	return &ThreadCache{roots: make(map[string][]*ThreadNode), versions: make(map[string]int64), counts: make(map[string]int)}
}
func (c *ThreadCache) Threads(ctx context.Context, profile string, db *sql.DB) ([]*ThreadNode, error) {
	version, err := DBDataVersion(ctx, db)
	if err != nil {
		return nil, err
	}
	count, err := MessageCount(db)
	if err != nil {
		return nil, err
	}
	if roots, ok := c.roots[profile]; ok && c.versions[profile] == version && c.counts[profile] == count {
		return roots, nil
	}
	messages, err := LoadThreadMessages(ctx, db)
	if err != nil {
		return nil, err
	}
	roots := ThreadMessages(messages)
	c.roots[profile], c.versions[profile], c.counts[profile] = roots, version, count
	return roots, nil
}
