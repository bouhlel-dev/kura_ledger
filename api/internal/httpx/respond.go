// Package httpx is Kura's HTTP surface: a resource-oriented REST API that
// follows Google's API Improvement Proposals (AIP).
//
// Resources live under /v1, use standard methods (GET/POST) and expose custom
// methods as :verb suffixes (AIP-136), for example POST /v1/accounts/{account}:deposit.
// Every error is rendered as a google.rpc.Status with an ErrorInfo reason, a
// LocalizedMessage and a RequestInfo, so clients can branch on the reason and
// quote the request id.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/store"
)

// minorUnits is an amount expressed in a currency's smallest unit. It travels
// as a JSON string so 64-bit values survive JavaScript's 53-bit number range.
type minorUnits int64

func (m minorUnits) MarshalJSON() ([]byte, error) {
	return json.Marshal(strconv.FormatInt(int64(m), 10))
}

func (m *minorUnits) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" {
		return errors.New("minorUnits is required")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return errors.New("minorUnits must be an integer")
	}
	*m = minorUnits(n)
	return nil
}

// repoKey carries the transaction mutations must write through.
type repoKey struct{}

func withRepo(ctx context.Context, q store.Repo) context.Context {
	return context.WithValue(ctx, repoKey{}, q)
}

// repo returns the request's transactional repository when the idempotency
// middleware opened one, or the pool-backed store for plain reads.
func (s *Server) repo(r *http.Request) store.Repo {
	if q, ok := r.Context().Value(repoKey{}).(store.Repo); ok {
		return q
	}
	return s.store
}

// writeJSON marshals v, applies any read_mask, then writes it with status.
func (s *Server) writeJSON(w http.ResponseWriter, r *http.Request, status int, v any, mask []string) {
	body, err := json.Marshal(v)
	if err != nil {
		s.fail(w, r, aip.New(aip.CodeInternal, "INTERNAL", aip.RequestIDFrom(r.Context())).WithCause(err))
		return
	}
	if len(mask) > 0 {
		if filtered, fErr := aip.ApplyReadMask(body, mask); fErr == nil {
			body = filtered
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// fail renders err through the AIP status model, logging server faults so the
// request id in the response can be traced back to a stack.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	e := aip.AsError(err)
	if e.Code == aip.CodeInternal {
		s.log.Error("request failed",
			"error", err,
			"request_id", aip.RequestIDFrom(r.Context()),
			"method", r.Method,
			"path", r.URL.Path)
	}
	aip.WriteError(w, r, err)
}

// decodeJSON reads a strict JSON body; unknown fields are rejected (AIP-133).
func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return aip.Newf(aip.CodeInvalidArgument, "INVALID_ARGUMENT", "invalid JSON body: %v", err)
	}
	return nil
}

// decodeJSONOpt is decodeJSON but tolerates an absent body, which custom
// methods such as :freeze may be called without.
func decodeJSONOpt(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return aip.Newf(aip.CodeInvalidArgument, "INVALID_ARGUMENT", "invalid JSON body: %v", err)
	}
	return nil
}

// readMask returns the requested field mask (AIP-157).
func readMask(r *http.Request) []string {
	raw := r.URL.Query().Get("read_mask")
	if raw == "" {
		raw = r.URL.Query().Get("readMask")
	}
	return aip.ParseReadMask(raw)
}

// splitVerb separates an AIP-136 custom method suffix from a resource id, e.g.
// "acct-1:deposit" -> ("acct-1", "deposit"). Resource ids never contain a colon.
func splitVerb(segment string) (resource, verb string) {
	if i := strings.LastIndexByte(segment, ':'); i > 0 {
		return segment[:i], segment[i+1:]
	}
	return segment, ""
}
