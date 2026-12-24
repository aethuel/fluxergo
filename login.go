package fluxer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/aethuel/fluxergo/rest"
)

// Login connects the bot and blocks until ctx ends (returns nil) or an error that trying again does
// not fix, such as a wrong token. If the instance is down, also at the start, it keeps trying.
func (c *Client) Login(ctx context.Context) error {
	if !c.running.TryLock() {
		return ErrAlreadyRunning
	}
	defer c.running.Unlock()

	e, err := persist(ctx, c, c.REST.Endpoints)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("fluxer: discovery: %w", err)
	}
	defer c.lanes.wg.Wait() // let running handlers finish

	url, count := e.Gateway+"?v=1&encoding=json", max(c.shardCount, 1)
	for {
		err := c.runShards(ctx, url, count)
		if err == nil || c.shardCount != 0 || websocket.CloseStatus(err) != closeShardingRequired {
			return err
		}
		// Too many guilds for one connection: the server states the required number.
		info, infoErr := persist(ctx, c, c.REST.GetGatewayBot)
		if infoErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			return errors.Join(err, infoErr)
		}
		count = max(int(info.Shards), count*2)
		c.log.Info("fluxer: server requires sharding", "shards", count)
	}
}

// persist repeats fn while the instance is only unreachable.
func persist[T any](ctx context.Context, c *Client, fn func(context.Context) (T, error)) (T, error) {
	var wait backoff
	for {
		try, stop := context.WithTimeout(ctx, 30*time.Second)
		v, err := fn(try)
		stop()
		if err == nil || ctx.Err() != nil || !temporary(err) {
			return v, err
		}
		var hint time.Duration
		if e, ok := errors.AsType[*APIError](err); ok {
			hint = e.RetryAfter
		}
		delay := wait.next(hint)
		c.log.Warn("fluxer: instance not reachable", "error", err, "retry_in", delay)
		if !pause(ctx, delay) {
			return v, ctx.Err()
		}
	}
}

func temporary(err error) bool {
	if e, ok := errors.AsType[*APIError](err); ok {
		return e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout
	}
	_, offline := errors.AsType[net.Error](err)
	return offline || errors.Is(err, io.ErrUnexpectedEOF)
}

// backoff grows from nothing to a minute.
type backoff time.Duration

func (b *backoff) next(hint time.Duration) time.Duration {
	d := max(time.Duration(*b)+rand.N(250*time.Millisecond), hint)
	*b = min(max(*b*2, backoff(time.Second)), backoff(time.Minute))
	return d
}

// pause returns false when ctx ends first.
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) runShards(ctx context.Context, url string, count int) error {
	ids := c.shardIDs
	if len(ids) == 0 {
		for id := range count {
			ids = append(ids, id)
		}
	}
	list := make([]*shard, len(ids))
	for i, id := range ids {
		list[i] = newShard(c, id, count)
	}
	c.shards.Store(&list)
	defer c.shards.Store(nil)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := make(chan error, len(list))
	running := 0
	stop := func(err error) error {
		cancel()
		for ; running > 0; running-- {
			if e := <-failed; err == nil {
				err = e
			}
		}
		return err
	}

	// Start one by one: the server limits how fast sessions may begin.
	all := &Ready{}
	for _, s := range list {
		running++
		go func() { failed <- s.run(ctx, url) }()
		select {
		case r := <-s.ready:
			all.User, all.Guilds = r.User, slices.Concat(all.Guilds, r.Guilds)
		case err := <-failed:
			running--
			return stop(err)
		}
	}
	_ = c.lanes.push(ctx, c, 0, task{run: func() { c.emit(Events.Ready, all) }})
	err := <-failed
	running--
	return stop(err)
}

func (c *Client) shardFor(guildID Snowflake) *shard {
	for _, s := range c.activeShards() {
		if s.count == 1 || int(uint64(number([]byte(guildID)))>>22%uint64(s.count)) == s.id {
			return s
		}
	}
	return nil
}

