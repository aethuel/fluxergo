package rest

import (
	"net/url"
	"strconv"
	"time"
)

// Path builds a path with a query. Used by the generated code.
type Path struct {
	buf   []byte
	query bool
}

// Lit appends a fixed part.
func (p *Path) Lit(s string) {
	if p.buf == nil {
		p.buf = make([]byte, 0, 128)
	}
	p.buf = append(p.buf, s...)
}

// Arg appends a value and escapes it.
func (p *Path) Arg(s string) {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' { // IDs need no escaping
			s = url.PathEscape(s)
			break
		}
	}
	p.buf = append(p.buf, s...)
}

// Str appends a query parameter if it is not empty.
func (p *Path) Str(name, v string) {
	if v == "" {
		return
	}
	sep := byte('&')
	if !p.query {
		sep, p.query = '?', true
	}
	p.buf = append(p.buf, sep)
	p.buf = append(p.buf, name...)
	p.buf = append(p.buf, '=')
	p.buf = append(p.buf, url.QueryEscape(v)...)
}

// Int appends a number if it is set.
func (p *Path) Int(name string, v *int) {
	if v != nil {
		p.Str(name, strconv.Itoa(*v))
	}
}

// Bool appends a boolean if it is set.
func (p *Path) Bool(name string, v *bool) {
	if v != nil {
		p.Str(name, strconv.FormatBool(*v))
	}
}

// Time appends a point in time if it is set.
func (p *Path) Time(name string, v time.Time) {
	if !v.IsZero() {
		p.Str(name, v.UTC().Format(time.RFC3339Nano))
	}
}

func (p *Path) String() string { return string(p.buf) }
