package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"sync"
	"time"
)

// LargeFile is from how many bytes on a file should be uploaded before its message, see UploadAttachments.
const LargeFile = 10 << 20

const uploadsAtOnce = 4

// UploadsAhead reports whether the instance takes files before the message they belong to. It is known after the first request.
func (c *Client) UploadsAhead() bool {
	e := c.endpoints.Load()
	return e != nil && e.ahead
}

// Size is how many bytes the file has. ok is false if its Reader does not know that or cannot jump to any place, unlike
// *os.File and *bytes.Reader.
func (f File) Size() (n int64, ok bool) {
	_, n, ok = f.section()
	return n, ok
}

func (f File) section() (r io.ReaderAt, size int64, ok bool) {
	at, ok1 := f.Reader.(io.ReaderAt)
	s, ok2 := f.Reader.(io.Seeker)
	if !ok1 || !ok2 {
		return nil, 0, false
	}
	start, err1 := s.Seek(0, io.SeekCurrent)
	end, err2 := s.Seek(0, io.SeekEnd)
	_, err3 := s.Seek(start, io.SeekStart)
	return io.NewSectionReader(at, start, end-start), end - start, errors.Join(err1, err2, err3) == nil
}

// UploadAttachments uploads files before their message, which then names them in its attachments with the fields of the answer.
// Large ones go in several parts, and only a broken part is repeated. Every file has to know its size, see File.Size.
func (c *Client) UploadAttachments(ctx context.Context, channelID Snowflake, files ...File) (items []PresignedAttachmentUploadResponseItem, err error) {
	plan := &PresignedAttachmentUploadRequest{}
	sources := make([]io.ReaderAt, len(files))
	for i, f := range files {
		if err := f.checkType(); err != nil {
			return nil, fmt.Errorf("fluxer: %w", err)
		}
		r, size, ok := f.section()
		if !ok {
			return nil, errors.New("fluxer: " + f.Name + ": the size of the file is not known")
		}
		typ := f.ContentType
		if typ == "" {
			typ = mime.TypeByExtension(path.Ext(f.Name))
		}
		if typ == "" {
			typ = "application/octet-stream"
		}
		sources[i] = r
		plan.Attachments = append(plan.Attachments, PresignedAttachmentUploadRequestItem{ID: i, Filename: f.Name, FileSize: int(size), ContentType: typ})
	}
	res, err := c.RequestPresignedMessageAttachmentUploads(ctx, channelID, plan)
	if err != nil {
		return nil, err
	}
	if len(res.Attachments) != len(files) {
		return nil, errors.New("fluxer: the server did not plan every upload")
	}
	var parts []CompleteMultipartAttachmentUploadItem
	for _, a := range res.Attachments {
		if a.UploadMode == PresignedAttachmentUploadResponseItemUploadModeMultipart {
			parts = append(parts, CompleteMultipartAttachmentUploadItem{UploadFilename: a.UploadFilename, UploadID: a.UploadID})
		}
	}
	defer func() {
		if err != nil && len(parts) > 0 { // otherwise the instance would keep the parts for a while
			tidy, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer stop()
			_ = c.AbortMultipartMessageAttachmentUploads(tidy, channelID, &AbortMultipartAttachmentUploadRequest{Uploads: parts})
		}
	}()
	if err := c.uploadAll(ctx, res.Attachments, sources); err != nil {
		return nil, err
	}
	if len(parts) > 0 {
		if _, err := c.CompleteMultipartMessageAttachmentUploads(ctx, channelID, &CompleteMultipartAttachmentUploadRequest{Uploads: parts}); err != nil {
			return nil, err
		}
	}
	return res.Attachments, nil
}

func (c *Client) uploadAll(ctx context.Context, items []PresignedAttachmentUploadResponseItem, sources []io.ReaderAt) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	free := make(chan struct{}, uploadsAtOnce)
	var running sync.WaitGroup
	send := func(address, typ string, r io.ReaderAt, from, size int64) {
		select {
		case free <- struct{}{}:
		case <-ctx.Done():
			return
		}
		running.Go(func() {
			defer func() { <-free }()
			if err := c.put(ctx, address, typ, r, from, size); err != nil {
				cancel(err)
			}
		})
	}
	for i, a := range items {
		if a.UploadMode != PresignedAttachmentUploadResponseItemUploadModeMultipart {
			send(a.UploadURL, a.ContentType, sources[i], 0, a.FileSize)
			continue
		}
		if a.PartSize == nil || *a.PartSize <= 0 {
			return errors.New("fluxer: the server did not say how large a part is")
		}
		part := int64(*a.PartSize)
		for _, p := range a.Parts {
			from := int64(p.PartNumber-1) * part
			send(p.UploadURL, "", sources[i], from, min(part, a.FileSize-from))
		}
	}
	running.Wait()
	return context.Cause(ctx)
}

// put uploads one part. The address is all the permission it needs, so it must not appear in errors.
func (c *Client) put(ctx context.Context, address, typ string, r io.ReaderAt, from, size int64) error {
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, address, io.NopCloser(io.NewSectionReader(r, from, size)))
		if err != nil {
			return errors.New("fluxer: the server named no valid address for the upload")
		}
		if req.ContentLength = size; size == 0 {
			req.Body = http.NoBody
		}
		if typ != "" {
			req.Header.Set("Content-Type", typ)
		}
		res, err := c.send(req)
		again := err != nil
		if err == nil {
			if res.StatusCode < 300 {
				_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
				_ = res.Body.Close()
				return nil
			}
			e := readError(res)
			e.Method, e.Route = http.MethodPut, "upload"
			again, err = e.Status >= 500 || e.Status == http.StatusTooManyRequests, e
		} else if ue, ok := errors.AsType[*url.Error](err); ok {
			ue.URL = "upload"
		}
		if !again || ctx.Err() != nil || attempt > c.options.retries() || sleep(ctx, backoff(attempt)) != nil {
			return err
		}
	}
}
