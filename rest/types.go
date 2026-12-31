package rest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// Raw is JSON whose shape the API does not define.
type Raw = jsontext.Value

// Snowflake is a Fluxer ID. The API transmits it as a string.
type Snowflake string

// UnmarshalJSONFrom also accepts IDs that arrive as numbers.
func (s *Snowflake) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	v, err := scalar(d)
	*s = Snowflake(v)
	return err
}

// Valid tells whether this can be an ID: only digits and nothing else. Whether it exists only Fluxer knows.
func (s Snowflake) Valid() bool {
	return s != "" && strings.Trim(string(s), "0123456789") == ""
}

// 2015-01-01 in milliseconds
const fluxerEpoch = 1420070400000

// SnowflakeAt is the smallest ID something could have got at this time, to ask for everything before or after it.
func SnowflakeAt(t time.Time) Snowflake {
	return Snowflake(strconv.FormatInt(max(t.UnixMilli()-fluxerEpoch, 0)<<22, 10))
}

// Time is when the ID was created.
func (s Snowflake) Time() time.Time {
	n, err := strconv.ParseUint(string(s), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(int64(n>>22) + fluxerEpoch)
}

// Int64 is a number the API transmits as a string.
type Int64 int64

// MarshalJSONTo writes the number as a string.
func (i Int64) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteToken(jsontext.String(strconv.FormatInt(int64(i), 10)))
}

// UnmarshalJSONFrom reads a string or number.
func (i *Int64) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	v, err := scalar(d)
	if err != nil || v == "" {
		return err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	*i = Int64(n)
	return err
}

// Permissions is a bit field the API transmits as a string.
type Permissions uint64

// Has reports whether all bits of q are set. Administrators may do anything.
func (p Permissions) Has(q Permissions) bool {
	return p&q == q || p&PermissionAdministrator != 0
}

// MarshalJSONTo writes the bit field as a string.
func (p Permissions) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteToken(jsontext.String(strconv.FormatUint(uint64(p), 10)))
}

// UnmarshalJSONFrom reads a string or number.
func (p *Permissions) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	v, err := scalar(d)
	if err != nil || v == "" {
		return err
	}
	n, err := strconv.ParseUint(v, 10, 64)
	*p = Permissions(n)
	return err
}

// Scalar is a text the API may also send as a number.
type Scalar string

// UnmarshalJSONFrom reads a string or number.
func (s *Scalar) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	v, err := scalar(d)
	*s = Scalar(v)
	return err
}

// Reads a string or number as text; null yields "".
func scalar(d *jsontext.Decoder) (string, error) {
	t, err := d.ReadToken()
	if err != nil {
		return "", err
	}
	switch t.Kind() {
	case '"', '0':
		return t.String(), nil
	case 'n':
		return "", nil
	}
	return "", errors.New("want string or number, got " + t.Kind().String())
}

// Nullable is a request field that can be missing, null or set.
// The zero value omits the field.
type Nullable[T any] struct {
	value T
	state uint8
}

const (
	stateNull = 1
	stateSet  = 2
)

// Set returns a field with a value.
func Set[T any](v T) Nullable[T] { return Nullable[T]{v, stateSet} }

// Null returns a field that clears the value on the server.
func Null[T any]() Nullable[T] { return Nullable[T]{state: stateNull} }

// Get returns the value and whether it is set.
func (n Nullable[T]) Get() (T, bool) { return n.value, n.state == stateSet }

// IsZero reports whether the field is omitted.
func (n Nullable[T]) IsZero() bool { return n.state == 0 }

// MarshalJSONTo writes the value or null.
func (n Nullable[T]) MarshalJSONTo(e *jsontext.Encoder) error {
	if n.state != stateSet {
		return e.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(e, &n.value)
}

// UnmarshalJSONFrom reads the value or null.
func (n *Nullable[T]) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	if d.PeekKind() == 'n' {
		*n = Null[T]()
		return d.SkipValue()
	}
	n.state = stateSet
	return json.UnmarshalDecode(d, &n.value)
}

// File is a file to upload. It is streamed, not loaded into memory. If Reader
// is also an io.Seeker, the request can be retried.
type File struct {
	Name        string
	ContentType string // empty: application/octet-stream
	Reader      io.Reader
}

// SpecFill sets the value; only for the schema tests.
func (n *Nullable[T]) SpecFill(v T) { *n = Set(v) }
