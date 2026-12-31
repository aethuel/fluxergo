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
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/aethuel/fluxergo/rest"
)

// Login connects the bot and blocks until Destroy is called or ctx ends (then it returns nil), or until an error that trying
// again does not fix, such as a wrong token. If the instance is down, also at the start, it keeps trying.
func (c *Client) Login(ctx context.Context, token string) error {
	token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token)+" ", "Bot ")) // what easily comes along when copying
	if token == "" {
		return ErrTokenInvalid
	}
	if !c.running.TryLock() {
		return ErrAlreadyRunning
	}
	defer c.running.Unlock()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c.stop.Store(&stop)
	c.session.Store(&ctx)

	auth := rest.Bot(token)
	if c.options.UserAccount {
		auth = rest.User(token)
	}
	c.token = token
	c.REST.SetAuth(auth)
	defer c.readyAt.Store(nil)
	defer c.Sweepers.start()()

	e, err := persist(ctx, c, c.REST.Endpoints)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("fluxer: discovery: %w", err)
	}
	defer c.lanes.running.wait() // let running handlers finish

	url, count := e.Gateway+"?v=1&encoding=json", max(c.options.WS.ShardCount, 1)
	if !c.options.WS.NoCompression {
		url += "&compress=zstd-stream&stream=1"
	}
	for {
		err := c.runShards(ctx, url, count)
		if err == nil || c.options.WS.ShardCount != 0 || websocket.CloseStatus(err) != closeShardingRequired {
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
		count = max(info.Shards, count*2)
		c.log.Info("fluxer: server requires sharding", "shards", count)
	}
}

// Destroy signs the bot off. Login then returns once the running handlers are done.
func (c *Client) Destroy() {
	if stop := c.stop.Load(); stop != nil {
		(*stop)()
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
		c.warn("instance not reachable", "error", err, "retry_in", delay)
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
	ids := slices.Clone(c.options.WS.ShardIDs)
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
	c.restore(ctx, list)
	failed := make(chan error, len(list))
	running := 0
	stop := func(err error) error {
		cancel()
		for ; running > 0; running-- {
			if e := <-failed; err == nil {
				err = e
			}
		}
		if c.options.WS.UpdateSessionInfo != nil {
			c.lanes.running.wait() // what has arrived but was not handled yet would otherwise be lost
			for _, s := range list {
				s.remember()
			}
		}
		return err
	}

	// Start one by one: the server limits how fast sessions may begin.
	for _, s := range list {
		running++
		go func() { failed <- s.run(ctx, url) }()
		select {
		case <-s.ready:
		case err := <-failed:
			running--
			return stop(err)
		}
	}
	c.readyAt.Store(new(time.Now()))
	// After what the connections have to tell, but in a lane of its own: such a handler may run as long as it likes.
	list[0].tell(func() {
		c.lanes.add(c, laneReady, task{free: true, run: func() { c.emit(Events.ClientReady, one(c)) }})
	})
	err := <-failed
	running--
	return stop(err)
}

// --- Continuing after a restart ---

// restore looks up where the connections were when the program ended.
func (c *Client) restore(ctx context.Context, list []*shard) {
	load := c.options.WS.RetrieveSessionInfo
	if load == nil {
		return
	}
	var back []*shard
	for _, s := range list {
		info, err := load(s.id)
		if err != nil {
			c.report(fmt.Errorf("fluxer: session of shard %d: %w", s.id, err))
			continue
		}
		if info != nil && info.SessionID != "" && info.ShardID == s.id && info.ShardCount == s.count {
			s.session = info.SessionID
			s.seq.Store(info.Sequence)
			back = append(back, s)
		}
	}
	if len(back) == 0 {
		return
	}
	anew := func(err error) { // a new session tells everything by itself
		c.report(fmt.Errorf("fluxer: continue the session: %w", err))
		for _, s := range back {
			s.session = ""
		}
	}
	// The server does not say again who the bot is.
	me, err := c.call[Account](ctx, rest.Ops.GetCurrentUser, nil)
	if err != nil {
		anew(err)
		return
	}
	c.setUser(me)
	if c.cache.guildless() || !c.options.Intents.guilds() {
		return
	}
	ids, err := c.guildIDs(ctx)
	if err != nil {
		anew(err)
		return
	}
	for _, s := range back {
		s.missing = slices.DeleteFunc(slices.Clone(ids), func(id Snowflake) bool { return ShardIDForGuildID(id, s.count) != s.id })
		if s.id == 0 {
			_, _ = c.Channels.FetchDMs(ctx)
		}
	}
}

// guildIDs asks the server which guilds the bot is in.
func (c *Client) guildIDs(ctx context.Context) (out []Snowflake, err error) {
	after := ""
	for {
		page, err := c.list[ObjectID](ctx, rest.Ops.ListGuilds, params("limit", amount(guildPage), "after", after))
		if err != nil {
			return out, err
		}
		for _, g := range page {
			out = append(out, g.ID)
		}
		if len(page) < guildPage {
			return out, nil
		}
		after = string(page.Last().ID)
	}
}

func (s *shard) remember() {
	if s.session == "" {
		return
	}
	seq := s.seq.Load()
	if len(s.held) > 0 { // nobody has seen these yet
		seq = s.held[0].Seq - 1
	}
	s.c.options.WS.UpdateSessionInfo(s.id, &SessionInfo{s.session, seq, s.id, s.count})
}

// --- Commands ---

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
	FluxerVoice  bool                     `json:"fluxer_voice,omitzero"`       // the app can handle Fluxer's new voice server
	Mobile       bool                     `json:"is_mobile,omitzero"`          // the others see a phone

	// Latitude and Longitude help Fluxer to pick a near voice server if the channel leaves that open, for example "52.52" and
	// "13.40". Without them, it is the place that Fluxer itself has found for the connection.
	Latitude  string `json:"latitude,omitzero"`
	Longitude string `json:"longitude,omitzero"`
}

