// Package docs serves the OpenAPI file and a page to read and try the API.
package docs

import (
	_ "embed" // for the go:embed directives
	"log/slog"
	"net/http"
)

var (
	//go:embed openapi.json
	openAPIFile []byte

	//go:embed page.html
	page []byte

	//go:embed swagger-ui/swagger-ui.css
	stylesheet []byte

	//go:embed swagger-ui/swagger-ui-bundle.js
	script []byte
)

// NewOpenAPIHandler returns the handler for GET /openapi.json.
func NewOpenAPIHandler(logger *slog.Logger) http.Handler {
	return newFileHandler(logger, "application/json", openAPIFile)
}

// NewPageHandler returns the handler for GET /docs. The page loads the
// OpenAPI file, the stylesheet and the script by absolute path.
func NewPageHandler(logger *slog.Logger) http.Handler {
	return newFileHandler(logger, "text/html; charset=utf-8", page)
}

// NewStylesheetHandler returns the handler for GET /docs/swagger-ui.css.
func NewStylesheetHandler(logger *slog.Logger) http.Handler {
	return newFileHandler(logger, "text/css; charset=utf-8", stylesheet)
}

// NewScriptHandler returns the handler for GET /docs/swagger-ui-bundle.js.
func NewScriptHandler(logger *slog.Logger) http.Handler {
	return newFileHandler(logger, "text/javascript; charset=utf-8", script)
}

func newFileHandler(logger *slog.Logger, contentType string, content []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		if _, err := w.Write(content); err != nil {
			logger.ErrorContext(r.Context(), "write docs response", "path", r.URL.Path, "error", err)
		}
	})
}
