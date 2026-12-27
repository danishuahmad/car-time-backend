package cars_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danishuahmad/car-time-backend/internal/cars"
)

// waitLimit bounds every wait, so broken code fails a test instead of
// hanging it.
const waitLimit = 5 * time.Second

func TestSearchTimeout(t *testing.T) {
	if cars.SearchTimeout != 10*time.Second {
		t.Errorf("SearchTimeout = %v, want 10s", cars.SearchTimeout)
	}
}

func TestSearchMatching(t *testing.T) {
	samplon := cars.Car{Make: "Examplo", Model: "Samplon"}
	samplonPlus := cars.Car{Make: "Examplo", Model: "Samplon Plus"}
	bigSamplon := cars.Car{Make: "Examplo", Model: "Big Samplon"}
	otherMake := cars.Car{Make: "Examplo Zwei", Model: "Samplon"}
	umlaut := cars.Car{Make: "Müstermobil", Model: "Ärmelix"}
	// Ⱥ takes two bytes, its lower-case form ⱥ takes three.
	stroke := cars.Car{Make: "Ⱥlphamobil", Model: "Ⱥrix Long"}
	special := cars.Car{Make: `L%_*'";mobil`, Model: `M%_*'";odel`}
	plain := cars.Car{Make: "Lxxxxxxmobil", Model: "Mxxxxxxodel"}
	source := cars.NewMemorySource([]cars.Car{
		samplon, samplonPlus, bigSamplon, otherMake, umlaut, stroke, special, plain,
	})

	tests := []struct {
		name        string
		make, model string
		want        []cars.Car
	}{
		{"whole make", "Examplo", "", []cars.Car{bigSamplon, samplon, samplonPlus}},
		{"partial make", "Exampl", "", nil},
		{"start of model", "", "Samplon", []cars.Car{samplon, samplonPlus, otherMake}},
		{"later part of model", "", "Plus", nil},
		{"make and model", "Examplo", "Samplon", []cars.Car{samplon, samplonPlus}},
		{"model of another make", "Müstermobil", "Samplon", nil},
		{"unknown make", "Nonexisto", "", nil},
		{"ASCII case", "eXAMPLO", "sAMPLON p", []cars.Car{samplonPlus}},
		{"non-ASCII case, upper", "MÜSTERMOBIL", "ÄRM", []cars.Car{umlaut}},
		{"non-ASCII case, lower", "müstermobil", "ärm", []cars.Car{umlaut}},
		{"case changes byte length", "ⱥLPHAMOBIL", "ⱥRIX l", []cars.Car{stroke}},
		{"surrounding whitespace", " \tExamplo\n", "  Samplon Plus ", []cars.Car{samplonPlus}},
		{"special characters in make", `l%_*'";mobil`, "", []cars.Car{special}},
		{"special characters in model", "", `m%_*'";`, []cars.Car{special}},
		{"percent is no wildcard", "L%mobil", "", nil},
		{"asterisk is no wildcard", "", "M*", nil},
		{"underscore is no wildcard", "", "M_", nil},
		{"quote is literal", "", "Samplon'", nil},
		{"semicolon is literal", "", "Samplon;", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := url.Values{}
			if tt.make != "" {
				values.Set("make", tt.make)
			}
			if tt.model != "" {
				values.Set("model", tt.model)
			}
			rec := search(slog.DiscardHandler, source, waitLimit, values.Encode())
			checkResponse(t, rec, http.StatusOK)
			var got cars.Result
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Cars, tt.want) {
				t.Errorf("cars = %v, want %v", got.Cars, tt.want)
			}
			if got.Credit != sampleCredit {
				t.Errorf("credit = %q, want %q", got.Credit, sampleCredit)
			}
			if tt.want == nil && !strings.Contains(rec.Body.String(), `"cars":[]`) {
				t.Errorf(`body = %s, want it to contain "cars":[]`, rec.Body)
			}
		})
	}
}

// The parsed body is compared as a whole, so extra fields fail the test.
func TestSearchResponseShape(t *testing.T) {
	source := &fakeSource{search: func(context.Context) (cars.Result, error) {
		return cars.Result{Cars: []cars.Car{{Make: "Examplo", Model: "Samplon"}}, Credit: "Another made-up credit"}, nil
	}}
	rec := search(slog.DiscardHandler, source, waitLimit, "make=examplo")
	checkResponse(t, rec, http.StatusOK)
	var got any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"cars":   []any{map[string]any{"make": "Examplo", "model": "Samplon"}},
		"credit": "Another made-up credit",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}

