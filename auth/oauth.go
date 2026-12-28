// Package auth signs people in: on your website with OAuth, or in your own app with SignIn and SignInWithBrowser. It only needs the rest
// package.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// OAuth lets people sign in to your website with their Fluxer account. You get ClientID and ClientSecret with the application in Fluxer's
// settings, where RedirectURL has to be entered as well.
type OAuth struct {
	Instance     string // the address of a self-hosted instance, empty for the official one
	ClientID     rest.Snowflake
	ClientSecret string
	RedirectURL  string // people come back here
	Options      rest.Options
}

// OAuthLogin is one person signing in. Send them to URL and keep the rest until they come back, for example in a cookie
// that only your server can read.
type OAuthLogin struct {
	URL      string
	State    string
	Verifier string
}

// OAuthToken lets you ask Fluxer about the person who signed in.
type OAuthToken struct {
	AccessToken  string
	RefreshToken string
	Expires      time.Time
	Scopes       []string
}

// ErrOAuthState: the answer does not belong to this login, it may come from somebody else.
var ErrOAuthState = errors.New("fluxer: sign-in with the wrong state")

func (o *OAuth) rest(auth rest.Auth) *rest.Client {
	instance := o.Instance
	if instance == "" {
		instance = rest.DefaultInstance
	}
	return rest.New(instance, auth, o.Options)
}

// Begin starts to sign somebody in. The scopes say what you want to know, for example "identify" and "email".
func (o *OAuth) Begin(ctx context.Context, scopes ...string) (*OAuthLogin, error) {
	e, err := o.rest(rest.Anonymous()).Endpoints(ctx)
	if err != nil {
		return nil, err
	}
	l := &OAuthLogin{State: rand.Text(), Verifier: rand.Text() + rand.Text()}
	sum := sha256.Sum256([]byte(l.Verifier))
	q := url.Values{
		"client_id": {string(o.ClientID)}, "redirect_uri": {o.RedirectURL}, "response_type": {"code"}, "scope": {strings.Join(scopes, " ")}, "state": {l.State},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	l.URL = e.Webapp + "/oauth2/authorize?" + q.Encode()
	return l, nil
}

// Finish completes the login when the person comes back. answer are the parameters of the address: r.URL.Query().
func (o *OAuth) Finish(ctx context.Context, l *OAuthLogin, answer url.Values) (*OAuthToken, error) {
	if l.State == "" || answer.Get("state") != l.State {
		return nil, ErrOAuthState
	}
	if e := answer.Get("error"); e != "" { // for example access_denied: they did not want to
		return nil, fmt.Errorf("fluxer: sign-in: %s %s", e, answer.Get("error_description"))
	}
	return o.token(ctx, &rest.TokenRequest{
		GrantType: rest.TokenRequestGrantTypeAuthorizationCode, Code: new(answer.Get("code")), RedirectURI: &o.RedirectURL, CodeVerifier: &l.Verifier,
	})
}

// Refresh gets a new token when the old one has expired. The old RefreshToken does not work any more afterwards.
func (o *OAuth) Refresh(ctx context.Context, refreshToken string) (*OAuthToken, error) {
	return o.token(ctx, &rest.TokenRequest{GrantType: rest.TokenRequestGrantTypeRefreshToken, RefreshToken: &refreshToken})
}

func (o *OAuth) token(ctx context.Context, req *rest.TokenRequest) (*OAuthToken, error) {
	id := rest.Scalar(o.ClientID)
	req.ClientID = &id
	if o.ClientSecret != "" {
		req.ClientSecret = &o.ClientSecret
	}
	t, err := o.rest(rest.Anonymous()).ExchangeOauth2Token(ctx, req)
	if err != nil {
		return nil, err
	}
	return &OAuthToken{t.AccessToken, t.RefreshToken, time.Now().Add(time.Duration(t.ExpiresIn) * time.Second), strings.Fields(t.Scope)}, nil
}

// Revoke signs a person out: it ends all tokens your application has for them. Either token works.
func (o *OAuth) Revoke(ctx context.Context, token string) error {
	api := o.rest(rest.Anonymous())
	// The server only finds a refresh token if it is told that it is one, and says nothing if it finds none.
	for _, kind := range []rest.TokenTypeHint{rest.TokenTypeHintRefreshToken, rest.TokenTypeHintAccessToken} {
		req := &rest.RevokeRequestForm{Token: token, ClientID: &o.ClientID, TokenTypeHint: &kind}
		if o.ClientSecret != "" {
			req.ClientSecret = &o.ClientSecret
		}
		if err := api.RevokeOauth2Token(ctx, req); err != nil {
			return err
		}
	}
	return nil
}

// FetchUser fetches who signed in. The e-mail address is only there with the scope "email".
func (o *OAuth) FetchUser(ctx context.Context, accessToken string) (*rest.OAuth2UserInfoResponse, error) {
	return o.REST(accessToken).GetOauth2Userinfo(ctx)
}

// REST offers everything else the person has allowed, for example ListGuilds with the scope "guilds".
func (o *OAuth) REST(accessToken string) *rest.Client { return o.rest(rest.Bearer(accessToken)) }
