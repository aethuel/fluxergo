package rest

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// The public statistics of an instance. They need no login, but its administrators have to switch them on. Without that,
// the answer is an error with status 404.

// UserCount is how many users an instance has.
type UserCount struct {
	Users int       `json:"users"`
	AsOf  time.Time `json:"as_of"`
}

// StatsPeriod is how long one row of UserStats is.
type StatsPeriod string

// The periods an instance records. How far back they go differs, days and months are kept the longest.
const (
	StatsPerMinute StatsPeriod = "minute"
	StatsPerHour   StatsPeriod = "hour"
	StatsPerDay    StatsPeriod = "day"
	StatsPerMonth  StatsPeriod = "month"
)

// UserStatsParams limits UserStats. Without anything it is the latest rows.
type UserStatsParams struct {
	From, To time.Time
	Limit    int
}

// UserStats is how the number of users developed, the oldest row first.
type UserStats struct {
	AsOf time.Time      `json:"as_of"`
	From time.Time      `json:"from"`
	To   time.Time      `json:"to"`
	Rows []UserStatsRow `json:"rows"`
}

// UserStatsRow is one minute, hour, day or month. Nil means that the instance did not record it.
type UserStatsRow struct {
	Start           time.Time `json:"start"`
	Users           *int      `json:"users"`            // at the end
	Change          *int      `json:"change"`           // compared to the row before
	RetainedSignups *int      `json:"retained_signups"` // new accounts that still exist
	RetainedTotal   *int      `json:"retained_total"`   // existing accounts that are at least this old
	Complete        bool      `json:"complete"`         // false as long as it is still going on
}

// UserCount fetches how many users the instance has.
func (c *Client) UserCount(ctx context.Context) (*UserCount, error) {
	return c.stats[UserCount](ctx, "/users.json")
}

// UserStats fetches how the number of users developed.
func (c *Client) UserStats(ctx context.Context, every StatsPeriod, p UserStatsParams) (*UserStats, error) {
	q := url.Values{}
	if !p.From.IsZero() {
		q.Set("from", p.From.UTC().Format(time.RFC3339))
	}
	if !p.To.IsZero() {
		q.Set("to", p.To.UTC().Format(time.RFC3339))
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	path := "/users/" + url.PathEscape(string(every)) + ".json"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return c.stats[UserStats](ctx, path)
}

func (c *Client) stats[T any](ctx context.Context, path string) (*T, error) {
	e, err := c.Endpoints(ctx)
	if err != nil {
		return nil, err
	}
	base := e.Webapp
	if base == "" {
		base = c.instance
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/fluxer-stats"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header["User-Agent"] = c.options.agent()
	res, err := c.send(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, readError(res)
	}
	defer func() { _ = res.Body.Close() }()
	out := new(T)
	if err := json.UnmarshalRead(res.Body, out); err != nil {
		return nil, fmt.Errorf("fluxer: read statistics: %w", err)
	}
	return out, nil
}