func TestSearchNilCarsBecomeEmptyList(t *testing.T) {
	source := &fakeSource{search: func(context.Context) (cars.Result, error) {
		return cars.Result{Credit: "Another made-up credit"}, nil
	}}
	rec := search(slog.DiscardHandler, source, waitLimit, "make=examplo")
	checkResponse(t, rec, http.StatusOK)
	for _, part := range []string{`"cars":[]`, `"credit":"Another made-up credit"`} {
		if !strings.Contains(rec.Body.String(), part) {
			t.Errorf("body = %s, want it to contain %s", rec.Body, part)
		}
	}
}

func TestSearchValidInput(t *testing.T) {
	long := strings.Repeat("ä", 50)
	tests := []struct {
		name, rawQuery string
		want           cars.Query
	}{
		{"make only", "make=Examplo", cars.Query{Make: "Examplo"}},
		{"model only", "model=Samplon", cars.Query{Model: "Samplon"}},
		{"both", "make=Examplo&model=Samplon", cars.Query{Make: "Examplo", Model: "Samplon"}},
		{"2 characters", "make=ab&model=xy", cars.Query{Make: "ab", Model: "xy"}},
		{"2 non-ASCII characters", "make=%C3%A4%C3%B6&model=%C3%B6%C3%A4", cars.Query{Make: "äö", Model: "öä"}},
		{"50 characters", "make=" + strings.Repeat("a", 50), cars.Query{Make: strings.Repeat("a", 50)}},
		{"50 non-ASCII characters", url.Values{"make": {long}, "model": {long}}.Encode(), cars.Query{Make: long, Model: long}},
		{"50 characters after trimming", url.Values{"make": {" \t" + long + "\n "}}.Encode(), cars.Query{Make: long}},
		{"inner whitespace kept", "model=+Samplon++Plus+", cars.Query{Model: "Samplon  Plus"}},
		{"encoded semicolon", "make=a%3Bb", cars.Query{Make: "a;b"}},
		{"unknown parameters", "x=1&make=Examplo&Model=a&x=2", cars.Query{Make: "Examplo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &fakeSource{search: func(context.Context) (cars.Result, error) { return cars.Result{}, nil }}
			checkResponse(t, search(slog.DiscardHandler, source, waitLimit, tt.rawQuery), http.StatusOK)
			if want := []cars.Query{tt.want}; !slices.Equal(source.queries, want) {
				t.Errorf("source got queries %+v, want %+v", source.queries, want)
			}
		})
	}
}

func TestSearchInvalidInput(t *testing.T) {
	type test struct {
		name, rawQuery string
		inMessage      string // the parameter that the message must name
	}
	tests := []test{
		{"no parameters", "", ""},
		{"only unknown parameters", "x=1&colour=red", ""},
		{"parameter names in the wrong case", "Make=Examplo&MODEL=Samplon", ""},
		{"broken escape in unknown parameter", "make=Examplo&x=%zz", ""},
		{"raw semicolon", "make=Examplo;model=Samplon", ""},
	}
	for _, names := range [][2]string{{"make", "model"}, {"model", "make"}} {
		name, other := names[0], names[1]
		tests = append(tests,
			test{name + " empty", name + "=", name},
			test{name + " without equals sign", name, name},
			test{name + " only whitespace", name + "=+%09%0A", name},
			test{name + " empty beside valid " + other, name + "=&" + other + "=Examplo", name},
			test{name + " only whitespace beside valid " + other, other + "=Examplo&" + name + "=++", name},
			test{name + " 1 character", name + "=a", name},
			test{name + " 1 non-ASCII character", name + "=%C3%A4", name},
			test{name + " 1 character after trimming", name + "=++a++", name},
			test{name + " 51 characters", name + "=" + strings.Repeat("a", 51), name},
			test{name + " 51 non-ASCII characters", name + "=" + strings.Repeat("%C3%A4", 51), name},
			test{name + " repeated", name + "=Examplo&" + name + "=Examplo", name},
			test{name + " repeated, one empty", name + "=Examplo&" + name + "=", name},
			test{name + " broken escape", name + "=Examplo%zz", ""},
			test{name + " cut-off escape", name + "=Examplo%4", ""},
			test{name + " invalid UTF-8", name + "=Examplo%FF", name},
		)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &fakeSource{search: func(context.Context) (cars.Result, error) { return cars.Result{}, nil }}
			rec := search(slog.DiscardHandler, source, waitLimit, tt.rawQuery)
			message := checkError(t, rec, http.StatusBadRequest, "invalid_request")
			if !strings.Contains(message, tt.inMessage) {
				t.Errorf("message = %q, want it to name %q", message, tt.inMessage)
			}
			if len(source.queries) != 0 {
				t.Errorf("source was called with %+v, want no call", source.queries)
			}
		})
	}
}

