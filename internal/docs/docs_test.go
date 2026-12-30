package docs_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danishuahmad/car-time-backend/internal/cars"
	"github.com/danishuahmad/car-time-backend/internal/carstore"
	"github.com/danishuahmad/car-time-backend/internal/docs"
	"github.com/danishuahmad/car-time-backend/internal/server"
)

const (
	waitLimit = 5 * time.Second
	repoRoot  = "../.."
)

// document is the part of OpenAPI that openapi.json uses. Unknown keywords
// are an error, so the tests cannot silently ignore a new one. Extend these
// types and the checks together.
type document struct {
	OpenAPI string
	Info    struct{ Title, Description, Version string }
	Servers []any
	Paths   map[string]map[string]operation
}

type operation struct {
	Summary, Description, OperationID string
	Parameters                        []parameter
	Responses                         map[string]response
}

type parameter struct {
	Name, In, Description string
	Required              bool
	Schema                schema
}

type response struct {
	Description string
	Content     map[string]mediaType
}

type mediaType struct {
	Schema  schema
	Example any
}

type schema struct {
	Type, Description    string
	Required, Enum       []string
	Properties           map[string]schema
	Items                *schema
	MinLength, MaxLength *int
	MaxItems             *int
}

func parse(data []byte) (document, error) {
	var doc document
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err := dec.Decode(&doc)
	return doc, err
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readDocument(t *testing.T) document {
	t.Helper()
	doc, err := parse(readFile(t, "openapi.json"))
	if err != nil {
		t.Fatalf("parse openapi.json: %v", err)
	}
	return doc
}

// exchange is a response that a handler gave to a GET request.
type exchange struct {
	path        string
	status      int
	contentType string
	body        string
}

type sourceFunc func(context.Context) (cars.Result, error)

func (f sourceFunc) Search(ctx context.Context, _ cars.Query) (cars.Result, error) { return f(ctx) }

// newStore returns a car store with the starting cars.
func newStore(t *testing.T) *carstore.Service {
	t.Helper()
	store, err := carstore.Open(filepath.Join(t.TempDir(), "cars.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// realExchanges returns real responses for every documented status.
func realExchanges(t *testing.T) []exchange {
	t.Helper()
	sample := cars.NewSource(newStore(t))
	failing := sourceFunc(func(context.Context) (cars.Result, error) {
		return cars.Result{}, errors.New("made-up failure")
	})
	slow := sourceFunc(func(ctx context.Context) (cars.Result, error) {
		<-ctx.Done()
		return cars.Result{}, ctx.Err()
	})

	var exchanges []exchange
	for _, tt := range []struct {
		path, query string
		source      cars.Source
		timeout     time.Duration
		status      int
	}{
		{"/healthz", "", sample, waitLimit, http.StatusOK},
		{"/cars/search", "?make=examplo&model=samplon", sample, waitLimit, http.StatusOK},
		{"/cars/search", "", sample, waitLimit, http.StatusBadRequest},
		{"/cars/search", "?make=x", sample, waitLimit, http.StatusBadRequest},
		{"/cars/search", "?make=%zz", sample, waitLimit, http.StatusBadRequest},
		{"/cars/search", "?make=%ff%ff", sample, waitLimit, http.StatusBadRequest},
		{"/cars/search", "?make=examplo", failing, waitLimit, http.StatusBadGateway},
		{"/cars/search", "?make=examplo", slow, time.Millisecond, http.StatusGatewayTimeout},
	} {
		rec := httptest.NewRecorder()
		server.NewHandler(slog.New(slog.DiscardHandler), tt.source, tt.timeout).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path+tt.query, nil))
		if rec.Code != tt.status {
			t.Fatalf("GET %s%s: status = %d, want %d", tt.path, tt.query, rec.Code, tt.status)
		}
		exchanges = append(exchanges, exchange{tt.path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String()})
	}
	return exchanges
}

// compare returns every difference between the file and the responses,
// including documented statuses that no response covers.
func compare(doc document, exchanges []exchange) []string {
	var problems []string
	seen := map[string]bool{}
	for _, ex := range exchanges {
		name := fmt.Sprintf("%s %d", ex.path, ex.status)
		seen[name] = true
		documented, ok := doc.Paths[ex.path]["get"].Responses[strconv.Itoa(ex.status)]
		if !ok {
			problems = append(problems, name+": not documented")
			continue
		}
		media, ok := documented.Content[ex.contentType]
		if !ok || len(documented.Content) != 1 {
			problems = append(problems, fmt.Sprintf("%s: content type %q, documented %q",
				name, ex.contentType, slices.Sorted(maps.Keys(documented.Content))))
			continue
		}
		var body any
		if err := json.Unmarshal([]byte(ex.body), &body); err != nil {
			problems = append(problems, fmt.Sprintf("%s: body is not JSON: %v", name, err))
			continue
		}
		problems = append(problems, compareValue(name+": body", media.Schema, body)...)
	}
	for path, methods := range doc.Paths {
		for method, op := range methods {
			for status := range op.Responses {
				if name := path + " " + status; method != "get" || !seen[name] {
					problems = append(problems, fmt.Sprintf("%s %s: documented but not tested", method, name))
				}
			}
		}
	}
	return problems
}

// compareValue is stricter than JSON Schema: every documented field must be
// present and required, there must be no other fields, and a string with an
// enum must have its only value.
func compareValue(at string, s schema, value any) []string {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, at+": "+fmt.Sprintf(format, args...))
	}
	switch s.Type {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			add("is %T, documented as object", value)
			break
		}
		got, documented := slices.Sorted(maps.Keys(object)), slices.Sorted(maps.Keys(s.Properties))
		if !slices.Equal(got, documented) {
			add("fields %q, documented %q", got, documented)
		}
		if required := slices.Sorted(slices.Values(s.Required)); !slices.Equal(required, documented) {
			add("required %q, documented fields %q", required, documented)
		}
		for name, property := range s.Properties {
			if field, ok := object[name]; ok {
				problems = append(problems, compareValue(at+"."+name, property, field)...)
			}
		}
	case "array":
		array, ok := value.([]any)
		switch {
		case !ok:
			add("is %T, documented as array", value)
		case len(array) == 0 || s.Items == nil:
			add("no items to compare")
		case s.MaxItems != nil && len(array) > *s.MaxItems:
			add("has %d items, documented at most %d", len(array), *s.MaxItems)
		default:
			for i, item := range array {
				problems = append(problems, compareValue(fmt.Sprintf("%s[%d]", at, i), *s.Items, item)...)
			}
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			add("is %T, documented as string", value)
		} else if s.Enum != nil && !slices.Equal(s.Enum, []string{text}) {
			add("is %q, documented enum %q", text, s.Enum)
		}
	default:
		add("documented type %q is not supported by this test", s.Type)
	}
	return problems
}