// UpdateVoiceState joins, switches or leaves a voice channel. The credentials arrive as
// Events.VoiceServerUpdate; the voice package handles both.
func (c *Client) UpdateVoiceState(ctx context.Context, v VoiceUpdate) error {
	if p := c.place.Load(); p != nil && v.Latitude == "" && v.Longitude == "" {
		v.Latitude, v.Longitude = p[0], p[1]
	}
	return c.send(ctx, v.GuildID, opVoiceState, v)
}

// SendVoiceSignal sends data for a direct connection (WebRTC) to the ConnectionID to.
// It arrives there as Events.VoiceSignal. guildID is empty for direct messages.
func (c *Client) SendVoiceSignal(ctx context.Context, guildID, channelID Snowflake, to string, data RawJSON) error {
	return c.send(ctx, guildID, opVoiceSignal, struct {
		GuildID   Snowflake `json:"guild_id,omitzero"`
		ChannelID Snowflake `json:"channel_id"`
		To        string    `json:"to"`
		Data      RawJSON   `json:"data"`
	}{guildID, channelID, to, data})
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
		if err := c.send(ctx, ids[0], opGuildCounts, map[string]any{"guild_ids": ids}); err != nil {
			return err
		}
	}
	return nil
}

// RequestChannelMemberCounts asks how many members can see a channel; the
// answer arrives as Events.ChannelMemberCountsUpdate.
func (c *Client) RequestChannelMemberCounts(ctx context.Context, guildID Snowflake, channelIDs ...Snowflake) error {
	return c.send(ctx, guildID, opChannelCounts, map[string]any{"guild_id": guildID, "channel_ids": channelIDs})
}

// ThreadRead states up to which message a thread has been read.
type ThreadRead struct {
	ThreadID     Snowflake `json:"thread_id"`
	AckMessageID Snowflake `json:"ack_message_id"`
}

// RequestForumUnreads asks for unread messages in the posts of a forum;
// the answer arrives as Events.ForumUnreads.
func (c *Client) RequestForumUnreads(ctx context.Context, guildID, forumID Snowflake, threads ...ThreadRead) error {
	return c.send(ctx, guildID, opForumUnreads, map[string]any{"guild_id": guildID, "channel_id": forumID, "threads": slices.Concat([]ThreadRead{}, threads)})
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
	Typing            *bool                  `json:"typing,omitzero"`               // TypingStart, whatever Active says
	FocusedChannels   []Snowflake            `json:"focused_channel_id,omitzero"`   // while visiting a guild: what the account looks at, at most 2
}

// Subscribe subscribes to live data of a guild.
func (c *Client) Subscribe(ctx context.Context, guildID Snowflake, s Subscription) error {
	return c.send(ctx, guildID, opSubscribe, map[string]any{"subscriptions": map[Snowflake]Subscription{guildID: s}})
}
