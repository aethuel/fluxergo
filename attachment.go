package fluxer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Attachment is a file of a received message. To save it, see Client.Download; to send one, use an AttachmentBuilder.
type Attachment struct {
	ID          Snowflake                   `json:"id"`
	Name        string                      `json:"filename"`
	Title       string                      `json:"title,omitzero"`       // shown instead of the name
	Description string                      `json:"description,omitzero"` // for people who cannot see the file
	ContentType string                      `json:"content_type,omitzero"`
	Size        int                         `json:"size"` // bytes
	URL         string                      `json:"url,omitzero"`
	ProxyURL    string                      `json:"proxy_url,omitzero"` // the same through the media server
	Width       int                         `json:"width,omitzero"`
	Height      int                         `json:"height,omitzero"`
	Duration    int                         `json:"duration,omitzero"` // seconds, of sound and videos
	Waveform    string                      `json:"waveform,omitzero"` // of a voice message: how loud it is over time, as Base64
	Flags       rest.MessageAttachmentFlags `json:"flags,omitzero"`

	// What only Fluxer has.
	NSFW        bool      `json:"nsfw,omitzero"`
	Placeholder string    `json:"placeholder,omitzero"` // a tiny preview
	ContentHash string    `json:"content_hash,omitzero"`
	Expired     bool      `json:"expired,omitzero"` // the instance has deleted it
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
}

func (a *Attachment) key() Snowflake { return a.ID }

// Spoiler reports whether the file is hidden until someone clicks on it.
func (a *Attachment) Spoiler() bool { return a.Flags&rest.MessageAttachmentFlagIsSpoiler != 0 }

// AttachmentBuilder is a file to send, for MessageOptions.Files. The fields can also be filled directly, and the same one can
// be sent several times.
type AttachmentBuilder struct {
	Filename    string // the server turns spaces into _
	Title       string // shown instead of the name
	Description string // for people who cannot see the file
	Spoiler     bool   // hidden until someone clicks on it

	// Both only for voice messages: one audio file alone, with MessageFlags.IsVoiceMessage.
	Duration time.Duration
	Waveform []byte // how loud it is over time, up to 256 steps from 0 to 255

	source string
	data   func() (io.Reader, error)
}

// AttachmentData are details of a file to send. All of them are optional.
type AttachmentData struct {
	Filename    string
	Title       string
	Description string
	Spoiler     bool
	Duration    time.Duration
	Waveform    []byte
}

// NewAttachmentBuilder takes a path, an address with http:// or https://, or the content itself, which then needs a Filename.
// The file is only opened when the message is sent, and not loaded into memory.
func NewAttachmentBuilder[F string | []byte](file F, data ...AttachmentData) *AttachmentBuilder {
	d := first(data)
	a := &AttachmentBuilder{d.Filename, d.Title, d.Description, d.Spoiler, d.Duration, d.Waveform, "", nil}
	content, ok := any(file).([]byte)
	if ok {
		a.SetFileData(bytes.NewReader(content))
	} else {
		a.source = any(file).(string)
	}
	if a.Filename == "" {
		a.Filename = nameOf(a.source)
	}
	return a
}

func nameOf(source string) string {
	if source != "" && !isWeb(source) {
		return filepath.Base(source)
	}
	if u, err := url.Parse(source); err == nil && strings.Trim(u.Path, "/") != "" {
		return path.Base(u.Path)
	}
	return "file"
}

func isWeb(file string) bool {
	return strings.HasPrefix(file, "https://") || strings.HasPrefix(file, "http://")
}

// SetFileData takes the content from r instead of the disk, then NewAttachmentBuilder only states the name:
// NewAttachmentBuilder("notes.txt").SetFileData(strings.NewReader("Hello")).
func (a *AttachmentBuilder) SetFileData(r io.Reader) *AttachmentBuilder {
	var sent atomic.Bool
	a.data = func() (io.Reader, error) {
		if sent.Swap(true) { // it would be an empty file
			return nil, fmt.Errorf("fluxer: %s can only be sent once, because its reader cannot start again", a.Filename)
		}
		return r, nil
	}
	switch r := r.(type) {
	case *bytes.Buffer:
		a.data = func() (io.Reader, error) { return bytes.NewReader(r.Bytes()), nil }
	case interface {
		io.ReaderAt
		io.Seeker
	}:
		start, err1 := r.Seek(0, io.SeekCurrent)
		end, err2 := r.Seek(0, io.SeekEnd)
		if _, err := r.Seek(start, io.SeekStart); err1 == nil && err2 == nil && err == nil {
			a.data = func() (io.Reader, error) { return io.NewSectionReader(r, start, end-start), nil }
		}
	}
	return a
}

// SetFilename sets the file name. For "attachment://…" in embeds it may only contain letters, digits and . _ -
func (a *AttachmentBuilder) SetFilename(name string) *AttachmentBuilder {
	a.Filename = name
	return a
}

// SetTitle sets what is shown instead of the name.
func (a *AttachmentBuilder) SetTitle(title string) *AttachmentBuilder {
	a.Title = title
	return a
}

// SetDescription describes the file for people who cannot see it.
func (a *AttachmentBuilder) SetDescription(text string) *AttachmentBuilder {
	a.Description = text
	return a
}

// SetSpoiler hides the file until someone clicks on it.
func (a *AttachmentBuilder) SetSpoiler(spoiler bool) *AttachmentBuilder {
	a.Spoiler = spoiler
	return a
}

