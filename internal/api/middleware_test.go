package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })

	tests := []struct {
		name, allowed, method, origin string
		status                        int
		allowOrigin, credentials      string
	}{
		{"disabled", "", "GET", "https://app.example.com", 418, "", ""},
		{"disabled preflight", "", "OPTIONS", "https://app.example.com", 418, "", ""},
		{"allowed", "https://other.com, https://app.example.com/", "GET", "https://app.example.com", 418, "https://app.example.com", "true"},
		{"allowed preflight", "https://app.example.com", "OPTIONS", "https://app.example.com", 204, "https://app.example.com", "true"},
		{"not allowed", "https://app.example.com", "GET", "https://evil.com", 418, "", ""},
		{"not allowed preflight", "https://app.example.com", "OPTIONS", "https://evil.com", 418, "", ""},
		{"similar origin", "https://app.example.com", "GET", "https://app.example.com.evil.com", 418, "", ""},
		{"different scheme", "https://app.example.com", "GET", "http://app.example.com", 418, "", ""},
		{"any origin never gets credentials", "*", "GET", "https://evil.com", 418, "*", ""},
		{"listed origin keeps credentials with *", "*,https://app.example.com", "GET", "https://app.example.com", 418, "https://app.example.com", "true"},
		{"no origin", "https://app.example.com", "GET", "", 418, "", ""},
		{"invalid entry", "app.example.com", "GET", "app.example.com", 418, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/sessions", nil)
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.method == "OPTIONS" {
				r.Header.Set("Access-Control-Request-Method", "POST")
			}
			w := httptest.NewRecorder()
			corsWith(parseAllowedOrigins(tt.allowed), next).ServeHTTP(w, r)

			if w.Code != tt.status {
				t.Errorf("status %d, want %d", w.Code, tt.status)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != tt.allowOrigin {
				t.Errorf("allow origin %q, want %q", got, tt.allowOrigin)
			}
			if got := w.Header().Get("Access-Control-Allow-Credentials"); got != tt.credentials {
				t.Errorf("credentials %q, want %q", got, tt.credentials)
			}
		})
	}
}

func TestJSONRoutingErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /things", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	h := jsonRoutingErrors(mux)

	for _, tt := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/things", 200, "ok"},
		{"GET", "/nope", 404, `{"error":"not found"}`},
		{"POST", "/things", 405, `{"error":"method not allowed"}`},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
		if w.Code != tt.status || strings.TrimSpace(w.Body.String()) != tt.body {
			t.Errorf("%s %s: got %d %q", tt.method, tt.path, w.Code, w.Body.String())
		}
		if tt.status != 200 && w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s %s: content type %q", tt.method, tt.path, w.Header().Get("Content-Type"))
		}
		if tt.status == 405 && w.Header().Get("Allow") == "" {
			t.Error("missing Allow header")
		}
	}
}
