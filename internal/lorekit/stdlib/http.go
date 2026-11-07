package stdlib

import (
	"context"
	"fmt"
	"io"
	"math"
	stdhttp "net/http"
	"net/url"
	"strings"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

const (
	defaultHTTPTimeout         = 30 * time.Second
	defaultHTTPMaxResponseSize = int64(8 * 1024 * 1024)
)

type httpModuleConfig struct {
	context   func(*rt.Thread) context.Context
	transport stdhttp.RoundTripper
}

type luaHTTPClient struct {
	client          *stdhttp.Client
	timeout         time.Duration
	maxResponseSize int64
}

type httpRequestOptions struct {
	query   url.Values
	headers stdhttp.Header
	body    string
}

func registerHTTP(r *rt.Runtime) {
	registerHTTPWithConfig(r, httpModuleConfig{})
}

func registerHTTPWithConfig(r *rt.Runtime, config httpModuleConfig) {
	if config.transport == nil {
		config.transport = stdhttp.DefaultTransport
	}
	if config.context == nil {
		config.context = func(*rt.Thread) context.Context { return context.Background() }
	}
	newClient := func(timeout time.Duration, maxResponseSize int64) *luaHTTPClient {
		return &luaHTTPClient{
			client:          &stdhttp.Client{Transport: config.transport},
			timeout:         timeout,
			maxResponseSize: maxResponseSize,
		}
	}
	defaultClient := newClient(defaultHTTPTimeout, defaultHTTPMaxResponseSize)

	methods := r.NewTable()
	meta := r.NewTable()
	r.SetTable(meta, rt.StringValue("__name"), rt.StringValue("http.client"))
	r.SetTable(meta, rt.StringValue("__index"), rt.TableValue(methods))
	r.SetTable(meta, rt.StringValue("__metatable"), rt.StringValue("http.client"))

	requestFunction := func(method string, receiver bool) func(*rt.Thread, *rt.GoCont) (rt.Cont, error) {
		return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
			client := defaultClient
			urlIndex := 0
			if receiver {
				var ok bool
				client, ok = httpClientArg(c.Arg(0))
				if !ok {
					return httpError(t, c, fmt.Errorf("http.%s: expected client receiver", strings.ToLower(method)))
				}
				urlIndex = 1
			}
			uri, ok := c.Arg(urlIndex).TryString()
			if !ok {
				return httpError(t, c, fmt.Errorf("http.%s: expected URL string", strings.ToLower(method)))
			}
			opts, err := parseHTTPRequestOptions(c.Arg(urlIndex+1), method == stdhttp.MethodPut || method == stdhttp.MethodPost)
			if err != nil {
				return httpError(t, c, fmt.Errorf("http.%s: %w", strings.ToLower(method), err))
			}
			return executeHTTPRequest(t, c, config.context, client, method, uri, opts)
		}
	}

	for _, method := range []string{stdhttp.MethodGet, stdhttp.MethodDelete, stdhttp.MethodPut, stdhttp.MethodPost} {
		name := strings.ToLower(method)
		r.SetEnvGoFunc(methods, name, requestFunction(method, true), 3, false)
	}

	module := r.NewTable()
	for _, method := range []string{stdhttp.MethodGet, stdhttp.MethodDelete, stdhttp.MethodPut, stdhttp.MethodPost} {
		name := strings.ToLower(method)
		r.SetEnvGoFunc(module, name, requestFunction(method, false), 2, false)
	}
	r.SetEnvGoFunc(module, "client", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		timeout, maxResponseSize, err := parseHTTPClientOptions(c.Arg(0))
		if err != nil {
			return httpError(t, c, err)
		}
		client := newClient(timeout, maxResponseSize)
		return c.PushingNext1(t.Runtime, t.Runtime.NewUserDataValue(client, meta)), nil
	}, 1, false)
	r.SetEnv(r.GlobalEnv(), "http", rt.TableValue(module))
}

func executeHTTPRequest(t *rt.Thread, c *rt.GoCont, contextFor func(*rt.Thread) context.Context, client *luaHTTPClient, method, uri string, opts httpRequestOptions) (rt.Cont, error) {
	baseContext := contextFor(t)
	if baseContext == nil {
		baseContext = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseContext, client.timeout)
	defer cancel()

	var body io.Reader
	if method == stdhttp.MethodPut || method == stdhttp.MethodPost {
		body = strings.NewReader(opts.body)
	}
	req, err := stdhttp.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return httpError(t, c, err)
	}
	if len(opts.query) > 0 {
		query := req.URL.Query()
		for key, values := range opts.query {
			for _, value := range values {
				query.Add(key, value)
			}
		}
		req.URL.RawQuery = query.Encode()
	}
	for key, values := range opts.headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	resp, err := client.client.Do(req)
	if err != nil {
		return httpError(t, c, err)
	}
	responseBody, err := readHTTPResponseBody(resp.Body, client.maxResponseSize)
	if err != nil {
		return httpError(t, c, err)
	}

	result := t.Runtime.NewTable()
	t.Runtime.SetTable(result, rt.StringValue("status"), rt.IntValue(int64(resp.StatusCode)))
	headers := t.Runtime.NewTable()
	for key, values := range resp.Header {
		if len(values) > 0 {
			t.Runtime.SetTable(headers, rt.StringValue(key), rt.StringValue(values[0]))
		}
	}
	t.Runtime.SetTable(result, rt.StringValue("headers"), rt.TableValue(headers))
	t.Runtime.SetTable(result, rt.StringValue("body"), rt.StringValue(responseBody))
	return c.PushingNext1(t.Runtime, rt.TableValue(result)), nil
}