// GatewaySend sends any command to the gateway, through the shard of the given
// guild. For commands fluxergo does not know yet.
func (c *Client) GatewaySend(ctx context.Context, guildID Snowflake, op int, data any) error {
	s := c.shardFor(guildID)
	if s == nil {
		return ErrNotConnected
	}
	conn := s.conn.Load()
	if conn == nil {
		return ErrNotConnected
	}
	return write(ctx, conn, op, data)
}

// Status is the online status.
type Status string

// The possible values.
const (
	StatusOnline    Status = "online"
	StatusIdle      Status = "idle"
	StatusDND       Status = "dnd"
	StatusInvisible Status = "invisible"
	StatusOffline   Status = "offline"
)

type presence struct {
	Status       Status        `json:"status"`
	AFK          bool          `json:"afk"`
	Since        int64         `json:"since"`
	Mobile       bool          `json:"mobile"`
	CustomStatus *customStatus `json:"custom_status"`
}

type customStatus struct {
	Text string `json:"text"`
}

// SetStatus sets the online status and status text (empty: none). Both survive a
// reconnect and may be set before Login.
func (c *Client) SetStatus(ctx context.Context, status Status, text string) error {
	return c.setPresence(ctx, func(p *presence) {
		p.Status, p.CustomStatus = status, nil
		if text != "" {
			p.CustomStatus = &customStatus{text}
		}
	})
}

// SetMobile shows the bot as being on mobile. Fluxer only honors this with StatusOnline.
// It persists like SetStatus and also works before Login.
func (c *Client) SetMobile(ctx context.Context, mobile bool) error {
	return c.setPresence(ctx, func(p *presence) { p.Mobile = mobile })
}

func (c *Client) setPresence(ctx context.Context, change func(*presence)) error {
	c.presenceMu.Lock() // held while sending too, otherwise an older state could arrive last
	defer c.presenceMu.Unlock()
	p := &presence{Status: StatusOnline}
	if old := c.presence.Load(); old != nil {
		*p = *old
	}
	change(p)
	c.presence.Store(p)
	for _, s := range c.activeShards() {
		if conn := s.conn.Load(); conn != nil {
			if err := write(ctx, conn, opPresence, p); err != nil {
				return err
			}
		}
	}
	return nil
}

type memberRequest struct {
	GuildID Snowflake   `json:"guild_id"`
	Query   string      `json:"query"`
	Limit   int         `json:"limit"`
	UserIDs []Snowflake `json:"user_ids,omitzero"`
	Nonce   string      `json:"nonce"`
}

// RequestMembers requests members; the answer arrives as Events.GuildMembersChunk with the same
// nonce. Guild.FetchMembers is easier and also waits for the server's limit.
func (c *Client) RequestMembers(ctx context.Context, guildID Snowflake, query string, limit int, nonce string) error {
	return c.GatewaySend(ctx, guildID, opRequestMembers, memberRequest{GuildID: guildID, Query: query, Limit: limit, Nonce: nonce})
}

// VoiceUpdate is the desired state in a voice channel.
type VoiceUpdate struct {
	GuildID      Snowflake                `json:"guild_id,omitzero"` // empty: call in a direct message
	ChannelID    rest.Nullable[Snowflake] `json:"channel_id"`        // null: leave the channel
	ConnectionID rest.Nullable[string]    `json:"connection_id"`
	SelfMute     bool                     `json:"self_mute"`
	SelfDeaf     bool                     `json:"self_deaf"`
	SelfVideo    bool                     `json:"self_video"`
	SelfStream   bool                     `json:"self_stream"`
	Viewing      []string                 `json:"viewer_stream_keys,omitzero"` // streams currently being watched
	P2P          bool                     `json:"p2p,omitzero"`                // a direct connection without a voice server is fine
}

// UpdateVoiceState joins, switches or leaves a voice channel. The credentials arrive as
// Events.VoiceServerUpdate; the voice package handles both.
func (c *Client) UpdateVoiceState(ctx context.Context, v VoiceUpdate) error {
	return c.GatewaySend(ctx, v.GuildID, opVoiceState, v)
}

