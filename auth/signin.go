package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Options say where to sign in.
type Options struct {
	Instance string // the address of a self-hosted instance, empty for the official one
	REST     rest.Options
}

func (o Options) client(auth rest.Auth) *rest.Client {
	if o.Instance == "" {
		o.Instance = rest.DefaultInstance
	}
	if o.REST.RejectOnRateLimit == nil { // somebody is waiting in front of the screen
		o.REST.RejectOnRateLimit = func(info *rest.RateLimitData) bool { return info.RetryAfter > patience }
	}
	return rest.New(o.Instance, auth, o.REST)
}

const patience = 5 * time.Second

func first[T any](list []T) (v T) {
	if len(list) > 0 {
		return list[0]
	}
	return v
}

var (
	// ErrCodeNeeded: the account is protected by a second factor, SignIn needs Credentials.Code.
	ErrCodeNeeded = errors.New("fluxer: the account needs a code from an authenticator app")
	// ErrBrowserNeeded: this account or instance does not allow it with a password alone, for example because it wants a passkey.
	// SignInWithBrowser works.
	ErrBrowserNeeded = errors.New("fluxer: this account can only sign in through the browser")
	// ErrDenied: the person has declined in the browser.
	ErrDenied = errors.New("fluxer: sign-in declined")
	// ErrExpired: nobody has entered the code in time.
	ErrExpired = errors.New("fluxer: the code for the sign-in has expired")
)

// Credentials sign a user in.
type Credentials struct {
	Login    string // email address, or the username where the instance uses those
	Password string
	// Code is only asked if the account has a second factor. It returns the code from the authenticator app, or a backup code.
	// TOTP works it out by itself.
	Code func(ctx context.Context) (string, error)
}

// SignIn signs a user in with a password and solves a captcha by itself. It returns the session token for rest.User or ClientOptions.UserAccount, keep it secret.
// After several wrong attempts the account is locked for a while: the error is a rest.RateLimitError with the time.
func SignIn(ctx context.Context, who Credentials, options ...Options) (token string, err error) {
	c := first(options).client(rest.Anonymous())
	body := &rest.LoginRequest{Password: who.Password}
	if strings.Contains(who.Login, "@") {
		body.Email = &who.Login
	} else {
		body.Login = &who.Login
	}
	in, err := c.LoginUser(ctx, body)
	switch {
	case err != nil && ctx.Err() != nil:
		return "", err
	case rest.IsCode(err, rest.CodeCaptchaRequired, rest.CodeInvalidCaptcha, rest.CodeSSORequired):
		return "", errors.Join(ErrBrowserNeeded, err)
	case err != nil:
		return "", err
	case !in.MFA:
		return in.Token, nil
	case !in.TOTP && !in.BackupCodes:
		return "", ErrBrowserNeeded
	case who.Code == nil:
		return "", ErrCodeNeeded
	}
	code, err := who.Code(ctx)
	if err != nil {
		return "", err
	}
	out, err := c.LoginWithTOTP(ctx, &rest.MfaTotpRequest{Code: strings.TrimSpace(code), Ticket: in.Ticket})
	if err != nil {
		return "", err
	}
	return out.Token, nil
}

// BrowserLogin is what somebody has to do to sign in: open URL and enter Code there. Show the code to nobody else.
type BrowserLogin struct {
	URL     string
	Code    string // like "ABC123-DEF456"
	Expires time.Time
}

const pollInterval = 2 * time.Second // the server allows one per second

// SignInWithBrowser signs a user in on Fluxer's website, so your app never sees the password. It waits and returns the session token.
// show gets where to go and what to enter there, and has to return right away.
func SignInWithBrowser(ctx context.Context, show func(login *BrowserLogin), options ...Options) (token string, err error) {
	c := first(options).client(rest.Anonymous())
	e, err := c.Endpoints(ctx)
	if err != nil {
		return "", err
	}
	h, err := c.InitiateHandoff(ctx, &rest.HandoffInitiateRequest{})
	if err != nil {
		return "", err
	}
	defer func() {
		if ctx.Err() != nil { // nobody waits for it any more, so the code must not work any longer
			late, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			_ = c.CancelHandoff(late, h.Code, &rest.HandoffCancelRequest{PollSecret: h.PollSecret})
		}
	}()
	show(&BrowserLogin{URL: e.Webapp + "/login?desktop_handoff=1", Code: readable(h.Code), Expires: h.ExpiresAt})
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-t.C:
		}
		s, err := c.GetHandoffStatusWithSecret(ctx, h.Code, &rest.HandoffStatusRequest{PollSecret: h.PollSecret})
		if err != nil {
			return "", err
		}
		switch s.Status {
		case "completed":
			if s.Token == "" {
				return "", errors.New("fluxer: sign-in without a token")
			}
			return s.Token, nil
		case "denied":
			return "", ErrDenied
		case "expired":
			return "", ErrExpired
		case "pending":
		default:
			return "", fmt.Errorf("fluxer: sign-in: unknown status %q", s.Status)
		}
	}
}

// readable splits the code in the middle, as Fluxer's app does.
func readable(code string) string {
	if len(code) != 12 {
		return code
	}
	return code[:6] + "-" + code[6:]
}

// SignOut ends the session of a token. It cannot be used any more after that.
func SignOut(ctx context.Context, token string, options ...Options) error {
	return first(options).client(rest.User(token)).LogoutUser(ctx)
}
