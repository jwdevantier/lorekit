package neolore

import (
	"context"
	"database/sql"
	"fmt"
	stdmail "net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lorebird.dev/lorekit/internal/lorekit"
)

type SortMode int

const (
	SortLastReply SortMode = iota
	SortRootDate
)

func (s SortMode) String() string {
	if s == SortRootDate {
		return "root date"
	}
	return "last reply"
}

type MailRow struct {
	Node      *lorekit.ThreadNode
	Root      *lorekit.ThreadNode
	Depth     int
	Started   int64
	LastReply int64
}

func loadProfileThreads(profile lorekit.ResolvedProfile, query string) ([]*lorekit.ThreadNode, error) {
	db, err := lorekit.OpenIndex(lorekit.IndexPath(profile.Maildir))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return readThreads(db, query)
}

// loadProfileTags reads every tag assignment for a profile in one query. Tags
// live outside index.db, so this neither touches nor invalidates the thread
// cache, and tagging a message needs no refresh.
func loadProfileTags(profile lorekit.ResolvedProfile) (map[string]string, error) {
	db, err := lorekit.OpenTags(profile.Maildir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return lorekit.LoadTags(context.Background(), db)
}

func readThreads(db *sql.DB, query string) ([]*lorekit.ThreadNode, error) {
	messages, err := lorekit.LoadThreadMessages(context.Background(), db)
	if err != nil {
		return nil, err
	}
	roots := lorekit.ThreadMessages(messages)
	return filterThreadRoots(db, roots, query)
}

func filterThreadRoots(db *sql.DB, roots []*lorekit.ThreadNode, query string) ([]*lorekit.ThreadNode, error) {
	if strings.TrimSpace(query) == "" {
		return roots, nil
	}
	expr, err := lorekit.ParseQuery(query)
	if err != nil {
		return nil, err
	}
	ids, err := lorekit.Search(context.Background(), db, expr, time.Now(), 5000)
	if err != nil {
		return nil, err
	}
	return lorekit.ExpandThreads(roots, ids), nil
}

type profileCacheEntry struct {
	roots       []*lorekit.ThreadNode
	dataVersion int64
	count       int
}

func (m Model) profileThreads(profile lorekit.ResolvedProfile, query string) ([]*lorekit.ThreadNode, error) {
	db, err := lorekit.OpenIndex(lorekit.IndexPath(profile.Maildir))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	entry := m.threadCache[profile.Label]
	if entry != nil {
		version, versionErr := lorekit.DBDataVersion(context.Background(), db)
		count, countErr := lorekit.MessageCount(db)
		if versionErr != nil || countErr != nil || entry.dataVersion != version || entry.count != count {
			entry = nil
		}
	}
	if entry == nil {
		messages, err := lorekit.LoadThreadMessages(context.Background(), db)
		if err != nil {
			return nil, err
		}
		entry = &profileCacheEntry{roots: lorekit.ThreadMessages(messages)}
		entry.dataVersion, err = lorekit.DBDataVersion(context.Background(), db)
		if err != nil {
			return nil, err
		}
		entry.count, err = lorekit.MessageCount(db)
		if err != nil {
			return nil, err
		}
		m.threadCache[profile.Label] = entry
	}
	return filterThreadRoots(db, entry.roots, query)
}

func loadDraftThreads(profile lorekit.ResolvedProfile) ([]*lorekit.ThreadNode, map[*lorekit.ThreadNode]string, error) {
	paths, err := lorekit.ListDrafts(filepath.Join(profile.Maildir, "Drafts"))
	if err != nil {
		return nil, nil, err
	}
	roots := make([]*lorekit.ThreadNode, 0, len(paths))
	draftPaths := make(map[*lorekit.ThreadNode]string)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		mail, err := lorekit.MailFromRaw(raw)
		if err != nil {
			continue
		}
		info, _ := os.Stat(path)
		ts := int64(0)
		if info != nil {
			ts = info.ModTime().Unix()
		}
		if mail.Subject == "" {
			mail.Subject = "(no subject)"
		}
		message := lorekit.ThreadMessage{MessageID: mail.MessageID, Subject: mail.Subject, ReceivedTS: ts}
		root := &lorekit.ThreadNode{Message: &message}
		roots = append(roots, root)
		draftPaths[root] = path
	}
	return roots, draftPaths, nil
}

