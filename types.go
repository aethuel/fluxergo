package fluxer

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Basic types from package rest, so that bots need only one import.
type (
	// Snowflake is a Fluxer ID. Its Time says when it was made.
	Snowflake = rest.Snowflake
	// Permissions is a bit field of PermissionFlagsBits.
	Permissions = rest.Permissions
	// APIError is an error response of the API.
	APIError = rest.Error
	// RateLimitError is returned instead of waiting for a rate limit.
	RateLimitError = rest.RateLimitError
	// RawJSON is data that has not been decoded yet.
	RawJSON = rest.Raw
)

// SnowflakeAt is the smallest ID something could have got at this time, for example for FetchMessagesOptions.After.
func SnowflakeAt(t time.Time) Snowflake { return rest.SnowflakeAt(t) }

// oneOf picks one of a list. The server only has the whole list for some things, so it cannot say itself that one is missing.
func oneOf[T any](all Collection[T], id Snowflake, err error, code, name string) (T, error) {
	if err == nil && !all.Has(id) {
		err = &APIError{Status: http.StatusNotFound, Code: code, Message: name + " wasn't found."}
	}
	return all.Get(id), err
}

// IsCode reports whether err is an answer of the API with one of these codes, for example rest.CodeUnknownMessage.
func IsCode(err error, codes ...string) bool { return rest.IsCode(err, codes...) }

// IsNotFound reports whether something does not exist, for example because it has been deleted.
func IsNotFound(err error) bool { return rest.IsNotFound(err) }

// IsForbidden reports whether a permission is missing.
func IsForbidden(err error) bool { return rest.IsForbidden(err) }

// FetchOptions change how something is fetched, as in discord.js.
type FetchOptions struct {
	// Force asks the server even if the client already knows it.
	Force bool
	// Cache: new(false) does not keep the answer in memory.
	Cache *bool
}

func (o FetchOptions) keeps() bool { return o.Cache == nil || *o.Cache }

func first[T any](opts []T) (o T) {
	if len(opts) > 0 {
		o = opts[0]
	}
	return o
}

// Happens when an object was built by hand instead of coming from the client.
var errNoClient = errors.New("fluxer: object does not come from a client")

type binder interface{ bind(*Client) }

// because adds the optional reason for the audit log.
func because(ctx context.Context, reason ...string) context.Context {
	if r := first(reason); r != "" {
		return rest.WithReason(ctx, r)
	}
	return ctx
}

func (c *Client) request(ctx context.Context, r *rest.Request) error {
	if c == nil {
		return errNoClient
	}
	return c.REST.Do(ctx, r)
}

func texts(args []Snowflake) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = string(a)
	}
	return out
}

// run performs an operation without an answer. args fill the placeholders of its route.
func (c *Client) run(ctx context.Context, op *rest.Operation, body any, args ...Snowflake) error {
	return c.request(ctx, &rest.Request{Op: op, Args: texts(args), Body: body})
}

// call performs an operation and reads the answer into one of our own types.
func (c *Client) call[T any](ctx context.Context, op *rest.Operation, body any, args ...Snowflake) (*T, error) {
	return c.ask[T](ctx, &rest.Request{Op: op, Args: texts(args), Body: body})
}

func (c *Client) ask[T any](ctx context.Context, r *rest.Request) (*T, error) {
	v := new(T)
	r.Out = v
	if err := c.request(ctx, r); err != nil {
		return nil, err
	}
	if b, ok := any(v).(binder); ok {
		b.bind(c)
	}
	return v, nil
}

// list is like call for operations that return several.
func (c *Client) list[T any](ctx context.Context, op *rest.Operation, query url.Values, args ...Snowflake) (Collection[*T], error) {
	var out Collection[*T]
	if err := c.request(ctx, &rest.Request{Op: op, Args: texts(args), Query: query, Out: &out}); err != nil {
		return nil, err
	}
	for _, v := range out {
		if b, ok := any(v).(binder); ok {
			b.bind(c)
		}
	}
	return out, nil
}

// params builds a query, empty values are left out.
func params(pairs ...string) url.Values {
	out := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out.Set(pairs[i], pairs[i+1])
		}
	}
	return out
}

func amount(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// edit is the body of a change. Only what is set gets sent, and what is set to nothing removes the old value.
type edit struct{ options any }

var nothingIsNull = jsonv2.WithMarshalers(jsonv2.JoinMarshalers(emptyAsNull[string](), emptyAsNull[Snowflake](), emptyAsNull[time.Time]()))

func emptyAsNull[T comparable]() *jsonv2.Marshalers {
	return jsonv2.MarshalToFunc(func(e *jsontext.Encoder, v T) error {
		if v != *new(T) {
			return errors.ErrUnsupported
		}
		return e.WriteToken(jsontext.Null)
	})
}

func (x edit) MarshalJSONTo(e *jsontext.Encoder) error {
	return jsonv2.MarshalEncode(e, x.options, nothingIsNull)
}

// timeOrNull: the encoder would take a pointer to a zero time for nothing at all.
func timeOrNull(t *time.Time) (n rest.Nullable[time.Time]) {
	switch {
	case t == nil:
		return n
	case t.IsZero():
		return rest.Null[time.Time]()
	}
	return rest.Set(t.UTC().Truncate(time.Millisecond))
}

// Download writes a file of the instance to w, for example Attachment.URL to a file on disk. The login only goes to
// the instance itself, and an address that has expired is renewed.
func (c *Client) Download(ctx context.Context, address string, w io.Writer) error {
	file, err := c.REST.Download(ctx, address)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	_, err = io.Copy(w, file)
	return err
}

func compareIDs(a, b Snowflake) int {
	switch {
	case len(a) != len(b):
		return len(a) - len(b)
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func decimal(p Permissions) rest.Scalar { return rest.Scalar(strconv.FormatUint(uint64(p), 10)) }
