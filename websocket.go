package fluxer

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// WebSocketEvent is one of WebSocketShardEvents.
type WebSocketEvent[H any] struct{ event Event[H] }

// WebSocketShardEvents tell about the live connections, see WebSocketManager.On. Normal bots do not need them: a connection that
// breaks comes back by itself.
var WebSocketShardEvents = struct {
	Hello             WebSocketEvent[func(shardID int)]                                // the server has answered
	Ready             WebSocketEvent[func(unavailableGuilds []Snowflake, shardID int)] // a new session has begun and its guilds are there
	Resumed           WebSocketEvent[func(shardID int)]                                // it is back and has missed nothing
	Closed            WebSocketEvent[func(code, shardID int)]                          // it has ended. If FetchStatus says Disconnected, for good
	SocketError       WebSocketEvent[func(err error, shardID int)]                     // why it broke or did not come up
	HeartbeatComplete WebSocketEvent[func(stats HeartbeatStats, shardID int)]          // the server is still there
	Dispatch          WebSocketEvent[func(packet *RawPacket, shardID int)]             // every event the way it comes from the gateway
}{
	WebSocketEvent[func(int)]{internal[func(int)]("hello")},
	WebSocketEvent[func([]Snowflake, int)]{internal[func([]Snowflake, int)]("ready")},
	WebSocketEvent[func(int)]{internal[func(int)]("resumed")},
	WebSocketEvent[func(int, int)]{internal[func(int, int)]("closed")},
	WebSocketEvent[func(error, int)]{internal[func(error, int)]("socketError")},
	WebSocketEvent[func(HeartbeatStats, int)]{internal[func(HeartbeatStats, int)]("heartbeat")},
	WebSocketEvent[func(*RawPacket, int)]{internal[func(*RawPacket, int)]("dispatch")},
}

// HeartbeatStats tell how long the server took to answer.
type HeartbeatStats struct {
	HeartbeatAt, AckAt time.Time
	Latency            time.Duration
}

// WebSocketManager is client.WS, the live connections of the bot. Bots in few guilds have a single one with the ID 0.
type WebSocketManager struct{ client *Client }

// On registers a handler for one of WebSocketShardEvents; the returned function removes it, and so does Off.
func (m *WebSocketManager) On[H any](event WebSocketEvent[H], handler H) (off func()) {
	return m.client.On(event.event, handler)
}

// Once is like On, but the handler is called only once.
func (m *WebSocketManager) Once[H any](event WebSocketEvent[H], handler H) (off func()) {
	return m.client.Once(event.event, handler)
}

// Off removes a handler and reports whether it was there, see Client.Off.
func (m *WebSocketManager) Off[H any](event WebSocketEvent[H], handler H) bool {
	return m.client.Off(event.event, handler)
}

// Watch is like Client.Watch.
func (m *WebSocketManager) Watch[H any](event WebSocketEvent[H], fn H) (off func()) {
	return m.client.Watch(event.event, fn)
}

// ShardCount is how many connections the whole bot has.
func (m *WebSocketManager) ShardCount() int { return m.client.shardTotal() }

// ShardIDs are the connections of this program. Before Login they are those of WebSocketOptions.
func (m *WebSocketManager) ShardIDs() []int {
	all := m.client.activeShards()
	if len(all) == 0 {
		return m.client.options.WS.ShardIDs
	}
	ids := make([]int, len(all))
	for i, s := range all {
		ids[i] = s.id
	}
	return ids
}

// FetchStatus is what each connection is doing, by its ID, see Status.
func (m *WebSocketManager) FetchStatus() map[int]ConnectionStatus {
	out := map[int]ConnectionStatus{}
	for _, s := range m.client.activeShards() {
		out[s.id] = s.state()
	}
	return out
}

// Send sends any command to the gateway, for those fluxergo does not know yet. If there were too many lately, it waits.
func (m *WebSocketManager) Send(ctx context.Context, shardID, op int, data any) error {
	for _, s := range m.client.activeShards() {
		if s.id == shardID {
			return s.command(ctx, op, data)
		}
	}
	return ErrNotConnected
}

// Gateway is the address of the connections, "" before Login.
func (m *WebSocketManager) Gateway() string {
	if e := m.client.REST.Known(); e != nil {
		return e.Gateway
	}
	return ""
}

// HandlePacket takes an event that another program has received, for example through the brokers module. Handlers and cache work as usual,
// it does not wait for the handlers.
// This program does not call Login then, it only needs the token for its requests: client.REST.SetAuth(rest.Bot(token)).
func (m *WebSocketManager) HandlePacket(ctx context.Context, packet *RawPacket, shardID int) error {
	c := m.client
	switch packet.T {
	case "READY":
		var r struct {
			User Account `json:"user"`
		}
		if err := jsonv2.Unmarshal(packet.D, &r, c.REST.DecodeOptions()); err != nil {
			return fmt.Errorf("fluxer: read READY: %w", err)
		}
		c.setUser(&r.User)
		return nil
	case "RESUMED":
		return nil
	}
	if err := c.introduce(ctx); err != nil {
		return err
	}
	_, err := newShard(c, shardID, c.shardTotal()).dispatch(ctx, nil, frame{packet.Op, packet.S, []byte(packet.T), packet.D}, new(buffer))
	return err
}

// introduce finds out who the bot is, if no login has told it.
func (c *Client) introduce(ctx context.Context) error {
	c.meeting.Lock()
	defer c.meeting.Unlock()
	if c.User() != nil {
		return nil
	}
	me, err := c.call[Account](ctx, rest.Ops.GetCurrentUser, nil)
	if err == nil {
		c.setUser(me)
	}
	return err
}

// Status is what the bot is doing, see Status. With several connections, it is the one of the first that is not ready.
func (c *Client) Status() ConnectionStatus {
	all := c.activeShards()
	if len(all) == 0 {
		return Status.Idle
	}
	for _, s := range all {
		if now := s.state(); now != Status.Ready {
			return now
		}
	}
	return Status.Ready
}

// Ping is the average time the server takes to answer, 0 until it has done so once.
func (c *Client) Ping() time.Duration {
	var sum, n time.Duration
	for _, p := range c.Pings() {
		sum, n = sum+p, n+1
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

// Pings is how long the server took to answer the last time, for each connection by its ID.
func (c *Client) Pings() map[int]time.Duration {
	out := map[int]time.Duration{}
	for _, s := range c.activeShards() {
		if p := time.Duration(s.latency.Load()); p > 0 {
			out[s.id] = p
		}
	}
	return out
}

// LastPingTimestamps is when that was.
func (c *Client) LastPingTimestamps() map[int]time.Time {
	out := map[int]time.Time{}
	for _, s := range c.activeShards() {
		if at := s.pingAt.Load(); at != 0 {
			out[s.id] = time.Unix(0, at)
		}
	}
	return out
}
