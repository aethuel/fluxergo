package rest

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
)

// What does not go through the proxy: it waits for the limits itself, and the rest only concerns the single connection.
var notForwarded = map[string]bool{"Connection": true, "Keep-Alive": true, "Transfer-Encoding": true, "Upgrade": true, "Te": true, "Trailer": true,
	"Proxy-Authorization": true, "Proxy-Authenticate": true, "Host": true, "Accept-Encoding": true, "Content-Length": true}

const replayable = 1 << 20 // larger bodies go straight through

// Proxy passes requests on to the API, so that several programs of one bot share the rate limits. They set Options.API to its address.
// They send their token along, so only let your own programs reach it.
func Proxy(c *Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, in *http.Request) {
		_, path, ok := strings.Cut(in.URL.EscapedPath(), "/v1/")
		if !ok {
			refuse(w, http.StatusNotFound, "NOT_FOUND", "the proxy only knows paths with /v1/", 0)
			return
		}
		path = "/" + path
		if in.URL.RawQuery != "" {
			path += "?" + in.URL.RawQuery
		}
		if _, err := c.Endpoints(in.Context()); err != nil {
			refuse(w, http.StatusBadGateway, "BAD_GATEWAY", "the instance cannot be reached", 0)
			return
		}
		op, major := find(in.Method, path)
		x := &exchange{client: c, op: op, path: path, major: major}
		again, err := x.forward(in)
		if err != nil {
			refuse(w, http.StatusBadRequest, "BAD_REQUEST", "the request could not be read", 0)
			return
		}
		res, err := x.run(in.Context(), in.Method != http.MethodPost, func(context.Context) bool { return again })
		if err != nil {
			failed(w, err)
			return
		}
		defer func() { _ = res.Body.Close() }()
		reply(w, res.StatusCode, res.Header, res.Body)
	})
}

// forward prepares the request and reports whether it can be sent again.
func (x *exchange) forward(in *http.Request) (again bool, err error) {
	body, size := io.Reader(in.Body), in.ContentLength
	if again = size >= 0 && size <= replayable; again {
		data, err := io.ReadAll(in.Body)
		if err != nil {
			return false, err
		}
		body = nil
		if size > 0 {
			body = bytes.NewReader(data)
		}
	}
	x.prepare = func(req *http.Request) {
		for name, values := range in.Header {
			if !notForwarded[name] {
				req.Header[name] = values
			}
		}
		if body == nil {
			return
		}
		if data, ok := body.(*bytes.Reader); ok {
			_, _ = data.Seek(0, io.SeekStart)
		}
		req.Body, req.ContentLength = io.NopCloser(body), size
	}
	return again, nil
}

func reply(w http.ResponseWriter, status int, header http.Header, body io.Reader) {
	for name, values := range header {
		if !notForwarded[name] && !strings.HasPrefix(name, "X-Ratelimit-") {
			w.Header()[name] = values
		}
	}
	w.WriteHeader(status)
	_, _ = io.Copy(w, body)
}

func failed(w http.ResponseWriter, err error) {
	if e, ok := errors.AsType[*Error](err); ok {
		reply(w, e.Status, e.header, bytes.NewReader(e.body))
		return
	}
	if e, ok := errors.AsType[*RateLimitError](err); ok {
		refuse(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many requests", e.RetryAfter.Seconds())
		return
	}
	if errors.Is(err, ErrTimeout) {
		refuse(w, http.StatusGatewayTimeout, "GATEWAY_TIMEOUT", "no answer from the instance", 0)
		return
	}
	refuse(w, http.StatusBadGateway, "BAD_GATEWAY", "the instance cannot be reached", 0)
}

func refuse(w http.ResponseWriter, status int, code, message string, retryAfter float64) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, struct {
		Code       string  `json:"code"`
		Message    string  `json:"message"`
		RetryAfter float64 `json:"retry_after,omitzero"`
	}{code, message, retryAfter})
}
