package rest

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Error is an error response of the API.
type Error struct {
	Status     int           `json:"-"`
	Code       string        `json:"code"`
	Message    string        `json:"message"`
	Fields     []FieldError  `json:"errors"`
	Global     bool          `json:"global"`
	RetryAfter time.Duration `json:"-"` // how long to wait before trying again, if the server says so
	Method     string        `json:"-"`
	Route      string        `json:"-"` // with placeholders, e.g. /channels/{channel_id}
	// Extra holds further details of some errors, e.g. "ticket" for
	// IP_AUTHORIZATION_REQUIRED.
	Extra map[string]Raw `json:",embed"`

	body   []byte
	header http.Header
}

// FieldError tells which field of a request is invalid.
type FieldError struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	var s strings.Builder
	fmt.Fprintf(&s, "fluxer: HTTP %d %s: %s", e.Status, e.Code, e.Message)
	for _, f := range e.Fields {
		fmt.Fprintf(&s, " [%s: %s]", f.Path, f.Message)
	}
	return s.String()
}

// IsCode reports whether err is an answer of the API with one of these codes, for example CodeUnknownMessage.
func IsCode(err error, codes ...string) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && slices.Contains(codes, e.Code)
}

// IsNotFound reports whether something does not exist, for example because it has been deleted.
func IsNotFound(err error) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Status == http.StatusNotFound
}

// IsForbidden reports whether a permission is missing.
func IsForbidden(err error) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Status == http.StatusForbidden
}

func readError(res *http.Response) *Error {
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	e := &Error{}
	// If the body is not JSON (proxy error page), the status is enough.
	_ = json.Unmarshal(data, e)
	e.Status, e.body, e.header = res.StatusCode, data, res.Header
	if text, ok := e.Extra["error"]; ok && e.Message == "" { // outside the API
		_ = json.Unmarshal(text, &e.Message)
	}
	var b struct {
		RetryAfter float64 `json:"retry_after"`
	}
	_ = json.Unmarshal(data, &b)
	if b.RetryAfter == 0 {
		b.RetryAfter, _ = strconv.ParseFloat(res.Header.Get("Retry-After"), 64)
	}
	e.RetryAfter = time.Duration(b.RetryAfter * float64(time.Second))
	if res.StatusCode == http.StatusTooManyRequests {
		e.RetryAfter = max(e.RetryAfter, 50*time.Millisecond)
		e.Global = e.Global || res.Header.Get("X-RateLimit-Scope") == "global"
	}
	return e
}
