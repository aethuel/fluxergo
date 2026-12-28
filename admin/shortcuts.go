package admin

import (
	"context"
	"iter"
	"strconv"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

const (
	page = 200   // the server sends at most this many at once
	last = 10000 // and skips at most this many
)

// AllUsers goes through the accounts of the instance in a for loop, page by page; search is optional. The server
// shows about the first 10,000. It ends after the first error.
func (c *Client) AllUsers(ctx context.Context, search string) iter.Seq2[UserAdminResponse, error] {
	return all(func(limit, offset string) ([]UserAdminResponse, error) {
		out, err := c.ListAdminUsers(ctx, &ListAdminUsersParams{Q: search, Limit: limit, Offset: offset})
		if err != nil {
			return nil, err
		}
		return out.Users, nil
	})
}

// AllGuilds goes through the guilds of the instance like AllUsers.
func (c *Client) AllGuilds(ctx context.Context, search string) iter.Seq2[GuildAdminResponse, error] {
	return all(func(limit, offset string) ([]GuildAdminResponse, error) {
		out, err := c.ListAdminGuilds(ctx, &ListAdminGuildsParams{Q: search, Limit: limit, Offset: offset})
		if err != nil {
			return nil, err
		}
		return out.Guilds, nil
	})
}

func all[T any](fetch func(limit, offset string) ([]T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for offset := 0; offset <= last; offset += page {
			list, err := fetch(strconv.Itoa(page), strconv.Itoa(offset))
			if err != nil {
				var none T
				yield(none, err)
				return
			}
			for _, v := range list {
				if !yield(v, nil) {
					return
				}
			}
			if len(list) < page {
				return
			}
		}
	}
}

// NewAccount is an account that was just created.
type NewAccount struct {
	User        UserAdminResponse
	PasswordURL string // opens the page where the person chooses a password, works once
	ExpiresAt   time.Time
}

// CreateAccount creates an account. email may be empty where the instance does not need one.
func (c *Client) CreateAccount(ctx context.Context, username, email string) (*NewAccount, error) {
	body := &AdminUserCreateRequest{Username: username}
	if email != "" {
		body.Email = &email
	}
	out, err := c.CreateAdminUser(ctx, body)
	if err != nil {
		return nil, err
	}
	return &NewAccount{User: out.User, PasswordURL: out.PasswordReset.URL, ExpiresAt: out.PasswordReset.ExpiresAt}, nil
}

// TransferApplication gives an application and its bot to another account. The bot keeps its token.
func (c *Client) TransferApplication(ctx context.Context, applicationID, newOwnerID rest.Snowflake) (*ApplicationAdminResponse, error) {
	out, err := c.UpdateAdminApplication(ctx, applicationID, &TransferApplicationOwnershipRequest{NewOwnerID: newOwnerID})
	if err != nil {
		return nil, err
	}
	return &out.Application, nil
}
