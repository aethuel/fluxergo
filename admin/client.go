// Package admin provides the Fluxer admin API for operators of their own instance.
package admin

import "github.com/aethuel/fluxergo/rest"

// Client calls the admin API.
type Client struct{ *rest.Client }

// New creates a client. Authenticate with an admin API key (rest.Admin)
// or with the session token of an admin account (rest.User).
func New(instance string, auth rest.Auth) *Client {
	return &Client{rest.New(instance, auth)}
}
