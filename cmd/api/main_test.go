package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// runMainEnv makes the test binary run the real main function, so tests can
// start the whole program as a separate process.
const runMainEnv = "CAR_TIME_TEST_RUN_MAIN"

const waitLimit = 10 * time.Second

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestProgramServesOnPort(t *testing.T) {
	t.Parallel()
	port := freePort(t)
	p := start(t, "PORT="+strconv.Itoa(port))
	p.waitHealthy(t, port)
	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
}

func TestProgramSearchesSampleCars(t *testing.T) {
	t.Parallel()
	port := freePort(t)
	p := start(t, "PORT="+strconv.Itoa(port))
	p.waitHealthy(t, port)

	client := http.Client{Timeout: waitLimit, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/cars/search?make=examplo&model=samplon", port))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	const want = `{"cars":[{"make":"Examplo","model":"Samplon"},{"make":"Examplo","model":"Samplon Plus"}],` +
		`"credit":"Made-up sample data, not real cars. No third-party licence applies."}`
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != want {
		t.Errorf("response = %d %s, want 200 %s", resp.StatusCode, body, want)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}

	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
}

// TestProgramServesDocsOutsideRepository runs the program in another folder,
// where it can only serve files that are built in.
func TestProgramServesDocsOutsideRepository(t *testing.T) {
	const files = "../../internal/docs/"
	want := map[string][]byte{}
	for path, file := range map[string]string{
		"/openapi.json":              "openapi.json",
		"/docs":                      "page.html",
		"/docs/swagger-ui.css":       "swagger-ui/swagger-ui.css",
		"/docs/swagger-ui-bundle.js": "swagger-ui/swagger-ui-bundle.js",
	} {
		content, err := os.ReadFile(files + file)
		if err != nil {
			t.Fatal(err)
		}
		want[path] = content
	}

	t.Chdir(t.TempDir())
	port := freePort(t)
	p := start(t, "PORT="+strconv.Itoa(port))
	p.waitHealthy(t, port)
	client := http.Client{Timeout: waitLimit, Transport: &http.Transport{DisableKeepAlives: true}}
	for path, content := range want {
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK || !bytes.Equal(body, content) {
			t.Errorf("GET %s = %d with %d bytes, want 200 with the %d bytes of the stored file",
				path, resp.StatusCode, len(body), len(content))
		}
	}

	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
}

func TestProgramDefaultPort(t *testing.T) {
	for _, addr := range []string{":8080", "127.0.0.1:8080"} {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Skipf("port 8080 must be free for this test: %v", err)
		}
		ln.Close()
	}
	p := start(t) // PORT unset
	p.waitHealthy(t, 8080)
	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
}

func TestProgramInvalidPort(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "abc", "0", "65536"} {
		t.Run(strconv.Quote(value), func(t *testing.T) {
			t.Parallel()
			p := start(t, "PORT="+value)
			p.wantExit(t, 1, waitLimit)
			p.wantLoggedError(t, "PORT", strconv.Quote(value))
		})
	}
}

func TestProgramPortInUse(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	p := start(t, "PORT="+port)
	p.wantExit(t, 1, waitLimit)
	p.wantLoggedError(t, port, "address already in use")
}

// TestProgramDefaultCarsFile runs the program outside the repository, where
// only the built-in starting data can fill the file.
func TestProgramDefaultCarsFile(t *testing.T) {
	t.Parallel()
	dir, port := t.TempDir(), freePort(t)
	p := startIn(t, dir, "PORT="+strconv.Itoa(port)) // CARS_FILE unset
	p.waitHealthy(t, port)
	wantSearch(t, port, "Müstermobil", "ärm", `{"cars":[{"make":"Müstermobil","model":"Ärmelix"}],`+
		`"credit":"Made-up sample data, not real cars. No third-party licence applies."}`)
	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
	wantFiles(t, dir, "cars.json")
}

func TestProgramUsesCarsFile(t *testing.T) {
	t.Parallel()
	const content = `{"credit":"Another made-up credit","cars":[{"make":"Novumo","model":"Zweito"}]}`
	path := writeCarsFile(t, content)
	workDir, port := t.TempDir(), freePort(t)
	p := startIn(t, workDir, "PORT="+strconv.Itoa(port), "CARS_FILE="+path)
	p.waitHealthy(t, port)
	wantSearch(t, port, "novumo", "", `{"cars":[{"make":"Novumo","model":"Zweito"}],"credit":"Another made-up credit"}`)
	wantSearch(t, port, "examplo", "", `{"cars":[],"credit":"Another made-up credit"}`)
	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 0, waitLimit)
	p.checkLogs(t)
	wantContent(t, path, content)
	wantFiles(t, workDir)
}