func readHTTPResponseBody(body io.ReadCloser, limit int64) (string, error) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return "", fmt.Errorf("http: read response body: %w", err)
	}
	if int64(len(data)) > limit {
		return "", fmt.Errorf("http: response body exceeds %d bytes", limit)
	}
	return string(data), nil
}

func parseHTTPClientOptions(value rt.Value) (time.Duration, int64, error) {
	timeout := defaultHTTPTimeout
	maxResponseSize := defaultHTTPMaxResponseSize
	if value.IsNil() {
		return timeout, maxResponseSize, nil
	}
	opts, ok := value.TryTable()
	if !ok {
		return 0, 0, fmt.Errorf("http.client: expected options table")
	}
	if value := opts.Get(rt.StringValue("timeout")); !value.IsNil() {
		var err error
		timeout, err = httpTimeout(value)
		if err != nil {
			return 0, 0, err
		}
	}
	if value := opts.Get(rt.StringValue("max_response_size")); !value.IsNil() {
		var err error
		maxResponseSize, err = httpMaxResponseSize(value)
		if err != nil {
			return 0, 0, err
		}
	}
	return timeout, maxResponseSize, nil
}

func httpTimeout(value rt.Value) (time.Duration, error) {
	invalid := fmt.Errorf("http.client: timeout must be a positive finite number of seconds")
	var seconds float64
	switch value.Type() {
	case rt.IntType:
		seconds = float64(value.AsInt())
	case rt.FloatType:
		seconds = value.AsFloat()
	default:
		return 0, invalid
	}
	nanoseconds := seconds * float64(time.Second)
	if math.IsNaN(nanoseconds) || math.IsInf(nanoseconds, 0) || nanoseconds <= 0 ||
		nanoseconds >= float64(math.MaxInt64) {
		return 0, invalid
	}
	duration := time.Duration(nanoseconds)
	if duration <= 0 {
		return 0, invalid
	}
	return duration, nil
}

func httpMaxResponseSize(value rt.Value) (int64, error) {
	invalid := fmt.Errorf("http.client: max_response_size must be a positive integer")
	var size int64
	switch value.Type() {
	case rt.IntType:
		size = value.AsInt()
	case rt.FloatType:
		number := value.AsFloat()
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) ||
			number >= float64(math.MaxInt64) {
			return 0, invalid
		}
		size = int64(number)
	default:
		return 0, invalid
	}
	// The reader needs one additional byte to detect overflow.
	if size <= 0 || size >= math.MaxInt64 {
		return 0, invalid
	}
	return size, nil
}

func parseHTTPRequestOptions(value rt.Value, allowBody bool) (httpRequestOptions, error) {
	opts := httpRequestOptions{query: make(url.Values), headers: make(stdhttp.Header)}
	if value.IsNil() {
		return opts, nil
	}
	table, ok := value.TryTable()
	if !ok {
		return opts, fmt.Errorf("expected options table")
	}
	if value := table.Get(rt.StringValue("query")); !value.IsNil() {
		query, ok := value.TryTable()
		if !ok {
			return opts, fmt.Errorf("query must be a table")
		}
		if err := fillHTTPStringValues(query, opts.query.Add, "query"); err != nil {
			return opts, err
		}
	}
	if value := table.Get(rt.StringValue("headers")); !value.IsNil() {
		headers, ok := value.TryTable()
		if !ok {
			return opts, fmt.Errorf("headers must be a table")
		}
		if err := fillHTTPStringValues(headers, opts.headers.Add, "headers"); err != nil {
			return opts, err
		}
	}
	if allowBody {
		body := table.Get(rt.StringValue("body"))
		if !body.IsNil() {
			text, ok := body.TryString()
			if !ok {
				return opts, fmt.Errorf("body must be a string")
			}
			opts.body = text
		}
	}
	return opts, nil
}

func fillHTTPStringValues(table *rt.Table, add func(string, string), field string) error {
	key := rt.NilValue
	for {
		nextKey, value, ok := table.Next(key)
		if !ok || nextKey.IsNil() {
			return nil
		}
		name, nameOK := nextKey.ToString()
		text, valueOK := value.ToString()
		if !nameOK || !valueOK {
			return fmt.Errorf("%s keys and values must be strings or numbers", field)
		}
		add(name, text)
		key = nextKey
	}
}

func httpClientArg(value rt.Value) (*luaHTTPClient, bool) {
	if value.Type() != rt.UserDataType {
		return nil, false
	}
	client, ok := value.AsUserData().Value().(*luaHTTPClient)
	return client, ok && client != nil
}

func httpError(t *rt.Thread, c *rt.GoCont, err error) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue(err.Error())), nil
}
