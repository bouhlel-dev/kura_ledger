package httpx

import (
	"net/http"
	"runtime/debug"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/obs"
)

// requestID assigns (or echoes) a request id and stores it in the context so
// every error response and log line can quote the same value.
func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := sanitizeRequestID(r.Header.Get("X-Request-Id"))
		if rid == "" {
			rid = id.New("req")
		}
		w.Header().Set("X-Request-Id", rid)
		next.ServeHTTP(w, r.WithContext(aip.WithRequestID(r.Context(), rid)))
	})
}

// sanitizeRequestID rejects values that could spoof log lines; a client-supplied
// id is a convenience, not a trust boundary.
func sanitizeRequestID(v string) string {
	if len(v) == 0 || len(v) > 64 {
		return ""
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.':
		default:
			return ""
		}
	}
	return v
}

// recover turns a panic into a 500 carrying a request id, instead of dropping
// the connection, and logs the stack without ever sending it to the client.
func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic recovered",
					"panic", rec,
					"request_id", aip.RequestIDFrom(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"stack", string(debug.Stack()))
				aip.WriteError(w, r, aip.New(aip.CodeInternal, "INTERNAL", aip.RequestIDFrom(r.Context())))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the response status for access logging.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (rec *statusRecorder) WriteHeader(code int) {
	if rec.wroteHeader {
		return
	}
	rec.status = code
	rec.wroteHeader = true
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *statusRecorder) Write(b []byte) (int, error) {
	if !rec.wroteHeader {
		rec.status = http.StatusOK
		rec.wroteHeader = true
	}
	return rec.ResponseWriter.Write(b)
}

// logRequests emits one structured line per request and records the metrics the
// API exposes. It never logs bodies or headers, so the log stays free of
// credentials and PII.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never instrument the scrape itself; it is noise, not traffic.
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		start := time.Now()
		obs.HTTPInFlight().Inc()
		defer obs.HTTPInFlight().Dec()

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		elapsed := time.Since(start)

		// r.Pattern is set by the ServeMux after it matches, so the metric uses
		// the route template (bounded cardinality) rather than the raw path.
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		obs.ObserveHTTPRequest(r.Method, route, rec.status, elapsed.Seconds())

		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", elapsed.Milliseconds(),
			"request_id", aip.RequestIDFrom(r.Context()))
	})
}
