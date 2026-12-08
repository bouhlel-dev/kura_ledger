// Package aip implements the parts of Google's API Improvement Proposals that
// Kura's HTTP surface follows: the google.rpc.Status error model, cursor
// pagination, AIP-160 filter strings and AIP-157 read masks.
package aip

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Code is a google.rpc.Code value.
type Code int32

// The subset of google.rpc.Code that Kura returns.
const (
	CodeOK                 Code = 0
	CodeInvalidArgument    Code = 3
	CodeNotFound           Code = 5
	CodeAlreadyExists      Code = 6
	CodePermissionDenied   Code = 7
	CodeResourceExhausted  Code = 8
	CodeFailedPrecondition Code = 9
	CodeAborted            Code = 10
	CodeOutOfRange         Code = 11
	CodeUnimplemented      Code = 12
	CodeInternal           Code = 13
	CodeUnavailable        Code = 14
	CodeUnauthenticated    Code = 16
)

var codeNames = map[Code]string{
	CodeOK:                 "OK",
	CodeInvalidArgument:    "INVALID_ARGUMENT",
	CodeNotFound:           "NOT_FOUND",
	CodeAlreadyExists:      "ALREADY_EXISTS",
	CodePermissionDenied:   "PERMISSION_DENIED",
	CodeResourceExhausted:  "RESOURCE_EXHAUSTED",
	CodeFailedPrecondition: "FAILED_PRECONDITION",
	CodeAborted:            "ABORTED",
	CodeOutOfRange:         "OUT_OF_RANGE",
	CodeUnimplemented:      "UNIMPLEMENTED",
	CodeInternal:           "INTERNAL",
	CodeUnavailable:        "UNAVAILABLE",
	CodeUnauthenticated:    "UNAUTHENTICATED",
}

var codeHTTP = map[Code]int{
	CodeOK:                 http.StatusOK,
	CodeInvalidArgument:    http.StatusBadRequest,
	CodeNotFound:           http.StatusNotFound,
	CodeAlreadyExists:      http.StatusConflict,
	CodePermissionDenied:   http.StatusForbidden,
	CodeResourceExhausted:  http.StatusTooManyRequests,
	CodeFailedPrecondition: http.StatusBadRequest,
	CodeAborted:            http.StatusConflict,
	CodeOutOfRange:         http.StatusBadRequest,
	CodeUnimplemented:      http.StatusNotImplemented,
	CodeInternal:           http.StatusInternalServerError,
	CodeUnavailable:        http.StatusServiceUnavailable,
	CodeUnauthenticated:    http.StatusUnauthorized,
}

// String returns the canonical gRPC status name, e.g. "INVALID_ARGUMENT".
func (c Code) String() string {
	if n, ok := codeNames[c]; ok {
		return n
	}
	return fmt.Sprintf("Code(%d)", int32(c))
}

// HTTP returns the HTTP status code that carries this gRPC code.
func (c Code) HTTP() int {
	if h, ok := codeHTTP[c]; ok {
		return h
	}
	return http.StatusInternalServerError
}

// Domain is the ErrorInfo domain reported for every Kura error.
const Domain = "kura.payments"

// Error is Kura's application error: it carries everything needed to render a
// google.rpc.Status, before localisation.
type Error struct {
	Code    Code
	Reason  string            // machine-readable ErrorInfo.reason
	Params  []any             // arguments for the localised message template
	Meta    map[string]string // ErrorInfo.metadata
	Message string            // explicit message; overrides the catalogue
	cause   error
}

// New builds an error with a reason from the localisation catalogue.
func New(code Code, reason string, params ...any) *Error {
	return &Error{Code: code, Reason: reason, Params: params}
}

// Newf builds an error with a callers-supplied message (no localisation).
func Newf(code Code, reason, format string, args ...any) *Error {
	return &Error{Code: code, Reason: reason, Message: fmt.Sprintf(format, args...)}
}

// WithCause attaches the underlying error for logs; it never reaches clients.
func (e *Error) WithCause(err error) *Error {
	e.cause = err
	return e
}

// WithMeta adds a key to ErrorInfo.metadata.
func (e *Error) WithMeta(key, value string) *Error {
	if e.Meta == nil {
		e.Meta = make(map[string]string, 2)
	}
	e.Meta[key] = value
	return e
}

// Error implements the error interface.
func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = render(e.Reason, "en", e.Params)
	}
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, msg, e.cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, msg)
}

// Unwrap exposes the cause to errors.Is/As.
func (e *Error) Unwrap() error { return e.cause }

// AsError converts any error into an *Error, defaulting to INTERNAL.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return New(CodeInternal, "INTERNAL").WithCause(err)
}

// RequestInfo mirrors google.rpc.RequestInfo; it carries the request id that
// the client should quote when reporting a problem.
type RequestInfo struct {
	Type      string `json:"@type"`
	RequestID string `json:"requestId"`
}

// ErrorInfo mirrors google.rpc.ErrorInfo.
type ErrorInfo struct {
	Type     string            `json:"@type"`
	Reason   string            `json:"reason"`
	Domain   string            `json:"domain"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// LocalizedMessage mirrors google.rpc.LocalizedMessage.
type LocalizedMessage struct {
	Type    string `json:"@type"`
	Locale  string `json:"locale"`
	Message string `json:"message"`
}

// Status is the JSON projection of google.rpc.Status, wrapped in an "error"
// object the way Google's JSON APIs return it.
type Status struct {
	Code    int32  `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
	Details []any  `json:"details,omitempty"`
}

const (
	typePrefix      = "type.googleapis.com/google.rpc."
	typeErrorInfo   = typePrefix + "ErrorInfo"
	typeRequestInfo = typePrefix + "RequestInfo"
	typeLocalized   = typePrefix + "LocalizedMessage"
)

// Render projects the error for the given locale (en, fr or ja) and request id.
func (e *Error) Render(locale, requestID string) Status {
	msg := e.Message
	if msg == "" {
		msg = render(e.Reason, locale, e.Params)
	}
	meta := e.Meta
	if meta == nil {
		meta = map[string]string{}
	}
	if requestID != "" {
		meta["request_id"] = requestID
	}
	details := []any{
		ErrorInfo{Type: typeErrorInfo, Reason: e.Reason, Domain: Domain, Metadata: meta},
		LocalizedMessage{Type: typeLocalized, Locale: locale, Message: msg},
	}
	if requestID != "" {
		details = append(details, RequestInfo{Type: typeRequestInfo, RequestID: requestID})
	}
	return Status{
		Code:    int32(e.Code),
		Message: msg,
		Status:  e.Code.String(),
		Details: details,
	}
}

// WriteError renders err to w using the request's locale and request id.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := AsError(err)
	locale := ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	status := e.Render(locale, RequestIDFrom(r.Context()))
	body, mErr := json.Marshal(map[string]any{"error": status})
	if mErr != nil {
		http.Error(w, `{"error":{"code":13,"status":"INTERNAL"}}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-Id", RequestIDFrom(r.Context()))
	w.WriteHeader(e.Code.HTTP())
	_, _ = w.Write(body)
}