func TestFileMatchesHandlers(t *testing.T) {
	for _, problem := range compare(readDocument(t), realExchanges(t)) {
		t.Error(problem)
	}
}

// TestCompareDetectsDrift proves that TestFileMatchesHandlers fails if the
// file or a handler changes alone.
func TestCompareDetectsDrift(t *testing.T) {
	var file any
	if err := json.Unmarshal(readFile(t, "openapi.json"), &file); err != nil {
		t.Fatal(err)
	}
	compact, err := json.Marshal(file) // no whitespace, sorted keys
	if err != nil {
		t.Fatal(err)
	}
	exchanges := realExchanges(t)

	replace := func(t *testing.T, s, old, new string) string {
		t.Helper()
		if !strings.Contains(s, old) {
			t.Fatalf("%q not found, so nothing is changed in:\n%s", old, s)
		}
		return strings.ReplaceAll(s, old, new)
	}
	check := func(t *testing.T, doc document, exchanges []exchange, want string) {
		t.Helper()
		if got := strings.Join(compare(doc, exchanges), "\n"); !strings.Contains(got, want) {
			t.Errorf("problems = %q, want one with %q", got, want)
		}
	}

	for _, tt := range []struct{ name, old, new, want string }{
		{"path", `"/healthz":`, `"/health":`, "/healthz 200: not documented"},
		{"method", `"/healthz":{"get":`, `"/healthz":{"post":`, "/healthz 200: not documented"},
		{"status", `"504":`, `"503":`, "/cars/search 504: not documented"},
		{"extra status", `"504":`, `"500":{"description":"x"},"504":`, "/cars/search 500: documented but not tested"},
		{"content type", `"application/json"`, `"text/plain"`, `documented ["text/plain"]`},
		{"extra content type", `"content":{`, `"content":{"text/plain":{},`, `"text/plain"]`},
		{"field renamed", `"cars":{`, `"vehicles":{`, `body: fields ["cars"], documented ["vehicles"]`},
		{"nested field renamed", `"message":{`, `"text":{`, `body.error: fields`},
		{"item field renamed", `"model":{`, `"name":{`, `body.cars[0]: fields`},
		{"extra field", `"cars":{`, `"total":{"type":"string"},"cars":{`, `body: fields ["cars"], documented ["cars" "total"]`},
		{"not required", `"required":["cars"]`, `"required":[]`, `required [], documented fields ["cars"]`},
		{"type", `"type":"array"`, `"type":"string"`, "body.cars: is []interface {}, documented as string"},
		{"error code", `["source_timeout"]`, `["timeout"]`, `is "source_timeout"`},
		{"extra error code", `["source_error"]`, `["source_error","other"]`, `is "source_error"`},
	} {
		t.Run("file/"+tt.name, func(t *testing.T) {
			doc, err := parse([]byte(replace(t, string(compact), tt.old, tt.new)))
			if err != nil {
				t.Fatal(err)
			}
			check(t, doc, exchanges, tt.want)
		})
	}

	doc := readDocument(t)
	find := func(t *testing.T, path string, status int) int {
		t.Helper()
		i := slices.IndexFunc(exchanges, func(ex exchange) bool { return ex.path == path && ex.status == status })
		if i < 0 {
			t.Fatalf("no exchange for %s %d", path, status)
		}
		return i
	}
	for _, tt := range []struct {
		name, path     string
		status         int
		old, new, want string
	}{
		{"health field renamed", "/healthz", 200, `"status"`, `"state"`, "body: fields"},
		{"health value", "/healthz", 200, `"ok"`, `"up"`, `is "up"`},
		{"extra field", "/cars/search", 200, `"cars":`, `"total":1,"cars":`, `fields ["cars" "total"], documented ["cars"]`},
		{"item field renamed", "/cars/search", 200, `"model":`, `"name":`, "body.cars[0]: fields"},
		{"type", "/cars/search", 200, `"Examplo"`, `7`, "body.cars[0].make: is float64"},
		{"not JSON", "/cars/search", 200, `{`, `<`, "body is not JSON"},
		{"error code 400", "/cars/search", 400, "invalid_request", "bad_request", `is "bad_request"`},
		{"error code 502", "/cars/search", 502, "source_error", "source_failed", `is "source_failed"`},
		{"error code 504", "/cars/search", 504, "source_timeout", "timeout", `is "timeout"`},
		{"error field missing", "/cars/search", 502, `"code":"source_error",`, "", `fields ["message"]`},
		{"error shape", "/cars/search", 504, `{"error":`, `{"failure":`, `fields ["failure"]`},
	} {
		t.Run("response/"+tt.name, func(t *testing.T) {
			changed := slices.Clone(exchanges)
			ex := &changed[find(t, tt.path, tt.status)]
			ex.body = replace(t, ex.body, tt.old, tt.new)
			check(t, doc, changed, tt.want)
		})
	}
	t.Run("response/status", func(t *testing.T) {
		changed := slices.Clone(exchanges)
		changed[find(t, "/cars/search", 502)].status = 500
		check(t, doc, changed, "/cars/search 500: not documented")
		check(t, doc, changed, "/cars/search 502: documented but not tested")
	})
	t.Run("response/content type", func(t *testing.T) {
		changed := slices.Clone(exchanges)
		changed[find(t, "/healthz", 200)].contentType = "application/json; charset=utf-8"
		check(t, doc, changed, "/healthz 200: content type")
	})
}