// SendVoiceSignal sends data for a direct connection (WebRTC) to the ConnectionID to.
// It arrives there as Events.VoiceSignal. guildID is empty for direct messages.
func (c *Client) SendVoiceSignal(ctx context.Context, guildID, channelID Snowflake, to string, data RawJSON) error {
	return c.GatewaySend(ctx, guildID, opVoiceSignal, struct {
		GuildID   Snowflake `json:"guild_id,omitzero"`
		ChannelID Snowflake `json:"channel_id"`
		To        string    `json:"to"`
		Data      RawJSON   `json:"data"`
	}{guildID, channelID, to, data})
}

// VoiceState looks up in the cache which voice channel a user is in (only with
// CacheVoiceStates).
func (c *Client) VoiceState(guildID, userID Snowflake) (*VoiceState, bool) {
	return c.cache.voiceState(guildID, userID)
}

// --- Requesting data ---

// RequestGuildCounts asks for member and online counts; the answer arrives
// as Events.GuildCountsUpdate.
func (c *Client) RequestGuildCounts(ctx context.Context, guildIDs ...Snowflake) error {
	byShard := map[*shard][]Snowflake{}
	for _, id := range guildIDs {
		s := c.shardFor(id)
		byShard[s] = append(byShard[s], id)
	}
	for _, ids := range byShard {
		if err := c.GatewaySend(ctx, ids[0], opGuildCounts, map[string]any{"guild_ids": ids}); err != nil {
			return err
		}
	}
	return nil
}

// RequestChannelMemberCounts asks how many members can see a channel; the
// answer arrives as Events.ChannelMemberCountsUpdate.
func (c *Client) RequestChannelMemberCounts(ctx context.Context, guildID Snowflake, channelIDs ...Snowflake) error {
	return c.GatewaySend(ctx, guildID, opChannelCounts, map[string]any{"guild_id": guildID, "channel_ids": channelIDs})
}

// ThreadRead states up to which message a thread has been read.
type ThreadRead struct {
	ThreadID     Snowflake `json:"thread_id"`
	AckMessageID Snowflake `json:"ack_message_id"`
}

// RequestForumUnreads asks for unread messages in the posts of a forum;
// the answer arrives as Events.ForumUnreads.
func (c *Client) RequestForumUnreads(ctx context.Context, guildID, forumID Snowflake, threads ...ThreadRead) error {
	return c.GatewaySend(ctx, guildID, opForumUnreads, map[string]any{"guild_id": guildID, "channel_id": forumID, "threads": threads})
}

// Subscription selects which live data of a guild the gateway sends.
// Fields that are nil stay unchanged; empty lists unsubscribe.
type Subscription struct {
	Active            *bool                  `json:"active,omitzero"`
	Sync              *bool                  `json:"sync,omitzero"`                 // GuildSync
	MemberLists       map[Snowflake][][2]int `json:"member_list_channels,omitzero"` // GuildMemberListUpdate: channel → ranges of at most 100 each
	Members           []Snowflake            `json:"members,omitzero"`              // PresenceUpdate of these members
	Threads           *bool                  `json:"threads,omitzero"`              // ThreadListSync
	ThreadMemberLists []Snowflake            `json:"thread_member_lists,omitzero"`  // ThreadMemberListUpdate
	StageAudience     map[Snowflake][][2]int `json:"stage_audience,omitzero"`       // StageAudienceListUpdate
	StageWatch        []Snowflake            `json:"stage_watch,omitzero"`          // StageVoiceStatesSync
}

// Subscribe subscribes to live data of a guild.
func (c *Client) Subscribe(ctx context.Context, guildID Snowflake, s Subscription) error {
	return c.GatewaySend(ctx, guildID, opSubscribe, map[string]any{"subscriptions": map[Snowflake]Subscription{guildID: s}})
}
