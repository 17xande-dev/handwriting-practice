package middleware

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// statusRecorder captures the status code for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// RoutePattern labels requests before routing, including those refused by a
// wrapper. Only method-qualified route patterns are logged.
func RoutePattern(mux *http.ServeMux, r *http.Request) string {
	_, pattern := mux.Handler(r)
	// Handler can return a bare redirect path containing user input.
	if i := strings.IndexAny(pattern, " \t"); i > 0 {
		method := pattern[:i]
		if method == r.Method || (method == http.MethodGet && r.Method == http.MethodHead) {
			return pattern
		}
	}
	return "unmatched"
}

// Logging records the registered route. Successful static requests are skipped
// because the assets fetched on every page load would drown out other requests.
func Logging(log *slog.Logger, mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		pattern := RoutePattern(mux, r)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if pattern == "GET /static/" && rec.status < 400 {
			return
		}
		log.InfoContext(r.Context(), "request",
			"method", r.Method,
			"pattern", pattern,
			"status", rec.status,
			"dur", time.Since(start).Round(time.Microsecond))
	})
}
