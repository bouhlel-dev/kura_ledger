package httpx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/store"
)

// idempotencyTTL is how long a stored response stays replayable.
const idempotencyTTL = 24 * time.Hour

// idemState is per-request scratch space: handlers record the id of the
// resource they created so it can be stored alongside the key.
type idemState struct{ resourceID string }

type idemStateKey struct{}

func setIdemResource(ctx context.Context, id string) {
	if st, ok := ctx.Value(idemStateKey{}).(*idemState); ok {
		st.resourceID = id
	}
}

// idempotent makes a mutating handler safe to retry.
//
// The key, the effect and the stored response live in one transaction. The
// unique index on idempotency_keys serialises duplicates: a concurrent second
// request blocks on the reservation until the first commits, then replays the
// stored response instead of performing the effect twice. A failed attempt
// rolls back, which frees the key so a genuine retry can proceed.
func (s *Server) idempotent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			s.fail(w, r, aip.New(aip.CodeInvalidArgument, "MISSING_IDEMPOTENCY_KEY"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			s.fail(w, r, aip.Newf(aip.CodeInvalidArgument, "INVALID_ARGUMENT", "could not read body: %v", err))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		hash := requestHash(r.Method, r.URL.Path, body)

		ctx := r.Context()
		tx, err := s.store.Begin(ctx)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()

		owner, err := tx.IdemReserve(ctx, key, hash, r.Method, r.URL.Path, time.Now().Add(idempotencyTTL))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !owner {
			rec, err := tx.IdemLock(ctx, key)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if !bytes.Equal(rec.RequestHash, hash) {
				s.fail(w, r, aip.New(aip.CodeAlreadyExists, "IDEMPOTENCY_KEY_REUSED", key))
				return
			}
			if rec.State != "COMPLETED" {
				s.fail(w, r, aip.New(aip.CodeAborted, "IDEMPOTENCY_IN_PROGRESS", key))
				return
			}
			_ = tx.Rollback(ctx)
			s.replay(w, r, rec)
			return
		}

		state := &idemState{}
		hctx := context.WithValue(withRepo(ctx, tx), idemStateKey{}, state)
		rec := &recorder{ResponseWriter: w}

		next.ServeHTTP(rec, r.WithContext(hctx))

		status := rec.status()
		if status < 200 || status > 299 {
			// Nothing durable should survive a failed attempt; rolling back
			// also frees the key for a real retry.
			_ = tx.Rollback(ctx)
			rec.flush(w)
			return
		}
		if err := tx.IdemComplete(ctx, key, status, rec.buf.Bytes(), state.resourceID); err != nil {
			s.fail(w, r, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			s.fail(w, r, err)
			return
		}
		rec.flush(w)
	})
}

// replay writes a stored response verbatim, marking it so clients (and tests)
// can tell a replay from a fresh execution.
func (s *Server) replay(w http.ResponseWriter, r *http.Request, rec *store.IdemRecord) {
	status := http.StatusOK
	if rec.StatusCode != nil {
		status = *rec.StatusCode
	}
	if w.Header().Get("X-Request-Id") == "" {
		w.Header().Set("X-Request-Id", aip.RequestIDFrom(r.Context()))
	}
	w.Header().Set("Idempotent-Replay", "true")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(rec.ResponseBody)
}

// requestHash binds a key to a specific method, path and body, which is what
// lets a reused key with a different payload be detected.
func requestHash(method, path string, body []byte) []byte {
	h := sha256.New()
	h.Write([]byte(method))
	h.Write([]byte{0})
	h.Write([]byte(path))
	h.Write([]byte{0})
	h.Write(body)
	return h.Sum(nil)
}

// recorder buffers a handler's output so it can be stored for replay before it
// reaches the client. Headers pass straight through to the real writer.
type recorder struct {
	http.ResponseWriter
	code        int
	buf         bytes.Buffer
	wroteHeader bool
}

func (rec *recorder) WriteHeader(code int) {
	if rec.wroteHeader {
		return
	}
	rec.code = code
	rec.wroteHeader = true
}

func (rec *recorder) Write(b []byte) (int, error) {
	if !rec.wroteHeader {
		rec.code = http.StatusOK
		rec.wroteHeader = true
	}
	return rec.buf.Write(b)
}

func (rec *recorder) status() int {
	if !rec.wroteHeader {
		return http.StatusOK
	}
	return rec.code
}

func (rec *recorder) flush(w http.ResponseWriter) {
	w.WriteHeader(rec.status())
	_, _ = w.Write(rec.buf.Bytes())
}
