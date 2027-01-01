package rest

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

type body struct {
	json        []byte
	contentType string
	files       []File
	form        url.Values
	starts      []int64
	raw         bool
	sent        chan struct{} // closed when the transport no longer reads the files
}

func (f File) checkType() error {
	if strings.ContainsAny(f.ContentType, "\r\n") { // they would add headers of their own
		return fmt.Errorf("%s: %q is no content type", f.Name, f.ContentType)
	}
	return nil
}

func newBody(r *Request) (*body, error) {
	b := &body{files: r.Files, raw: r.Raw}
	if v := reflect.ValueOf(r.Body); v.Kind() == reflect.Pointer && v.IsNil() {
		b.json, b.contentType = []byte("{}"), "application/json" // details omitted
	} else if r.Body != nil {
		data, err := json.Marshal(r.Body)
		if err != nil {
			return nil, err
		}
		b.json, b.contentType = data, "application/json"
	}
	if r.Form {
		if err := b.toForm(); err != nil {
			return nil, err
		}
	}
	for _, f := range r.Files {
		if err := f.checkType(); err != nil {
			return nil, err
		}
		start := int64(-1)
		if s, ok := f.Reader.(io.Seeker); ok {
			start, _ = s.Seek(0, io.SeekCurrent)
		}
		b.starts = append(b.starts, start)
	}
	return b, nil
}

func (b *body) toForm() error {
	var fields map[string]Raw
	if err := json.Unmarshal(b.json, &fields); err != nil {
		return err
	}
	b.form = url.Values{}
	for k, v := range fields {
		text := string(v)
		if v.Kind() == '"' {
			if err := json.Unmarshal(v, &text); err != nil {
				return err
			}
		}
		b.form.Set(k, text)
	}
	return nil
}

func (b *body) attach(req *http.Request) {
	if len(b.files) == 0 && b.form == nil {
		if b.json != nil {
			req.Header.Set("Content-Type", b.contentType)
			req.Body = io.NopCloser(bytes.NewReader(b.json))
			req.ContentLength = int64(len(b.json))
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b.json)), nil }
		}
		return
	}
	if b.raw {
		b.file(req)
		return
	}
	b.multipart(req)
}

type upload struct {
	io.Reader
	done func()
}

func (u upload) Close() error {
	u.done()
	return nil
}

func (b *body) stream(r io.Reader) io.ReadCloser {
	sent := make(chan struct{})
	b.sent = sent
	return upload{r, sync.OnceFunc(func() { close(sent) })}
}

func (b *body) rewind(ctx context.Context) bool {
	if len(b.files) == 0 {
		return true
	}
	if slices.Contains(b.starts, -1) {
		return false
	}
	select {
	case <-b.sent: // the server answered early: the transport may still be sending
	case <-ctx.Done():
		return false
	case <-time.After(5 * time.Second): // a transport that never closes the body
		return false
	}
	for i, f := range b.files {
		if _, err := f.Reader.(io.Seeker).Seek(b.starts[i], io.SeekStart); err != nil {
			return false
		}
	}
	return true
}
