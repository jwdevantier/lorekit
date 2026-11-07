package stdlib

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	rt "github.com/arnodel/golua/runtime"
)

const originalHTTPBaseURL = "http://localhost:18080"

func TestHTTP(t *testing.T) {
	runHTTPTxtarTests(t, "get", "delete", "post", "extra")

	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var calls atomic.Int64
		setup := func(t *testing.T, r *rt.Runtime, _ string) {
			registerHTTPWithConfig(r, httpModuleConfig{
				context: func(*rt.Thread) context.Context { return ctx },
				transport: roundTripperFunc(func(req *stdhttp.Request) (*stdhttp.Response, error) {
					calls.Add(1)
					return nil, req.Context().Err()
				}),
			})
		}
		runTxtarExampleWithSetup(t, "http cancellation", `
local response, err = http.get("http://test.local/get")
print(tostring(response), type(err))
`, "nil\tstring", setup)
		if calls.Load() != 1 {
			t.Fatalf("transport called %d times, want 1", calls.Load())
		}
	})

	t.Run("response_read_failure", func(t *testing.T) {
		body := &failingHTTPBody{}
		setup := func(t *testing.T, r *rt.Runtime, _ string) {
			registerHTTPWithConfig(r, httpModuleConfig{
				transport: roundTripperFunc(func(req *stdhttp.Request) (*stdhttp.Response, error) {
					return &stdhttp.Response{
						StatusCode: stdhttp.StatusOK,
						Header:     make(stdhttp.Header),
						Body:       body,
						Request:    req,
					}, nil
				}),
			})
		}
		runTxtarExampleWithSetup(t, "http response read failure", `
local response, err = http.get("http://test.local/get")
print(tostring(response), err)
`, "nil\thttp: read response body: read failed", setup)
		if !body.closed {
			t.Fatal("response body was not closed after a read failure")
		}
	})
}

func runHTTPTxtarTests(t *testing.T, suites ...string) {
	t.Helper()
	t.Run("http", func(t *testing.T) {
		for _, suite := range suites {
			t.Run(suite, func(t *testing.T) {
				runHTTPTxtarSuite(t, "http_"+suite+".txtar")
			})
		}
	})
}

func runHTTPTxtarSuite(t *testing.T, filename string) {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read txtar: %v", err)
	}
	archive, err := parseTxtar(data)
	if err != nil {
		t.Fatalf("parse txtar: %v", err)
	}
	pairs := 0
	for i := 1; ; i++ {
		suffix := strconv.Itoa(i)
		input, hasInput := archive["input"+suffix]
		expected, hasExpected := archive["expected"+suffix]
		if !hasInput || !hasExpected {
			break
		}
		pairs++
		t.Run("input"+suffix, func(t *testing.T) {
			server := newHTTPTestServer()
			t.Cleanup(server.Close)
			input = strings.ReplaceAll(input, originalHTTPBaseURL, server.URL)
			runTxtarExample(t, filename+"#input"+suffix, input, expected)
		})
	}
	if pairs == 0 {
		t.Fatal("txtar contains no complete input1/expected1 pair")
	}
}

func newHTTPTestServer() *httptest.Server {
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/get", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		_, _ = io.WriteString(w, "hello world")
	})
	mux.HandleFunc("/delete", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		_, _ = io.WriteString(w, "deleted")
	})
	mux.HandleFunc("/post", echoHTTPBody)
	mux.HandleFunc("/put", echoHTTPBody)
	mux.HandleFunc("/echo", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_, _ = fmt.Fprintf(w, "%s %s", r.Method, r.URL.RequestURI())
	})
	mux.HandleFunc("/request", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		_, _ = fmt.Fprintf(w, "%s\nX-Test=%s\nX-Number=%s\nbody=%s",
			r.Method, r.Header.Get("X-Test"), r.Header.Get("X-Number"), body)
	})
	mux.HandleFunc("/headers", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.Header().Add("X-Multi", "first")
		w.Header().Add("X-Multi", "second")
		_, _ = io.WriteString(w, "headers")
	})
	mux.HandleFunc("/status", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.Header().Set("X-Reason", "teapot")
		w.WriteHeader(stdhttp.StatusTeapot)
		_, _ = io.WriteString(w, "short and stout")
	})
	mux.HandleFunc("/body", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		size, err := strconv.Atoi(r.URL.Query().Get("size"))
		if err != nil || size < 0 {
			w.WriteHeader(stdhttp.StatusBadRequest)
			return
		}
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, size))
	})
	mux.HandleFunc("/slow", func(_ stdhttp.ResponseWriter, r *stdhttp.Request) {
		<-r.Context().Done()
	})
	mux.HandleFunc("/connection", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_, _ = io.WriteString(w, r.RemoteAddr)
	})
	return httptest.NewServer(mux)
}

func echoHTTPBody(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	body, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	_, _ = fmt.Fprintf(w, "received: %s", body)
}

type roundTripperFunc func(*stdhttp.Request) (*stdhttp.Response, error)

func (f roundTripperFunc) RoundTrip(req *stdhttp.Request) (*stdhttp.Response, error) {
	return f(req)
}

type failingHTTPBody struct {
	closed bool
}

func (*failingHTTPBody) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func (b *failingHTTPBody) Close() error {
	b.closed = true
	return nil
}
