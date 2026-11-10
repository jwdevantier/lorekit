package lorekit

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

const (
	DefaultBaseURL = "https://lore.kernel.org"
	readTimeout    = 30 * time.Second
	cacheVersion   = 2
	cacheFilename  = "fetch-cache.json"
	peekBytes      = 8 * 1024
	htmlCapBytes   = 8 * 1024 * 1024
	bodyCapBytes   = 300 * 1024 * 1024
)

var (
	ErrNoResults = errors.New("no results found")
	ErrNotMbox   = errors.New("response is not mbox format")
	ErrBodyCap   = errors.New("response exceeds 300 MiB cap")
)

type FetchResult struct {
	NewMessages   int
	TotalMessages int
	TimedOut      bool
}

type FetchProgress func(amount uint64, total *uint64, phase string)

type Fetcher struct {
	BaseURL  string
	Verbose  bool
	Progress FetchProgress
	Now      func() time.Time
	Client   *http.Client
	// Full ignores the per-query incremental watermark. Duplicate messages
	// are still skipped by the maildir cache.
	Full bool
}

func NewFetcher() *Fetcher {
	jar, _ := cookiejar.New(nil)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &idleTimeoutConn{Conn: conn, idle: readTimeout}, nil
	}
	return &Fetcher{
		BaseURL: DefaultBaseURL,
		Now:     time.Now,
		Client:  &http.Client{Transport: transport, Jar: jar},
	}
}

// idleTimeoutConn refreshes a read deadline for every socket read. It is a
// no-progress timeout, not a total response-duration timeout.
type idleTimeoutConn struct {
	net.Conn
	idle time.Duration
}

func (c *idleTimeoutConn) Read(p []byte) (int, error) {
	if c.idle > 0 {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.idle))
	}
	return c.Conn.Read(p)
}

type queryState struct {
	LastDate string `json:"last_date"`
}
type diskCache struct {
	Version int                   `json:"version"`
	Cache   []string              `json:"cache"`
	Queries map[string]queryState `json:"queries"`
}
type fetchCache struct {
	seen    map[string]struct{}
	queries map[string]queryState
}

func fetchCachePath(maildir string) string {
	return filepath.Join(StateDir(maildir), cacheFilename)
}

