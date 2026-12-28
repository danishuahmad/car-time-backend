package cars

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// SearchTimeout is how long the running server gives the source per search.
const SearchTimeout = 10 * time.Second

// Search values must have this many code points.
const (
	minValueLength = 2
	maxValueLength = 50
)

// NewSearchHandler returns the handler for GET /cars/search. It gives the
// source up to timeout to answer.
func NewSearchHandler(logger *slog.Logger, source Source, timeout time.Duration) http.Handler {
	return &searchHandler{logger: logger, source: source, timeout: timeout}
}

type searchHandler struct {
	logger  *slog.Logger
	source  Source
	timeout time.Duration
}

func (h *searchHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	query, err := parseQuery(r.URL.RawQuery)
	if err != nil {
		h.writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	result, err := h.source.Search(ctx, query)

	// The contexts decide the outcome, not the error: a source can return
	// anything after the limit, or its own deadline error before it.
	if r.Context().Err() != nil {
		return // the client is gone, which is not a source failure
	}
	if ctx.Err() != nil {
		if err == nil {
			err = ctx.Err()
		}
		h.logger.ErrorContext(r.Context(), "car source timed out", "error", err)
		h.writeError(w, r, http.StatusGatewayTimeout, "source_timeout", "the car source took too long to answer")
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "car source failed", "error", err)
		h.writeError(w, r, http.StatusBadGateway, "source_error", "the car source failed")
		return
	}

	if result.Cars == nil {
		result.Cars = []Car{} // encoded as [], not null
	}
	h.writeJSON(w, r, http.StatusOK, result)
}

// parseQuery reads and validates the search values. Its errors are shown to
// the client.
func parseQuery(rawQuery string) (Query, error) {
	// URL.Query would silently drop the parts it cannot decode.
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return Query{}, errors.New("the query string cannot be decoded")
	}
	if !values.Has("make") && !values.Has("model") {
		return Query{}, errors.New("give make, model or both")
	}

	var query Query
	if query.Make, err = parseValue(values, "make"); err != nil {
		return Query{}, err
	}
	if query.Model, err = parseValue(values, "model"); err != nil {
		return Query{}, err
	}
	return query, nil
}

// parseValue returns the trimmed value of a parameter, or "" if it is absent.
func parseValue(values url.Values, name string) (string, error) {
	if !values.Has(name) {
		return "", nil
	}
	if len(values[name]) > 1 {
		return "", fmt.Errorf("%s must be given only once", name)
	}
	value := values.Get(name)
	if !utf8.ValidString(value) {
		return "", fmt.Errorf("%s must be valid UTF-8", name)
	}
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n < minValueLength || n > maxValueLength {
		return "", fmt.Errorf("%s must be %d to %d characters long", name, minValueLength, maxValueLength)
	}
	return value, nil
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *searchHandler) writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	h.writeJSON(w, r, status, errorResponse{errorDetail{Code: code, Message: message}})
}

func (h *searchHandler) writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		h.logger.ErrorContext(r.Context(), "write search response", "error", err)
	}
}