func TestSearchSourceFails(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"any error", errors.New("made-up secret failure")},
		// The source's own time limit is not the handler's.
		{"own deadline error", fmt.Errorf("made-up secret failure: %w", context.DeadlineExceeded)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			source := &fakeSource{search: func(context.Context) (cars.Result, error) { return cars.Result{}, tt.err }}
			rec := search(slog.NewJSONHandler(&logs, nil), source, waitLimit, "make=examplo")
			checkError(t, rec, http.StatusBadGateway, "source_error")
			checkSourceFailure(t, source, rec, &logs, tt.err.Error())
		})
	}
}

func TestSearchSourceTooSlow(t *testing.T) {
	const secret = "made-up secret failure"
	tests := []struct {
		name   string
		result cars.Result
		err    error
		logged string
	}{
		{"deadline error", cars.Result{}, fmt.Errorf("%s: %w", secret, context.DeadlineExceeded), secret},
		{"unrelated error", cars.Result{}, errors.New(secret), secret},
		{"cars after the limit", cars.Result{Cars: []cars.Car{{Make: "Examplo", Model: "Samplon"}}}, nil, "context deadline exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			source := &fakeSource{search: func(ctx context.Context) (cars.Result, error) {
				select {
				case <-ctx.Done():
				case <-time.After(waitLimit):
					t.Error("the time limit did not cancel the source's context")
				}
				return tt.result, tt.err
			}}
			rec := search(slog.NewJSONHandler(&logs, nil), source, 10*time.Millisecond, "make=examplo")
			checkError(t, rec, http.StatusGatewayTimeout, "source_timeout")
			checkSourceFailure(t, source, rec, &logs, tt.logged)
		})
	}
}

func TestSearchClientDisconnects(t *testing.T) {
	var logs bytes.Buffer // read only after the handler has returned
	started, cause := make(chan struct{}), make(chan error, 1)
	source := &fakeSource{search: func(ctx context.Context) (cars.Result, error) {
		close(started)
		<-ctx.Done() // at the latest when the time limit passes
		cause <- ctx.Err()
		return cars.Result{}, ctx.Err()
	}}
	handler := cars.NewSearchHandler(slog.New(slog.NewJSONHandler(&logs, nil)), source, 2*waitLimit)
	finished := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/cars/search?make=examplo", nil)
	if err != nil {
		t.Fatal(err)
	}
	clientErr := make(chan error, 1)
	go func() {
		resp, err := srv.Client().Do(req)
		if err == nil {
			resp.Body.Close()
		}
		clientErr <- err
	}()

	receive(t, started, "the source to be called")
	cancel()
	if err := receive(t, clientErr, "the client to give up"); !errors.Is(err, context.Canceled) {
		t.Errorf("client error = %v, want context.Canceled", err)
	}
	if err := receive(t, cause, "the source's context to be cancelled"); !errors.Is(err, context.Canceled) {
		t.Errorf("source's context ended with %v, want context.Canceled", err)
	}
	receive(t, finished, "the handler to return")
	if logs.Len() != 0 {
		t.Errorf("a disconnect was logged:\n%s", logs.String())
	}
}

// fakeSource records its queries and answers with search.
type fakeSource struct {
	queries []cars.Query
	search  func(context.Context) (cars.Result, error)
}

func (s *fakeSource) Search(ctx context.Context, query cars.Query) (cars.Result, error) {
	s.queries = append(s.queries, query)
	return s.search(ctx)
}

func search(logs slog.Handler, source cars.Source, timeout time.Duration, rawQuery string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/cars/search", nil)
	req.URL.RawQuery = rawQuery
	rec := httptest.NewRecorder()
	cars.NewSearchHandler(slog.New(logs), source, timeout).ServeHTTP(rec, req)
	return rec
}

func checkResponse(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, status, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
}

// checkError checks an error response, including that it has no other fields,
// and returns its message.
func checkError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) string {
	t.Helper()
	checkResponse(t, rec, status)
	var got map[string]map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body = %s: %v", rec.Body, err)
	}
	message := got["error"]["message"]
	want := map[string]map[string]string{"error": {"code": code, "message": message}}
	if !reflect.DeepEqual(got, want) || message == "" {
		t.Errorf("body = %s, want only an error with code %q and a message", rec.Body, code)
	}
	return message
}

// checkSourceFailure checks that the source was called once, and that its
// error is in the single log entry but not in the response.
func checkSourceFailure(t *testing.T, source *fakeSource, rec *httptest.ResponseRecorder, logs *bytes.Buffer, errText string) {
	t.Helper()
	if len(source.queries) != 1 {
		t.Errorf("source was called %d times, want once", len(source.queries))
	}
	if strings.Contains(rec.Body.String(), errText) {
		t.Errorf("body = %s, want it without the source's error", rec.Body)
	}
	var entry struct{ Level, Error string }
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("logs are not one JSON entry: %v\n%s", err, logs)
	}
	if entry.Level != "ERROR" || !strings.Contains(entry.Error, errText) {
		t.Errorf("log entry = %s, want level ERROR and error %q", logs, errText)
	}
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