func loadFetchCache(maildir string) (*fetchCache, error) {
	path := fetchCachePath(maildir)
	data, err := os.ReadFile(path)
	if err == nil {
		var disk diskCache
		if json.Unmarshal(data, &disk) == nil && disk.Version == cacheVersion {
			seen := make(map[string]struct{}, len(disk.Cache))
			for _, key := range disk.Cache {
				seen[key] = struct{}{}
			}
			if disk.Queries == nil {
				disk.Queries = make(map[string]queryState)
			}
			return &fetchCache{seen: seen, queries: disk.Queries}, nil
		}
		_ = os.Remove(path)
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	seen := make(map[string]struct{})
	for _, subdir := range []string{"new", "cur"} {
		entries, err := os.ReadDir(filepath.Join(maildir, subdir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if subdir == "cur" {
				i := strings.LastIndex(name, ":2")
				if i < 0 {
					continue
				}
				name = name[:i]
			}
			seen[name] = struct{}{}
		}
	}
	return &fetchCache{seen: seen, queries: make(map[string]queryState)}, nil
}
func (c *fetchCache) save(maildir string) error {
	if err := os.MkdirAll(StateDir(maildir), 0o755); err != nil {
		return err
	}
	keys := make([]string, 0, len(c.seen))
	for key := range c.seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	data, err := json.MarshalIndent(diskCache{Version: cacheVersion, Cache: keys, Queries: c.queries}, "", "  ")
	if err != nil {
		return err
	}
	tmp := fetchCachePath(maildir) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, fetchCachePath(maildir))
}

func ensureMaildir(path string) error {
	for _, subdir := range []string{"cur", "new", "tmp", StateDirName} {
		if err := os.MkdirAll(filepath.Join(path, subdir), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func (f *Fetcher) searchURL(query string, list string) string {
	base := strings.TrimRight(f.BaseURL, "/") + "/all/"
	if list != "" {
		base = strings.TrimRight(f.BaseURL, "/") + "/" + list + "/"
	}
	return base + "?q=" + url.QueryEscape(query) + "&x=m"
}

func (f *Fetcher) openMbox(ctx context.Context, query, list string) (io.ReadCloser, error) {
	response, err := f.post(ctx, query, list)
	if err != nil {
		return nil, err
	}
	opened, err := f.classifyResponse(response)
	if err != nil {
		return nil, err
	}
	if opened.html == nil {
		return opened.body, nil
	}
	body := string(opened.html)
	if !strings.Contains(body, "anubis_challenge") && !strings.Contains(body, "Making sure you&#39;re not a bot") {
		return nil, ErrNotMbox
	}
	if f.Progress != nil {
		f.Progress(0, nil, "challenge")
	}
	if err := f.solveAnubis(ctx, body, f.searchURL(query, list)); err != nil {
		return nil, err
	}
	retry, err := f.post(ctx, query, list)
	if err != nil {
		return nil, err
	}
	opened, err = f.classifyResponse(retry)
	if err != nil {
		return nil, err
	}
	if opened.html != nil {
		return nil, ErrNotMbox
	}
	return opened.body, nil
}

func (f *Fetcher) post(ctx context.Context, query, list string) (*http.Response, error) {
	searchURL := f.searchURL(query, list)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL,
		strings.NewReader("x=full+threads"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lorefetch/1.x (https://github.com/jwdevantier/lorefetch)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", strings.TrimRight(f.BaseURL, "/"))
	req.Header.Set("Referer", searchURL)
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, htmlCapBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if bytes.Contains(body, []byte("No results found")) {
			return nil, ErrNoResults
		}
		return nil, fmt.Errorf("request returned status %s", resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("request returned status %s", resp.Status)
	}
	return resp, nil
}

type openedResponse struct {
	body io.ReadCloser
	html []byte
}

type readCloser struct {
	io.Reader
	close func() error
}

func (r readCloser) Close() error { return r.close() }

func (f *Fetcher) classifyResponse(resp *http.Response) (openedResponse, error) {
	counter := &progressReader{reader: resp.Body, fetcher: f}
	var total *uint64
	if resp.ContentLength >= 0 {
		n := uint64(resp.ContentLength)
		total = &n
	}
	counter.total = total
	br := bufio.NewReaderSize(counter, 64*1024)
	prefix, _ := br.Peek(peekBytes)
	if len(prefix) >= 2 && prefix[0] == 0x1f && prefix[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			resp.Body.Close()
			return openedResponse{}, err
		}
		gzbuf := bufio.NewReaderSize(gz, 64*1024)
		head, _ := gzbuf.Peek(4096)
		if bytes.HasPrefix(head, []byte("From ")) {
			return openedResponse{body: readCloser{Reader: gzbuf, close: func() error {
				_ = gz.Close()
				return resp.Body.Close()
			}}}, nil
		}
		html, err := io.ReadAll(io.LimitReader(gzbuf, htmlCapBytes+1))
		gz.Close()
		resp.Body.Close()
		if err != nil {
			return openedResponse{}, err
		}
		if len(html) > htmlCapBytes {
			return openedResponse{}, fmt.Errorf("buffered page exceeds cap")
		}
		return openedResponse{html: html}, nil
	}
	if bytes.HasPrefix(prefix, []byte("From ")) {
		return openedResponse{body: readCloser{Reader: br, close: resp.Body.Close}}, nil
	}
	html, err := io.ReadAll(io.LimitReader(br, htmlCapBytes+1))
	resp.Body.Close()
	if err != nil {
		return openedResponse{}, err
	}
	if len(html) > htmlCapBytes {
		return openedResponse{}, fmt.Errorf("buffered page exceeds cap")
	}
	return openedResponse{html: html}, nil
}

type progressReader struct {
	reader   io.Reader
	fetcher  *Fetcher
	count    uint64
	reported uint64
	total    *uint64
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.count += uint64(n)
		if r.count >= r.reported+256*1024 {
			r.reported = r.count
			if r.fetcher.Progress != nil {
				r.fetcher.Progress(r.count, r.total, "bytes")
			}
		}
		if r.count > bodyCapBytes {
			return n, ErrBodyCap
		}
	}
	return n, err
}

type anubisDocument struct {
	Challenge string `json:"challenge"`
	Rules     struct {
		Algorithm  string `json:"algorithm"`
		Difficulty int    `json:"difficulty"`
	} `json:"rules"`
}

func parseAnubis(body string) (anubisDocument, error) {
	var doc anubisDocument
	const tag = `<script id="anubis_challenge" type="application/json">`
	start := strings.Index(body, tag)
	if start < 0 {
		return doc, fmt.Errorf("Anubis challenge data missing")
	}
	body = body[start+len(tag):]
	end := strings.Index(body, "</script>")
	if end < 0 {
		return doc, fmt.Errorf("unclosed Anubis challenge data")
	}
	err := json.Unmarshal([]byte(body[:end]), &doc)
	return doc, err
}
func (f *Fetcher) solveAnubis(ctx context.Context, body, searchURL string) error {
	doc, err := parseAnubis(body)
	if err != nil {
		return err
	}
	if doc.Rules.Algorithm != "" && doc.Rules.Algorithm != "sha256" {
		return fmt.Errorf("unsupported Anubis algorithm %q", doc.Rules.Algorithm)
	}
	prefix := strings.Repeat("0", doc.Rules.Difficulty)
	nonce := 0
	var hash string
	for {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s%d", doc.Challenge, nonce)))
		hash = hex.EncodeToString(sum[:])
		if strings.HasPrefix(hash, prefix) {
			break
		}
		nonce++
	}
	passURL := strings.TrimRight(f.BaseURL, "/") +
		"/.within.website/x/cmd/anubis/api/pass-challenge?response=" + url.QueryEscape(hash) +
		fmt.Sprintf("&nonce=%d", nonce) + "&redir=" + url.QueryEscape(searchURL) + "&elapsedTime=5000"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, passURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Lorefetch/1.x (https://github.com/jwdevantier/lorefetch)")
	req.Header.Set("Referer", searchURL)
	resp, err := f.Client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("challenge submission returned status %s", resp.Status)
	}
	return nil
}

// MboxParser incrementally returns complete messages. A read error never
// returns the partial tail as a valid message.
type MboxParser struct {
	reader *bufio.Reader
	msg    bytes.Buffer
	index  int
}

func NewMboxParser(r io.Reader) *MboxParser {
	return &MboxParser{reader: bufio.NewReaderSize(r, 64*1024)}
}
func (p *MboxParser) Next() (int, []byte, error) {
	for {
		line, err := p.reader.ReadBytes('\n')
		if len(line) > 0 {
			if bytes.HasPrefix(line, []byte("From ")) && p.msg.Len() > 0 {
				msg := unescapeMboxrd(p.msg.Bytes())
				p.msg.Reset()
				idx := p.index
				p.index++
				return idx, msg, nil
			}
			p.msg.Write(line)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if p.msg.Len() == 0 {
					return 0, nil, io.EOF
				}
				msg := unescapeMboxrd(p.msg.Bytes())
				p.msg.Reset()
				idx := p.index
				p.index++
				return idx, msg, nil
			}
			p.msg.Reset()
			return 0, nil, err
		}
	}
}
func stripMboxEnvelope(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte("From ")) {
		return data
	}
	if end := bytes.IndexByte(data, '\n'); end >= 0 {
		return data[end+1:]
	}
	return nil
}

func unescapeMboxrd(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line = data[:i+1]
			data = data[i+1:]
		} else {
			data = nil
		}
		content := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		leading := 0
		for leading < len(content) && content[leading] == '>' {
			leading++
		}
		if leading > 0 && strings.HasPrefix(content[leading:], "From ") {
			line = line[1:]
		}
		out = append(out, line...)
	}
	return out
}