func TestFileExamples(t *testing.T) {
	doc := readDocument(t)
	for path, methods := range doc.Paths {
		for _, op := range methods {
			for status, resp := range op.Responses {
				for contentType, media := range resp.Content {
					if media.Example == nil {
						t.Errorf("%s %s %s: no example", path, status, contentType)
						continue
					}
					for _, problem := range compareValue(path+" "+status+": example", media.Schema, media.Example) {
						t.Error(problem)
					}
				}
			}
		}
	}

	data, err := json.Marshal(doc.Paths["/cars/search"]["get"].Responses["200"].Content["application/json"].Example)
	if err != nil {
		t.Fatal(err)
	}
	var example cars.Result
	if err := json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	starting, err := newStore(t).Get(context.Background(), carstore.Query{})
	if err != nil {
		t.Fatal(err)
	}
	for _, car := range example.Cars {
		if !slices.Contains(starting.Cars, carstore.Car(car)) {
			t.Errorf("example car %v is not a starting car", car)
		}
	}
}

func TestFileDescribesAPI(t *testing.T) {
	doc := readDocument(t)
	if !regexp.MustCompile(`^3\.0\.\d+$`).MatchString(doc.OpenAPI) {
		t.Errorf("openapi = %q, want 3.0.x", doc.OpenAPI)
	}
	if doc.Servers != nil || bytes.Contains(readFile(t, "openapi.json"), []byte("://")) {
		t.Error("the file contains a server or an absolute URL, want no fixed host")
	}
	wantText(t, "general description", doc.Info.Description, "HEAD", "404", "405", "plain-text",
		"24 sample cars, some with real names and some invented")

	got := map[string][]string{} // statuses by path and method
	for path, methods := range doc.Paths {
		for method, op := range methods {
			got[method+" "+path] = slices.Sorted(maps.Keys(op.Responses))
			for status, resp := range op.Responses {
				if types := slices.Collect(maps.Keys(resp.Content)); !slices.Equal(types, []string{"application/json"}) {
					t.Errorf("%s %s: content types %q, want only application/json", path, status, types)
				}
			}
		}
	}
	want := map[string][]string{
		"get /healthz":     {"200"},
		"get /cars/search": {"200", "400", "502", "504"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("operations = %v, want %v", got, want)
	}

	health := doc.Paths["/healthz"]["get"]
	if len(health.Parameters) != 0 {
		t.Errorf("/healthz parameters = %v, want none", health.Parameters)
	}
	body := func(op operation, status string) schema {
		return op.Responses[status].Content["application/json"].Schema
	}
	if enum := body(health, "200").Properties["status"].Enum; !slices.Equal(enum, []string{"ok"}) {
		t.Errorf("/healthz status enum = %q, want only ok", enum)
	}

	search := doc.Paths["/cars/search"]["get"]
	for status, code := range map[string]string{"400": "invalid_request", "502": "source_error", "504": "source_timeout"} {
		if enum := body(search, status).Properties["error"].Properties["code"].Enum; !slices.Equal(enum, []string{code}) {
			t.Errorf("/cars/search %s code enum = %q, want only %q", status, enum, code)
		}
	}
	list := body(search, "200").Properties["cars"]
	if list.MaxItems == nil || *list.MaxItems != 50 {
		t.Error("/cars/search 200: cars has no maxItems of 50")
	}
	wantText(t, "cars", list.Description, "never `null`")
	wantText(t, "/cars/search 200", search.Responses["200"].Description,
		"sorted by make, then model", "first 50", "does not say if there are more")
	wantText(t, "/cars/search", search.Description, "At least one of `make` and `model` is required",
		"both must match", "Unknown parameters are ignored", "cannot be decoded", "not valid UTF-8")

	matches := map[string]string{"make": "the whole make", "model": "the start of the model name"}
	var names []string
	for _, p := range search.Parameters {
		names = append(names, p.Name)
		if p.In != "query" || p.Required || p.Schema.Type != "string" {
			t.Errorf("parameter %+v, want an optional string in the query", p)
		}
		if p.Schema.MinLength == nil || *p.Schema.MinLength != 2 {
			t.Errorf("%s has no minLength of 2", p.Name)
		}
		if p.Schema.MaxLength != nil {
			t.Errorf("%s has maxLength %d, but the limit applies after trimming", p.Name, *p.Schema.MaxLength)
		}
		wantText(t, p.Name, p.Description, matches[p.Name], "2 to 50 characters after surrounding whitespace is removed",
			"Case is ignored", "`%` and `*` have no special meaning", "at most once")
	}
	if !slices.Equal(names, []string{"make", "model"}) {
		t.Errorf("/cars/search parameters = %q, want make and model", names)
	}
}

func wantText(t *testing.T, name, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s: description %q does not contain %q", name, text, part)
		}
	}
}