func TestProgramEmptyCarsFileSetting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := startIn(t, dir, "PORT="+strconv.Itoa(freePort(t)), "CARS_FILE=")
	p.wantExit(t, 1, waitLimit)
	p.wantLoggedError(t, "CARS_FILE")
	wantFiles(t, dir)
}

func TestProgramBrokenCarsFile(t *testing.T) {
	t.Parallel()
	const car = `{"make":"Examplo","model":"Samplon"}`
	for name, content := range map[string]string{
		"malformed JSON":    `{"credit":"Another made-up credit","cars":[`,
		"empty file":        "",
		"car without make":  `{"credit":"Another made-up credit","cars":[{"model":"Samplon"}]}`,
		"car without model": `{"credit":"Another made-up credit","cars":[{"make":"Examplo"}]}`,
		"same car twice":    `{"credit":"Another made-up credit","cars":[` + car + `,` + car + `]}`,
		"missing credit":    `{"cars":[` + car + `]}`,
		"empty credit":      `{"credit":"","cars":[` + car + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeCarsFile(t, content)
			p := start(t, "PORT="+strconv.Itoa(freePort(t)), "CARS_FILE="+path)
			p.wantExit(t, 1, waitLimit)
			p.wantLoggedError(t, path)
			wantContent(t, path, content)
			wantFiles(t, filepath.Dir(path), "cars.json")
		})
	}
}

func TestProgramCannotUseCarsFile(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, path string) {
		t.Helper()
		p := start(t, "PORT="+strconv.Itoa(freePort(t)), "CARS_FILE="+path)
		p.wantExit(t, 1, waitLimit)
		p.wantLoggedError(t, path)
	}
	t.Run("missing directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		check(t, filepath.Join(dir, "missing", "cars.json"))
		wantFiles(t, dir)
	})
	t.Run("directory not writable", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		setMode(t, dir, 0o500)
		check(t, filepath.Join(dir, "cars.json"))
		wantFiles(t, dir)
	})
	t.Run("unreadable file", func(t *testing.T) {
		t.Parallel()
		path := writeCarsFile(t, `{"credit":"Another made-up credit","cars":[]}`)
		setMode(t, path, 0)
		check(t, path)
	})
}

func TestProgramFinishesRequestOnSignal(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			port := freePort(t)
			p := start(t, "PORT="+strconv.Itoa(port))
			p.waitHealthy(t, port)
			req := holdRequest(t, port)

			p.signal(t, sig)
			p.waitRefused(t, port)
			select {
			case <-p.done:
				t.Fatalf("program exited while a request was running; logs:\n%s", p.logs.String())
			case <-time.After(100 * time.Millisecond):
			}

			if _, err := io.WriteString(req.conn, heldBody); err != nil {
				t.Fatalf("finish request: %v", err)
			}
			req.wantHealthy(t)
			p.wantExit(t, 0, waitLimit)
			p.checkLogs(t)
		})
	}
}

func TestProgramCutsOffRequestAfterTenSeconds(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 10 seconds")
	}
	t.Parallel()
	port := freePort(t)
	p := start(t, "PORT="+strconv.Itoa(port))
	p.waitHealthy(t, port)
	req := holdRequest(t, port)

	signalled := time.Now()
	p.signal(t, syscall.SIGTERM)
	p.wantExit(t, 1, 20*time.Second)
	if elapsed := time.Since(signalled); elapsed < 10*time.Second {
		t.Errorf("program exited after %v, want at least 10s", elapsed)
	}
	p.wantLoggedError(t, "shut down server", "context deadline exceeded")
	if _, err := req.reader.ReadByte(); err == nil {
		t.Error("the held request got a response, want a closed connection")
	}
}

// wantSearch checks the whole response to a search. An empty model is not sent.
func wantSearch(t *testing.T, port int, make, model, want string) {
	t.Helper()
	values := url.Values{"make": {make}}
	if model != "" {
		values.Set("model", model)
	}
	client := http.Client{Timeout: waitLimit, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/cars/search?%s", port, values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != want {
		t.Errorf("response = %d %s, want 200 %s", resp.StatusCode, body, want)
	}
}

func writeCarsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cars.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("file = %q, want it unchanged: %q", got, want)
	}
}

// wantFiles checks that dir has exactly these files.
func wantFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}

// setMode changes the permissions of path until the test ends.
func setMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	t.Cleanup(func() { os.Chmod(path, 0o700) })
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// process is the program running as a child process.
type process struct {
	cmd  *exec.Cmd
	logs *syncBuffer // stdout and stderr
	done chan struct{}
}

