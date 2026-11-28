package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessLogNeverLogsTheRawPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	})
	mux.HandleFunc("POST /admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		t.Error("cross-origin request reached the handler")
	})
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/static/style.css" {
			http.NotFound(w, r)
		}
	})
	protection := http.NewCrossOriginProtection()
	const marker = "privateSegmentValue"
	for _, tc := range []struct {
		name, method, target, origin, pattern string
		status                                int
	}{
		{"matched", "GET", "/admin/users/" + marker, "", "GET /admin/users/{id}", 403},
		{"unmatched", "GET", "/" + marker, "", "unmatched", 404},
		{"clean-path redirect", "GET", "/admin//users/" + marker, "", "GET /admin/users/{id}", 307},
		{"refused before routing", "POST", "/admin/users/" + marker, "https://elsewhere.example", "POST /admin/users/{id}", 403},
		{"successful static", "HEAD", "/static/style.css", "", "", 200},
		{"missing static", "GET", "/static/" + marker, "", "GET /static/", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&buf, nil))
			req := httptest.NewRequest(tc.method, tc.target, nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			Logging(log, mux, protection.Handler(mux)).ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if tc.pattern == "" {
				if buf.Len() != 0 {
					t.Error("successful static request was logged")
				}
				return
			}
			if strings.Contains(buf.String(), marker) {
				t.Error("access log exposed the raw path")
			}
			var row struct {
				Msg, Pattern string
				Status       int
			}
			if err := json.Unmarshal(buf.Bytes(), &row); err != nil || row.Msg != "request" || row.Pattern != tc.pattern || row.Status != tc.status {
				t.Errorf("access log did not record %q with status %d: %v", tc.pattern, tc.status, err)
			}
		})
	}
}