func TestOnlyOneOpenAPIFile(t *testing.T) {
	readFile(t, filepath.Join(repoRoot, "go.mod")) // repoRoot is right
	version := regexp.MustCompile(`["']?\b(openapi|swagger)["']?\s*:\s*["']?\d`)
	var found []string
	err := filepath.WalkDir(repoRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != repoRoot && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir // tools' folders, such as .git
			}
			return nil
		}
		if !slices.Contains([]string{".json", ".yaml", ".yml"}, strings.ToLower(filepath.Ext(path))) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil && version.Match(data) {
			found = append(found, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(repoRoot, "internal/docs/openapi.json")}; !slices.Equal(found, want) {
		t.Errorf("OpenAPI files = %q, want %q", found, want)
	}
}

func TestPageLoadsOnlyFromItsServer(t *testing.T) {
	page := string(readFile(t, "page.html"))
	handler := server.NewHandler(slog.New(slog.DiscardHandler), cars.NewSource(newStore(t)), waitLimit)

	var links []string
	for _, match := range regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["']?([^"'\s>]*)`).FindAllStringSubmatch(page, -1) {
		link := match[1]
		links = append(links, link)
		if strings.HasPrefix(link, "data:") {
			continue
		}
		if !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//") {
			t.Errorf("link %q is not an absolute path on the same server", link)
			continue
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, link, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", link, rec.Code)
		}
	}
	for _, want := range []string{"data:,", "/docs/swagger-ui.css", "/docs/swagger-ui-bundle.js"} {
		if !slices.Contains(links, want) {
			t.Errorf("links = %q, want %q among them", links, want)
		}
	}
	if strings.Contains(page, "://") {
		t.Error("the page contains an absolute URL")
	}
	for _, setting := range []string{`\burl:\s*"/openapi\.json"`, `\bvalidatorUrl:\s*null\b`} {
		if !regexp.MustCompile(setting).MatchString(page) {
			t.Errorf("the page has no setting that matches %s", setting)
		}
	}
	for _, path := range []string{"/healthz", "/cars/search"} {
		if strings.Contains(page, path) {
			t.Errorf("the page repeats details of %s from openapi.json", path)
		}
	}
}

