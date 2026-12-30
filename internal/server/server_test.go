package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danishuahmad/car-time-backend/internal/cars"
	"github.com/danishuahmad/car-time-backend/internal/carstore"
	"github.com/danishuahmad/car-time-backend/internal/server"
)

// waitLimit bounds every wait, so a broken server fails a test instead of
// hanging it.
const waitLimit = 5 * time.Second

func TestShutdownTimeout(t *testing.T) {
	if server.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 10s", server.ShutdownTimeout)
	}
}

func TestHandler(t *testing.T) {
	tests := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodHead, "/healthz", http.StatusOK},
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodPut, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodPatch, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodGet, "/cars/search?make=examplo", http.StatusOK},
		{http.MethodHead, "/cars/search?make=examplo", http.StatusOK},
		{http.MethodGet, "/cars/search", http.StatusBadRequest},
		{http.MethodPost, "/cars/search", http.StatusMethodNotAllowed},
		{http.MethodPut, "/cars/search", http.StatusMethodNotAllowed},
		{http.MethodPatch, "/cars/search", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/cars/search", http.StatusMethodNotAllowed},
		{http.MethodGet, "/", http.StatusNotFound},
		{http.MethodGet, "/unknown", http.StatusNotFound},
		{http.MethodGet, "/healthz/", http.StatusNotFound},
		{http.MethodPost, "/unknown", http.StatusNotFound},
	}
	handler := newHandler(newSource(t))
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if tt.status == http.StatusMethodNotAllowed {
				if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
					t.Errorf("Allow = %q, want %q", got, "GET, HEAD")
				}
			}
		})
	}
}

func TestHealthResponse(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(newSource(t)).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if got, want := rec.Body.String(), `{"status":"ok"}`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
}

func TestDocsRoutes(t *testing.T) {
	handler := newHandler(newSource(t))
	serve := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	const files = "../docs/"
	for _, tt := range []struct {
		path        string
		status      int
		contentType string
		location    string
		file        string // the body, unless empty
	}{
		{"/openapi.json", http.StatusOK, "application/json", "", "openapi.json"},
		{"/docs", http.StatusOK, "text/html; charset=utf-8", "", "page.html"},
		{"/docs/", http.StatusTemporaryRedirect, "text/html; charset=utf-8", "/docs", ""},
		{"/docs/swagger-ui.css", http.StatusOK, "text/css; charset=utf-8", "", "swagger-ui/swagger-ui.css"},
		{"/docs/swagger-ui-bundle.js", http.StatusOK, "text/javascript; charset=utf-8", "", "swagger-ui/swagger-ui-bundle.js"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				rec := serve(method, tt.path)
				if rec.Code != tt.status {
					t.Errorf("%s: status = %d, want %d", method, rec.Code, tt.status)
				}
				if got := rec.Header().Get("Content-Type"); got != tt.contentType {
					t.Errorf("%s: Content-Type = %q, want %q", method, got, tt.contentType)
				}
				if got := rec.Header().Get("Location"); got != tt.location {
					t.Errorf("%s: Location = %q, want %q", method, got, tt.location)
				}
			}
			if tt.file != "" {
				want, err := os.ReadFile(files + tt.file)
				if err != nil {
					t.Fatal(err)
				}
				if got := serve(http.MethodGet, tt.path).Body.Bytes(); !bytes.Equal(got, want) {
					t.Errorf("body has %d bytes and differs from %s with %d bytes", len(got), tt.file, len(want))
				}
			}
			for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
				rec := serve(method, tt.path)
				if got := rec.Header().Get("Allow"); rec.Code != http.StatusMethodNotAllowed || got != "GET, HEAD" {
					t.Errorf("%s: status = %d, Allow = %q; want 405, %q", method, rec.Code, got, "GET, HEAD")
				}
			}
		})
	}

	for _, path := range []string{
		"/docs/unknown", "/docs/LICENSE", "/docs/page.html", "/docs/openapi.json", "/docs/swagger-ui/",
		"/docs/swagger-ui/swagger-ui.css", "/docs/swagger-ui.css/", "/openapi.json/",
	} {
		if rec := serve(http.MethodGet, path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

// deadlineSource records the deadline it is given.
type deadlineSource struct{ deadline time.Time }

func (s *deadlineSource) Search(ctx context.Context, _ cars.Query) (cars.Result, error) {
	s.deadline, _ = ctx.Deadline()
	return cars.Result{}, nil
}

func TestSearchDeadline(t *testing.T) {
	source := &deadlineSource{}
	before := time.Now()
	newHandler(source).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/cars/search?make=examplo", nil))
	after := time.Now()

	const limit = 10 * time.Second
	if source.deadline.Before(before.Add(limit)) || source.deadline.After(after.Add(limit)) {
		t.Errorf("source's deadline is %v after the request, want 10s", source.deadline.Sub(before))
	}
}

func TestServeFinishesRunningRequest(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := startServe(t, slog.DiscardHandler, waitLimit, func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		if _, err := io.WriteString(w, "finished"); err != nil {
			t.Errorf("write response: %v", err)
		}
	})
	response := s.get()
	receive(t, started, "the request to start")

	s.cancel()
	s.waitRefused(t)
	select {
	case err := <-s.result:
		t.Fatalf("Serve returned %v while a request was running", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	if got := receive(t, response, "the response"); got.err != nil || got.body != "finished" {
		t.Errorf("response = %q, %v; want %q", got.body, got.err, "finished")
	}
	if err := receive(t, s.result, "Serve to return"); err != nil {
		t.Errorf("Serve() = %v, want nil", err)
	}
}

func TestServeCutsOffRequestAfterTimeout(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	s := startServe(t, slog.DiscardHandler, 50*time.Millisecond, func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	})
	response := s.get()
	receive(t, started, "the request to start")

	s.cancel()
	if err := receive(t, s.result, "Serve to return"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Serve() = %v, want context.DeadlineExceeded", err)
	}
	if got := receive(t, response, "the request to be cut off"); got.err == nil {
		t.Errorf("request succeeded with body %q, want a closed connection", got.body)
	}
}

func TestServeAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ln := listen(t)
	result := make(chan error, 1)
	go func() {
		result <- server.Serve(ctx, ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler), waitLimit)
	}()

	if err := receive(t, result, "Serve to return"); err != nil {
		t.Errorf("Serve() = %v, want nil", err)
	}
	if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("Accept() after Serve = %v, want a closed listener", err)
	}
}

