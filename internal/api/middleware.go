package api

import (
	"log"
	"net/http"
	"time"
)

func (s *Server) withMiddleware(h http.Handler) http.Handler {
	return recoverPanic(logRequests(cors(s.rateLimit(jsonRoutingErrors(h)))))
}

// logRequests logs method, path, status, and duration for every request.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start))
	})
}

// recoverPanic ensures a panic in any handler returns a 500 instead of crashing the whole server process
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic handling %s %s: %v", r.Method, r.URL.Path, rec)
				writeErrorMessage(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// jsonRoutingErrors makes the 404 and 405 of the router JSON, like every other error. No handler returns those.
func jsonRoutingErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&routingErrorWriter{ResponseWriter: w}, r)
	})
}

type routingErrorWriter struct {
	http.ResponseWriter
	replaced bool
}

func (rw *routingErrorWriter) WriteHeader(status int) {
	switch status {
	case http.StatusNotFound:
		rw.replaced = true
		writeErrorMessage(rw.ResponseWriter, status, "not found")
	case http.StatusMethodNotAllowed:
		rw.replaced = true
		writeErrorMessage(rw.ResponseWriter, status, "method not allowed")
	default:
		rw.ResponseWriter.WriteHeader(status)
	}
}

func (rw *routingErrorWriter) Write(b []byte) (int, error) {
	if rw.replaced {
		return len(b), nil // drop the plain text message
	}
	return rw.ResponseWriter.Write(b)
}

// statusWriter captures the status code so logRequests can report it
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(status int) {
	sw.status = status
	sw.ResponseWriter.WriteHeader(status)
}
