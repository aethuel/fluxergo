package voice

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/rest"
)

// tunnel leads from an address on this machine to the voice server through the bot's HTTP client,
// because LiveKit's SDK always connects with its own.
type tunnel struct {
	address string
	server  *http.Server
	client  http.Client
	cause   atomic.Pointer[error]
}

// ownHTTPClient returns the client set with WithHTTPClient, nil when it is the default.
func ownHTTPClient(c *fluxer.Client) *http.Client {
	if c.REST.HTTP == rest.New("", rest.Auth{}).HTTP {
		return nil
	}
	return c.REST.HTTP
}

func openTunnel(client *http.Client, endpoint string) (*tunnel, error) {
	target, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	target.Scheme = strings.Replace(target.Scheme, "ws", "http", 1)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	t := &tunnel{client: *client}
	t.client.Timeout = 0      // would end the connection, the SDK limits the attempt itself
	door := "/" + rand.Text() // keeps other programs on this machine out
	t.address = "ws://" + l.Addr().String() + door
	quiet := log.New(io.Discard, "", 0)
	t.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, ErrorLog: quiet, Handler: http.StripPrefix(door, &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(target) },
		Transport: t,
		ErrorLog:  quiet,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if e, ok := errors.AsType[*url.Error](err); ok {
				err = e.Err // without the long address
			}
			if !errors.Is(err, context.Canceled) {
				t.cause.Store(&err)
			}
			w.WriteHeader(http.StatusBadGateway)
		},
	})}
	go func() { _ = t.server.Serve(l) }()
	return t, nil
}

// RoundTrip uses the whole client, so that its cookies and redirect rules count, too.
func (t *tunnel) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.RequestURI = ""
	res, err := t.client.Do(r)
	if err != nil {
		return nil, err
	}
	// Without its CloseWrite the proxy hangs up on both sides, even if the server no longer reacts.
	if conn, ok := res.Body.(io.ReadWriteCloser); ok {
		res.Body = struct{ io.ReadWriteCloser }{conn}
	}
	return res, nil
}

// explain prefers the reason the client gave over the SDK's "bad handshake".
func (t *tunnel) explain(err error) error {
	if cause := t.cause.Load(); cause != nil {
		return *cause
	}
	return err
}

// close lets nobody new in. Open connections end with the room.
func (t *tunnel) close() { _ = t.server.Close() }