type failingListener struct {
	net.Listener
	err error
}

func (l failingListener) Accept() (net.Conn, error) { return nil, l.err }

func TestServeReportsListenerFailure(t *testing.T) {
	errAccept := errors.New("made-up accept failure")
	ln := failingListener{listen(t), errAccept}
	result := make(chan error, 1)
	go func() {
		result <- server.Serve(context.Background(), ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler), waitLimit)
	}()
	if err := receive(t, result, "Serve to return"); !errors.Is(err, errAccept) {
		t.Errorf("Serve() = %v, want it to wrap %v", err, errAccept)
	}
}

// net/http reports a panicking handler through http.Server.ErrorLog, as text
// with a stack trace over many lines. It must still become one JSON line.
func TestServeLogsInternalErrorsAsJSON(t *testing.T) {
	var logs bytes.Buffer // read only after Serve has returned
	s := startServe(t, slog.NewJSONHandler(&logs, nil), waitLimit, func(http.ResponseWriter, *http.Request) {
		panic("made-up panic")
	})
	if got := receive(t, s.get(), "the request to fail"); got.err == nil {
		t.Error("request to a panicking handler succeeded")
	}
	s.cancel()
	if err := receive(t, s.result, "Serve to return"); err != nil {
		t.Fatalf("Serve() = %v, want nil", err)
	}

	found := false
	for line := range strings.Lines(logs.String()) {
		var entry struct{ Level, Msg string }
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Errorf("log line is not JSON: %q", line)
		}
		if entry.Level == "ERROR" && strings.Contains(entry.Msg, "made-up panic") {
			found = true
		}
	}
	if !found {
		t.Errorf("the panic was not logged as an error; logs:\n%s", logs.String())
	}
}

// newHandler returns the handler with the running server's search time limit.
func newHandler(source cars.Source) http.Handler {
	return server.NewHandler(slog.New(slog.DiscardHandler), source, cars.SearchTimeout)
}

// newSource returns a source with the starting cars.
func newSource(t *testing.T) cars.Source {
	t.Helper()
	store, err := carstore.Open(filepath.Join(t.TempDir(), "cars.json"))
	if err != nil {
		t.Fatal(err)
	}
	return cars.NewSource(store)
}

// running is a Serve call in progress.
type running struct {
	addr   string
	cancel context.CancelFunc
	result chan error
}

func startServe(t *testing.T, logs slog.Handler, timeout time.Duration, handler http.HandlerFunc) *running {
	t.Helper()
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := &running{addr: ln.Addr().String(), cancel: cancel, result: make(chan error, 1)}
	go func() { s.result <- server.Serve(ctx, ln, handler, slog.New(logs), timeout) }()
	return s
}

type response struct {
	body string
	err  error
}

// get sends a request in the background.
func (s *running) get() <-chan response {
	result := make(chan response, 1)
	go func() {
		client := http.Client{Timeout: 2 * waitLimit, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := client.Get("http://" + s.addr)
		if err != nil {
			result <- response{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		result <- response{string(body), err}
	}()
	return result
}

// waitRefused waits until the server no longer accepts connections.
func (s *running) waitRefused(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		conn, err := net.DialTimeout("tcp", s.addr, time.Second)
		if err != nil {
			return
		}
		_ = conn.Close()
	}
	t.Fatal("server still accepts connections after cancellation")
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() }) // Serve has usually closed it already
	return ln
}

func receive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(waitLimit):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}