func isNetworkCut(err error) bool {
	var netErr net.Error
	return errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) || errors.As(err, &netErr) && netErr.Timeout() ||
		strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "Timeout")
}

func (f *Fetcher) FetchToMaildir(ctx context.Context, query, list, maildir string) (FetchResult, error) {
	var result FetchResult
	if err := ensureMaildir(maildir); err != nil {
		return result, err
	}
	if f.Progress != nil {
		f.Progress(0, nil, "bytes")
	}
	cache, err := loadFetchCache(maildir)
	if err != nil {
		return result, err
	}
	effective := query
	if state, ok := cache.queries[query]; ok && !f.Full {
		effective = buildIncrementalQuery(query, state.LastDate)
	}
	stream, err := f.openMbox(ctx, effective, list)
	if errors.Is(err, ErrNoResults) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer stream.Close()

	parser := NewMboxParser(stream)
	var newest string
	for {
		_, raw, nextErr := parser.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			if isNetworkCut(nextErr) {
				result.TimedOut = true
				break
			}
			return result, nextErr
		}
		result.TotalMessages++
		if result.TotalMessages%250 == 0 && f.Progress != nil {
			f.Progress(uint64(result.TotalMessages), nil, "messages")
		}
		msg, parseErr := gomail.CreateReader(bytes.NewReader(stripMboxEnvelope(raw)))
		if msg == nil {
			if f.Verbose {
				fmt.Fprintf(os.Stderr, "lorefetch: skipping message: %v\n", parseErr)
			}
			continue
		}
		_ = msg.Close()
		id := lastMessageID(&msg.Header)
		if id == "" {
			continue
		}
		if date, dateErr := msg.Header.Date(); dateErr == nil {
			now := time.Now()
			if f.Now != nil {
				now = f.Now()
			}
			day := date.UTC().Format("2006-01-02")
			if day <= now.UTC().Format("2006-01-02") && (newest == "" || day > newest) {
				newest = day
			}
		}
		hash := sha1.Sum([]byte(id))
		name := hex.EncodeToString(hash[:])
		if _, exists := cache.seen[name]; exists {
			continue
		}
		tmp := filepath.Join(maildir, "tmp", "."+name+".tmp")
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			return result, err
		}
		if err := os.Rename(tmp, filepath.Join(maildir, "new", name)); err != nil {
			return result, err
		}
		cache.seen[name] = struct{}{}
		result.NewMessages++
	}
	if newest != "" {
		cache.queries[query] = queryState{LastDate: newest}
	}
	if err := cache.save(maildir); err != nil {
		return result, err
	}
	if f.Progress != nil {
		f.Progress(uint64(result.TotalMessages), nil, "messages")
	}
	return result, nil
}

func buildIncrementalQuery(query, lastDate string) string {
	date, err := time.Parse("2006-01-02", lastDate)
	if err != nil {
		return query
	}
	cutoff := date.AddDate(0, 0, -1).Format("2006-01-02")
	start := findQueryPrefix(query, "rt:")
	if start < 0 {
		return strings.TrimRight(query, " ") + " rt:" + cutoff + ".."
	}
	end := strings.IndexByte(query[start:], ' ')
	if end < 0 {
		end = len(query)
	} else {
		end += start
	}
	clause := query[start:end]
	if dots := strings.Index(clause, ".."); dots >= 0 {
		return query[:start] + "rt:" + cutoff + clause[dots:] + query[end:]
	}
	return query[:start] + "rt:" + cutoff + ".." + query[end:]
}
func findQueryPrefix(query, prefix string) int {
	from := 0
	for from < len(query) {
		rel := strings.Index(query[from:], prefix)
		if rel < 0 {
			return -1
		}
		i := from + rel
		if i == 0 || query[i-1] == ' ' || query[i-1] == '(' {
			return i
		}
		from = i + len(prefix)
	}
	return -1
}
