package rest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Download opens a file of the instance, for example Attachment.URL. Close it when you are done. An address that has
// expired is renewed, and the login only goes to the instance itself.
func (c *Client) Download(ctx context.Context, address string) (io.ReadCloser, error) {
	file, err := c.open(ctx, address)
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusNotFound || c.auth.Load().header == "" || !strings.Contains(address, "/attachments/") {
		return file, err
	}
	fresh, err2 := c.RefreshAttachmentURLs(ctx, &RefreshAttachmentUrlsRequest{AttachmentURLs: []string{address}})
	if err2 != nil || len(fresh.RefreshedURLs) == 0 || fresh.RefreshedURLs[0].Refreshed == address {
		return nil, err // it is really gone
	}
	return c.open(ctx, fresh.RefreshedURLs[0].Refreshed)
}

func (c *Client) open(ctx context.Context, address string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header["User-Agent"] = c.options.agent()
	if auth := c.auth.Load(); auth.header != "" {
		e, err := c.Endpoints(ctx)
		if err != nil {
			return nil, err
		}
		if within(req.URL, e.API) || within(req.URL, e.APIClient) || within(req.URL, e.APIPublic) {
			req.Header.Set("Authorization", auth.header)
		}
	}
	for attempt := 1; ; attempt++ {
		res, err := c.send(req)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) { // the signature opens the file for everybody
				ue.URL, _, _ = strings.Cut(ue.URL, "?")
			}
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			return res.Body, nil
		}
		e := readError(res)
		if res.StatusCode != http.StatusTooManyRequests || attempt > defaultRetries {
			return nil, e
		}
		if err := c.limit.check(ctx, &RateLimitData{Method: http.MethodGet, RetryAfter: e.RetryAfter}); err != nil {
			return nil, errors.Join(err, e)
		}
		if err := sleep(ctx, e.RetryAfter); err != nil {
			return nil, errors.Join(err, e)
		}
	}
}

// within reports whether an address lies below base.
func within(u *url.URL, base string) bool {
	b, err := url.Parse(base)
	return err == nil && b.Host != "" && u.User == nil && u.Scheme == b.Scheme && u.Host == b.Host && strings.HasPrefix(u.Path, strings.TrimRight(b.Path, "/")+"/")
}
