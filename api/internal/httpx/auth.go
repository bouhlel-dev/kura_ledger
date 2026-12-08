package httpx

import (
	"context"
	"crypto/sha256"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/store"
)

// actor identifies the authenticated API key behind a request.
type actor struct {
	id     string
	scopes []string
}

type actorKey struct{}

func withActor(ctx context.Context, a actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func actorFrom(ctx context.Context) (actor, bool) {
	a, ok := ctx.Value(actorKey{}).(actor)
	return a, ok
}

// authenticate resolves the API key to its record, enforces scope and the
// per-key rate limit, then passes the request on with the actor in context.
// Only the SHA-256 of the secret is ever compared, so the stored value is not a
// usable credential on its own.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := apiKeyFrom(r)
		if raw == "" {
			s.fail(w, r, aip.New(aip.CodeUnauthenticated, "UNAUTHENTICATED"))
			return
		}
		sum := sha256.Sum256([]byte(raw))
		key, err := s.store.GetAPIKeyByHash(r.Context(), sum[:])
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				s.fail(w, r, aip.New(aip.CodeUnauthenticated, "UNAUTHENTICATED"))
				return
			}
			s.fail(w, r, err)
			return
		}
		if key.Status != "ACTIVE" {
			s.fail(w, r, aip.New(aip.CodeUnauthenticated, "UNAUTHENTICATED"))
			return
		}
		if !scopeAllows(key.Scopes, r.Method) {
			s.fail(w, r, aip.New(aip.CodePermissionDenied, "PERMISSION_DENIED"))
			return
		}
		if retry, ok := s.limiter.allow(key.ID, key.RateLimitPerMinute, time.Now()); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			s.fail(w, r, aip.New(aip.CodeResourceExhausted, "RATE_LIMITED", strconv.Itoa(retry)))
			return
		}
		if s.limiter.shouldTouch(key.ID, time.Now()) {
			go func() { _ = s.store.TouchAPIKey(context.Background(), key.ID) }()
		}
		next.ServeHTTP(w, r.WithContext(withActor(r.Context(), actor{id: key.ID, scopes: key.Scopes})))
	})
}

// apiKeyFrom reads the key from the Authorization header, falling back to the
// X-API-Key header for convenience.
func apiKeyFrom(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return strings.TrimSpace(r.Header.Get("X-API-Key"))
}

// scopeAllows applies Kura's coarse scope model: reads need "read", writes need
// "write", and "admin" or "*" grants everything.
func scopeAllows(scopes []string, method string) bool {
	if len(scopes) == 0 {
		return false
	}
	want := "read"
	if method != http.MethodGet && method != http.MethodHead {
		want = "write"
	}
	for _, s := range scopes {
		if s == "*" || s == "admin" || s == want {
			return true
		}
	}
	return false
}

// bucket is a per-key token bucket.
type bucket struct {
	tokens    float64
	last      time.Time
	lastTouch time.Time
}

// rateLimiter is an in-memory token bucket keyed by API key id. It is good
// enough for a single instance; a fleet would back the same interface with
// Redis, which is why the store already carries the per-key limit.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: make(map[string]*bucket)}
}

// allow refills the bucket for elapsed time and consumes one token. It returns
// the number of seconds to wait when the bucket is empty.
func (l *rateLimiter) allow(key string, perMinute int, now time.Time) (int, bool) {
	if perMinute <= 0 {
		return 0, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: float64(perMinute), last: now}
		l.buckets[key] = b
	}
	rate := float64(perMinute) / 60.0
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(float64(perMinute), b.tokens+elapsed*rate)
		b.last = now
	}
	if b.tokens < 1 {
		wait := int(math.Ceil((1 - b.tokens) / rate))
		if wait < 1 {
			wait = 1
		}
		return wait, false
	}
	b.tokens--
	return 0, true
}

// shouldTouch throttles last_used_at updates to once a minute per key so the
// hot path does not write to the database on every request.
func (l *rateLimiter) shouldTouch(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil || now.Sub(b.lastTouch) < time.Minute {
		return false
	}
	b.lastTouch = now
	return true
}
