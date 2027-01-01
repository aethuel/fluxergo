package rest

import (
	"net/http"
	"time"
)

// Options change how a Client sends its requests. Leave out what you don't need.
type Options struct {
	// HTTP performs the requests, for example through a proxy or with a certificate of your own.
	HTTP *http.Client
	// API is where the requests go instead of the address the instance names, for example to a Proxy.
	API string
	// Timeout is how long the server may take to answer, or to go on in the middle of a transfer. Large files may take longer than
	// that, only standstill ends them. The default is 30 seconds, a negative value waits forever.
	Timeout time.Duration
	// Retries is how often a request is repeated if the connection or the server fails: 3 without it, a negative value never does.
	// What creates something is not repeated, because it could then exist twice. Rate limits do not count.
	Retries int
	// RetryBackoff is how long to wait before a request is repeated, by its Route and Retries. status is 0 if no answer came. A
	// negative time gives up. Without it, the time grows from about half a second.
	RetryBackoff func(request *APIRequest, status int) time.Duration
	// Offset is added whenever a request waits for a rate limit.
	Offset time.Duration
	// GlobalRequestsPerSecond is how many requests may go out in total. The default is 50, like on the server. A negative
	// value means any number, for instances without limits or when a Proxy counts.
	GlobalRequestsPerSecond int
	// Headers are sent with every request.
	Headers http.Header
	// UserAgentAppendix is added to the User-Agent.
	UserAgentAppendix string
	// RejectOnRateLimit decides whether a request fails with a RateLimitError instead of waiting.
	RejectOnRateLimit func(info *RateLimitData) bool
	// RejectOnCaptcha returns the error of the server (CodeCaptchaRequired) instead of solving its captcha. That is a sum for the
	// computer, nobody has to do anything. It takes up to half of the CPU cores, usually for less than a second.
	RejectOnCaptcha bool
}

func (o *Options) timeout() time.Duration {
	if o.Timeout == 0 {
		return 30 * time.Second
	}
	return o.Timeout
}

func (o *Options) retries() int {
	if o.Retries == 0 {
		return defaultRetries
	}
	return max(o.Retries, 0)
}

func (o *Options) perSecond() int {
	switch {
	case o.GlobalRequestsPerSecond != 0:
		return o.GlobalRequestsPerSecond
	case o.API != "":
		return -1 // the proxy counts
	}
	return globalPerSecond
}

func (o *Options) agent() []string {
	if o.UserAgentAppendix == "" {
		return userAgent
	}
	return []string{userAgent[0] + " " + o.UserAgentAppendix}
}