// SetDuration sets the length of a voice message.
func (a *AttachmentBuilder) SetDuration(d time.Duration) *AttachmentBuilder {
	a.Duration = d
	return a
}

// SetWaveform sets how loud a voice message is over time, up to 256 steps from 0 to 255.
func (a *AttachmentBuilder) SetWaveform(steps []byte) *AttachmentBuilder {
	a.Waveform = steps
	return a
}

type fileInfo struct {
	ID          int                         `json:"id"`
	Filename    string                      `json:"filename"`
	Title       string                      `json:"title,omitzero"`
	Description string                      `json:"description,omitzero"`
	Flags       rest.MessageAttachmentFlags `json:"flags,omitzero"`
	Duration    int                         `json:"duration,omitzero"` // seconds
	Waveform    []byte                      `json:"waveform,omitzero"`

	// If it is there already, see Client.ahead.
	UploadFilename string `json:"upload_filename,omitzero"`
	FileSize       int64  `json:"file_size,omitzero"`
	ContentType    string `json:"content_type,omitzero"`
}

type keptFile struct {
	ID Snowflake `json:"id"`
}

// The server expects a list of the files in the JSON, when editing also of the old ones that stay.
func fileList(files []*AttachmentBuilder, kept []*Attachment, early []uploaded) []any {
	list := make([]any, 0, len(files)+len(kept))
	for _, a := range kept {
		list = append(list, keptFile{a.ID})
	}
	for i, a := range files {
		f := fileInfo{ID: i, Filename: a.Filename, Title: a.Title, Description: a.Description, Waveform: a.Waveform}
		if a.Spoiler {
			f.Flags = rest.MessageAttachmentFlagIsSpoiler
		}
		if a.Duration > 0 {
			f.Duration = max(1, int(math.Round(a.Duration.Seconds())))
		}
		if early != nil {
			u := early[i]
			f.Filename, f.UploadFilename, f.FileSize, f.ContentType = u.Filename, u.UploadFilename, u.FileSize, u.ContentType
		}
		list = append(list, f)
	}
	return list
}

type uploaded = rest.PresignedAttachmentUploadResponseItem

// ahead uploads the files before the message if one of them is large. It returns nil if they go along with the message.
func (c *Client) ahead(ctx context.Context, channel Snowflake, files []rest.File) ([]uploaded, error) {
	if c == nil || !c.REST.UploadsAhead() {
		return nil, nil
	}
	large := false
	for _, f := range files {
		n, ok := f.Size()
		if !ok {
			return nil, nil
		}
		large = large || n > rest.LargeFile
	}
	if !large {
		return nil, nil
	}
	list, err := c.REST.UploadAttachments(ctx, channel, files...)
	if IsCode(err, rest.CodeFeatureTemporarilyDisabled) { // just turned off
		return nil, nil
	}
	return list, err
}

// openFiles opens the files of a message, done closes them after sending.
func openFiles(ctx context.Context, c *Client, list []*AttachmentBuilder) (files []rest.File, done func(), err error) {
	var opened []io.Closer
	done = func() {
		for _, c := range opened {
			_ = c.Close()
		}
	}
	for _, a := range list {
		r, closer, err := a.open(ctx, c)
		if err != nil {
			done()
			return nil, nil, err
		}
		if closer != nil {
			opened = append(opened, closer)
		}
		files = append(files, rest.File{Name: a.Filename, Reader: r})
	}
	return files, done, nil
}

func (a *AttachmentBuilder) open(ctx context.Context, c *Client) (io.Reader, io.Closer, error) {
	switch {
	case a == nil:
		return nil, nil, errors.New("fluxer: a file is nil")
	case a.data != nil:
		r, err := a.data()
		return r, nil, err
	case isWeb(a.source):
		if c == nil {
			return nil, nil, errNoClient
		}
		start := func() (io.ReadCloser, error) { return c.REST.Download(ctx, a.source) }
		body, err := start()
		if err != nil {
			address, _, _ := strings.Cut(a.source, "?") // it may contain a secret
			return nil, nil, fmt.Errorf("fluxer: download %s: %w", address, err)
		}
		d := &download{ReadCloser: body, start: start}
		return d, d, nil
	case a.source != "":
		f, err := os.Open(a.source)
		if err != nil {
			return nil, nil, fmt.Errorf("fluxer: %w", err)
		}
		if info, err := f.Stat(); err == nil && info.IsDir() {
			_ = f.Close()
			return nil, nil, fmt.Errorf("fluxer: %s is a folder", a.source)
		}
		return f, f, nil
	}
	return nil, nil, errors.New("fluxer: an attachment needs a path or SetFile")
}

// download can start again if the message has to be sent once more.
type download struct {
	io.ReadCloser
	start func() (io.ReadCloser, error)
	read  bool
}

func (d *download) Read(p []byte) (int, error) {
	d.read = true
	return d.ReadCloser.Read(p)
}

func (d *download) Seek(offset int64, whence int) (int64, error) {
	if offset != 0 || whence == io.SeekEnd {
		return 0, errors.New("fluxer: a download has no known size")
	}
	if whence == io.SeekStart && d.read {
		_ = d.Close()
		body, err := d.start()
		if err != nil {
			return 0, err
		}
		d.ReadCloser, d.read = body, false
	}
	return 0, nil
}
