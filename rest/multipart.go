package rest

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

var quote = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "")

// Files are only read while sending, so memory use does not depend on their size.
func (b *body) multipart(req *http.Request) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	var parts []io.Reader
	size := int64(0) // -1 as soon as one size is unknown
	flush := func() {
		if buf.Len() > 0 {
			chunk := bytes.Clone(buf.Bytes())
			parts = append(parts, bytes.NewReader(chunk))
			buf.Reset()
			if size >= 0 {
				size += int64(len(chunk))
			}
		}
	}
	// Write errors are impossible here: the target is a bytes.Buffer.
	for k, vs := range b.form {
		for _, v := range vs {
			_ = w.WriteField(k, v)
		}
	}
	if b.form == nil && b.json != nil {
		h := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="payload_json"`}, "Content-Type": {"application/json"}}
		p, _ := w.CreatePart(h)
		_, _ = p.Write(b.json)
	}
	for i, f := range b.files {
		ct := f.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		_, _ = w.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {fmt.Sprintf(`form-data; name="files[%d]"; filename="%s"`, i, quote.Replace(f.Name))},
			"Content-Type":        {ct},
		})
		flush()
		parts = append(parts, f.Reader)
		if n := remaining(f.Reader); n >= 0 && size >= 0 {
			size += n
		} else {
			size = -1
		}
	}
	_ = w.Close()
	flush()
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Body = io.NopCloser(io.MultiReader(parts...))
	req.ContentLength = size
}

// -1: unknown length.
func remaining(r io.Reader) int64 {
	s, ok := r.(io.Seeker)
	if !ok {
		return -1
	}
	cur, err1 := s.Seek(0, io.SeekCurrent)
	end, err2 := s.Seek(0, io.SeekEnd)
	if _, err := s.Seek(cur, io.SeekStart); err != nil || err1 != nil || err2 != nil {
		return -1
	}
	return end - cur
}

func (b *body) file(req *http.Request) {
	f := b.files[0]
	req.Body, req.ContentLength = io.NopCloser(f.Reader), remaining(f.Reader)
	if f.ContentType != "" {
		req.Header.Set("Content-Type", f.ContentType)
	}
	if f.Name != "" {
		req.Header.Set("X-Filename", url.PathEscape(f.Name))
	}
}