// TestSwaggerUIFilesUnmodified pins the files of swagger-ui-dist 5.36.0. Change
// the hashes only together with the release named in README.md.
func TestSwaggerUIFilesUnmodified(t *testing.T) {
	want := map[string]string{
		"LICENSE":                          "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30",
		"NOTICE":                           "0d20d1adef18aee3f40dd258172155521ce702ac445cb5f7b7d60ed32dad2fb2",
		"swagger-ui-bundle.js":             "b164c5a22535e40dae08c00271674a67e437ec195098c55fcedf8ffac7ac3c88",
		"swagger-ui-bundle.js.LICENSE.txt": "37eb6e7e59aed57b2c1acf076574b818ea07b74265717e0bd67b59e0baf9abbb",
		"swagger-ui.css":                   "7eb9f5a125e4bc9b3f0b71869b66d1a3d7c501f972f53d44ef91c2ae6c5bda5e",
	}
	entries, err := os.ReadDir("swagger-ui")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, entry := range entries {
		sum := sha256.Sum256(readFile(t, filepath.Join("swagger-ui", entry.Name())))
		got[entry.Name()] = hex.EncodeToString(sum[:])
	}
	if !maps.Equal(got, want) {
		t.Errorf("SHA-256 of the files = %v, want %v", got, want)
	}
}

type failingWriter struct{ http.ResponseWriter }

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("made-up write failure") }

func TestWriteFailureIsLogged(t *testing.T) {
	var logs bytes.Buffer
	docs.NewPageHandler(slog.New(slog.NewJSONHandler(&logs, nil))).
		ServeHTTP(failingWriter{httptest.NewRecorder()}, httptest.NewRequest(http.MethodGet, "/docs", nil))
	var entry struct{ Level, Path, Error string }
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("log %q is not one JSON line: %v", logs.String(), err)
	}
	if entry.Level != "ERROR" || entry.Path != "/docs" || entry.Error != "made-up write failure" {
		t.Errorf("log = %+v, want the write failure for /docs", entry)
	}
}
