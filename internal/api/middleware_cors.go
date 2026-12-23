package api

import (
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// allowedOrigins are the web origins that can call the API from a browser, besides its own.
type allowedOrigins struct {
	any  bool
	list map[string]bool
}

func parseAllowedOrigins(raw string) allowedOrigins {
	out := allowedOrigins{list: make(map[string]bool)}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSuffix(strings.TrimSpace(part), "/")
		if part == "" {
			continue
		}
		if part == "*" {
			out.any = true
			continue
		}
		u, err := url.Parse(part)
		if err != nil || u.Scheme == "" || u.Host == "" || part != u.Scheme+"://"+u.Host {
			log.Printf("allowed origins: ignoring invalid entry %q, it should look like https://app.example.com", part)
			continue
		}
		out.list[strings.ToLower(part)] = true
	}
	return out
}

// cors lets the origins in ALLOWED_ORIGINS call the API. Without any, browsers only allow the API's own origin.
func cors(next http.Handler) http.Handler {
	return corsWith(parseAllowedOrigins(os.Getenv("ALLOWED_ORIGINS")), next)
}

func corsWith(allowed allowedOrigins, next http.Handler) http.Handler {
	if !allowed.any && len(allowed.list) == 0 {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		switch {
		case origin != "" && allowed.list[strings.ToLower(origin)]:
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
		case origin != "" && allowed.any:
			// No credentials: any website could use the user's cookie
			h.Set("Access-Control-Allow-Origin", "*")
		default:
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Access-Control-Expose-Headers", "Retry-After")

		// Preflight
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "3600")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