func loadSentThreads(profile lorekit.ResolvedProfile) ([]*lorekit.ThreadNode, error) {
	sentDir := filepath.Join(profile.Maildir, lorekit.SentSubdir)
	paths, err := lorekit.CollectMailFiles(sentDir)
	if err != nil {
		return nil, err
	}
	roots := make([]*lorekit.ThreadNode, 0, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		message, err := lorekit.MailFromRaw(raw)
		if err != nil {
			continue
		}
		if message.Subject == "" {
			message.Subject = "(no subject)"
		}
		timestamp := int64(0)
		if date, err := stdmail.ParseDate(message.Date); err == nil {
			timestamp = date.Unix()
		} else if info, statErr := os.Stat(path); statErr == nil {
			timestamp = info.ModTime().Unix()
		}
		filename, err := filepath.Rel(profile.Maildir, path)
		if err != nil {
			continue
		}
		root := &lorekit.ThreadNode{Message: &lorekit.ThreadMessage{
			MessageID: message.MessageID, Subject: message.Subject, From: message.From,
			Filename: filename, ReceivedTS: timestamp,
		}}
		roots = append(roots, root)
	}
	return roots, nil
}

func firstMessage(node *lorekit.ThreadNode) *lorekit.ThreadMessage {
	if node == nil {
		return nil
	}
	if node.Message != nil {
		return node.Message
	}
	for _, child := range node.Children {
		if message := firstMessage(child); message != nil {
			return message
		}
	}
	return nil
}

func measureTimes(roots []*lorekit.ThreadNode) map[*lorekit.ThreadNode][2]int64 {
	times := make(map[*lorekit.ThreadNode][2]int64)
	var measure func(*lorekit.ThreadNode) [2]int64
	measure = func(node *lorekit.ThreadNode) [2]int64 {
		var started, last int64
		if message := firstMessage(node); message != nil {
			started, last = message.ReceivedTS, message.ReceivedTS
		}
		for _, child := range node.Children {
			childTimes := measure(child)
			if childTimes[1] > last {
				last = childTimes[1]
			}
		}
		times[node] = [2]int64{started, last}
		return times[node]
	}
	for _, root := range roots {
		measure(root)
	}
	return times
}

func sortRoots(roots []*lorekit.ThreadNode, mode SortMode, times map[*lorekit.ThreadNode][2]int64) []*lorekit.ThreadNode {
	return sortRootsOrdered(roots, mode, false, times)
}

func sortRootsOrdered(roots []*lorekit.ThreadNode, mode SortMode, reverse bool, times map[*lorekit.ThreadNode][2]int64) []*lorekit.ThreadNode {
	out := append([]*lorekit.ThreadNode(nil), roots...)
	sort.SliceStable(out, func(i, j int) bool {
		iStarted, iLast := times[out[i]][0], times[out[i]][1]
		jStarted, jLast := times[out[j]][0], times[out[j]][1]
		iKey, jKey := iLast, jLast
		if mode == SortRootDate {
			iKey, jKey = iStarted, jStarted
		}
		if iKey != jKey {
			if reverse {
				return iKey < jKey
			}
			return iKey > jKey
		}
		comparison := strings.Compare(firstSubject(out[i]), firstSubject(out[j]))
		if reverse {
			return comparison > 0
		}
		return comparison < 0
	})
	return out
}

func sortedRoots(roots []*lorekit.ThreadNode, mode SortMode) []*lorekit.ThreadNode {
	return sortRoots(roots, mode, measureTimes(roots))
}

func firstSubject(node *lorekit.ThreadNode) string {
	if message := firstMessage(node); message != nil {
		if message.Subject != "" {
			return message.Subject
		}
	}
	return "(no subject)"
}

func flattenRoots(roots []*lorekit.ThreadNode, mode SortMode, collapsed map[*lorekit.ThreadNode]bool) []MailRow {
	return flattenRootsOrdered(roots, mode, false, collapsed)
}

func flattenRootsOrdered(roots []*lorekit.ThreadNode, mode SortMode, reverse bool, collapsed map[*lorekit.ThreadNode]bool) []MailRow {
	times := measureTimes(roots)
	rows := make([]MailRow, 0, len(roots))
	var walk func(*lorekit.ThreadNode, *lorekit.ThreadNode, int)
	walk = func(node, root *lorekit.ThreadNode, depth int) {
		timestamps := times[node]
		rows = append(rows, MailRow{Node: node, Root: root, Depth: depth, Started: timestamps[0], LastReply: timestamps[1]})
		if collapsed[node] {
			return
		}
		for _, child := range node.Children {
			walk(child, root, depth+1)
		}
	}
	for _, root := range sortRootsOrdered(roots, mode, reverse, times) {
		walk(root, root, 0)
	}
	return rows
}

func relativeTime(ts int64, now time.Time) string {
	if ts <= 0 {
		return "unknown"
	}
	diff := now.Unix() - ts
	if diff < 60 {
		return "just now"
	}
	minutes := diff / 60
	hours := diff / 3600
	days := diff / 86400
	weeks := diff / (7 * 86400)
	switch {
	case weeks > 0:
		return fmt.Sprintf("%dw ago", weeks)
	case days > 0:
		return fmt.Sprintf("%dd ago", days)
	case hours > 0:
		return fmt.Sprintf("%dh ago", hours)
	default:
		return fmt.Sprintf("%dm ago", minutes)
	}
}
