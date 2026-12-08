package aip

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
)

// Pagination defaults: AIP-158 requires a server-side cap and a sane default.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Page is the parsed page_size/page_token pair.
type Page struct {
	Size  int
	After string // last resource id of the previous page ("" for the first page)
}

// ParsePage reads and validates page_size and page_token from the request. An
// out-of-range page_size is clamped rather than rejected; a malformed token is
// an error, because silently restarting pagination would corrupt a client's
// view of the data.
func ParsePage(r *http.Request) (Page, error) {
	p := Page{Size: DefaultPageSize}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return Page{}, New(CodeInvalidArgument, "INVALID_FIELD_VALUE", "page_size", raw)
		}
		switch {
		case n == 0:
			p.Size = DefaultPageSize
		case n > MaxPageSize:
			p.Size = MaxPageSize
		default:
			p.Size = n
		}
	}
	after, err := DecodeToken(r.URL.Query().Get("page_token"))
	if err != nil {
		return Page{}, err
	}
	p.After = after
	return p, nil
}

type pageToken struct {
	After string `json:"after"`
}

// EncodeToken renders an opaque page token that resumes after the given id.
func EncodeToken(after string) string {
	raw, err := json.Marshal(pageToken{After: after})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeToken resolves an opaque page token to the id it resumes after.
func DecodeToken(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", New(CodeInvalidArgument, "INVALID_PAGE_TOKEN", "not base64url")
	}
	var p pageToken
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", New(CodeInvalidArgument, "INVALID_PAGE_TOKEN", "not a page token")
	}
	return p.After, nil
}

// NextToken returns a token for the next page, or "" when the page was the
// last one. Callers fetch size+1 rows to detect the end.
func NextToken(rows []string, size int) string {
	if len(rows) <= size {
		return ""
	}
	return EncodeToken(rows[size-1])
}