// start runs the program with PORT unset and CARS_FILE in a new temporary
// directory, unless env sets them.
func start(t *testing.T, env ...string) *process {
	t.Helper()
	carsFile := "CARS_FILE=" + filepath.Join(t.TempDir(), "cars.json")
	return startIn(t, "", append([]string{carsFile}, env...)...)
}

// startIn runs the program in dir, or in the current directory if dir is
// empty. PORT and CARS_FILE are unset, unless env sets them.
func startIn(t *testing.T, dir string, env ...string) *process {
	t.Helper()
	p := &process{cmd: exec.Command(os.Args[0]), logs: &syncBuffer{}, done: make(chan struct{})}
	p.cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PORT=") && !strings.HasPrefix(kv, "CARS_FILE=") {
			p.cmd.Env = append(p.cmd.Env, kv)
		}
	}
	p.cmd.Env = append(p.cmd.Env, runMainEnv+"=1")
	p.cmd.Env = append(p.cmd.Env, env...)
	p.cmd.Stdout, p.cmd.Stderr = p.logs, p.logs
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("start program: %v", err)
	}
	go func() {
		p.cmd.Wait() // the exit code is read from ProcessState
		close(p.done)
	}()
	t.Cleanup(func() {
		p.cmd.Process.Kill()
		<-p.done
	})
	return p
}

func (p *process) signal(t *testing.T, sig os.Signal) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatalf("send %v: %v", sig, err)
	}
}

func (p *process) wantExit(t *testing.T, code int, limit time.Duration) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(limit):
		t.Fatalf("program still running after %v; logs:\n%s", limit, p.logs.String())
	}
	if got := p.cmd.ProcessState.ExitCode(); got != code {
		t.Errorf("exit code = %d, want %d; logs:\n%s", got, code, p.logs.String())
	}
}

// waitHealthy waits until GET /healthz answers, then checks the answer.
func (p *process) waitHealthy(t *testing.T, port int) {
	t.Helper()
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		select {
		case <-p.done:
			t.Fatalf("program exited early; logs:\n%s", p.logs.String())
		default:
		}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
		if err != nil {
			continue
		}
		checkHealthy(t, resp)
		return
	}
	t.Fatalf("program not ready after %v; logs:\n%s", waitLimit, p.logs.String())
}

func (p *process) waitRefused(t *testing.T, port int) {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err != nil {
			return
		}
		conn.Close()
	}
	t.Fatal("program still accepts connections after the signal")
}

// checkLogs checks that the program wrote log lines and that each is a JSON
// object. It returns the "error" value of the last line. Call it after exit.
func (p *process) checkLogs(t *testing.T) string {
	t.Helper()
	var lastError string
	lines := 0
	for line := range strings.Lines(p.logs.String()) {
		lines++
		var entry struct{ Error string }
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Errorf("log line is not JSON: %q", line)
		}
		lastError = entry.Error
	}
	if lines == 0 {
		t.Error("program logged nothing")
	}
	return lastError
}

func (p *process) wantLoggedError(t *testing.T, parts ...string) {
	t.Helper()
	got := p.checkLogs(t)
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("logged error %q does not contain %q", got, part)
		}
	}
}

// heldRequest is a request the program has started but cannot finish yet.
type heldRequest struct {
	conn   net.Conn
	reader *bufio.Reader
}

const heldBody = "hello"

// holdRequest sends two requests in one write. The second lacks its body,
// which net/http waits for before it responds. The first response shows that
// the program has read both, so the second is in progress without a sleep.
func holdRequest(t *testing.T, port int) *heldRequest {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), waitLimit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(3 * waitLimit)); err != nil {
		t.Fatal(err)
	}
	const get = "GET /healthz HTTP/1.1\r\nHost: test\r\n"
	if _, err := fmt.Fprintf(conn, "%s\r\n%sContent-Length: %d\r\n\r\n", get, get, len(heldBody)); err != nil {
		t.Fatal(err)
	}
	req := &heldRequest{conn, bufio.NewReader(conn)}
	req.wantHealthy(t)
	return req
}

func (r *heldRequest) wantHealthy(t *testing.T) {
	t.Helper()
	resp, err := http.ReadResponse(r.reader, nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	checkHealthy(t, resp)
}

func checkHealthy(t *testing.T, resp *http.Response) {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"status":"ok"}` {
		t.Fatalf("response = %d %q, want 200 with status ok", resp.StatusCode, body)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// syncBuffer can be read while the child process still writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
