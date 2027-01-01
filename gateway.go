package fluxer

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	opDispatch       = 0
	opHeartbeat      = 1
	opIdentify       = 2
	opPresence       = 3
	opVoiceState     = 4
	opResume         = 6
	opReconnect      = 7
	opRequestMembers = 8
	opInvalidSession = 9
	opHello          = 10
	opHeartbeatACK   = 11
	opGatewayError   = 12
	opVoiceSignal    = 13
	opSubscribe      = 14
	opGuildCounts    = 15
	opChannelCounts  = 16
	opForumUnreads   = 28
	opSoundboard     = 31
)

const (
	closeNotAuthenticated = 4003
	closeAuthFailed       = 4004
	closeInvalidSeq       = 4007
	closeSessionTimeout   = 4009
	closeInvalidShard     = 4010
	closeShardingRequired = 4011
	closeInvalidVersion   = 4012
)

// Without these flags the server hides threads and stages.
// Bots get all of this anyway.
var identifyFlags = GatewayIdentifyFlags.ChannelThreads | GatewayIdentifyFlags.StageChannels

const goodbye = time.Second

var (
	// ErrNotConnected: there is currently no gateway connection.
	ErrNotConnected = errors.New("fluxer: not connected to the gateway")
	// ErrTokenInvalid: Login has got an empty token. Maybe the environment variable it should come from is not set.
	ErrTokenInvalid = errors.New("fluxer: the token is empty")
	// ErrAlreadyRunning: Login is already running for this client.
	ErrAlreadyRunning = errors.New("fluxer: client is already logged in")

	errReconnect      = errors.New("fluxer: gateway requested a reconnect")
	errInvalidSession = errors.New("fluxer: invalid session")
	errNoACK          = errors.New("fluxer: gateway stopped responding")
	errNoHello        = errors.New("fluxer: gateway accepted the connection but does not answer")
	errNotReady       = errors.New("fluxer: gateway does not finish the login")
)

// GatewayError is sent when the gateway rejects a request. The connection stays open.
type GatewayError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// FluxerVoice: the call is on Fluxer's new voice server and the join did not say that it can handle that.
	FluxerVoice bool `json:"fluxer_voice,omitzero"`
}

func (e *GatewayError) Error() string {
	return "fluxer: gateway: " + e.Code + ": " + e.Message
}

type identify struct {
	Token      string        `json:"token"`
	Properties identifyProps `json:"properties"`
	Flags      int           `json:"flags"`
	Shard      *[2]int       `json:"shard,omitzero"`
	Presence   *presence     `json:"presence,omitzero"`
	Ignored    []string      `json:"ignored_events,omitzero"`
	Guild      Snowflake     `json:"initial_guild_id,omitzero"`
}

type identifyProps struct {
	OS      string `json:"os"`
	Browser string `json:"browser"`
	Device  string `json:"device"`
	// Encrypted voice channels only admit clients that declare support.
	E2EECapable bool `json:"e2ee_capable"`
}

type resume struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	Seq       int64  `json:"seq"`
}

// SessionInfo is where a connection was, see WebSocketOptions.UpdateSessionInfo.
type SessionInfo struct {
	SessionID  string `json:"session_id"`
	Sequence   int64  `json:"sequence"` // the number of the last event
	ShardID    int    `json:"shard_id"`
	ShardCount int    `json:"shard_count"`
}

// Beyond these numbers, the server drops commands without a word or even closes the connection.
var commandLimits = map[int]commandLimit{
	allCommands: {580, time.Minute, false}, // it allows 600 with the heartbeats
	opPresence:  {5, 20 * time.Second, false}, opForumUnreads: {5, 5 * time.Second, false}, opVoiceSignal: {240, 10 * time.Second, false},
	opRequestMembers: {12, 10 * time.Second, true}, opSoundboard: {12, 10 * time.Second, true},
}

const allCommands = -1

type commandLimit struct {
	n       int
	per     time.Duration
	account bool // for all connections together
}

// pace makes commands wait before there are too many of them.
type pace struct {
	mu   sync.Mutex
	sent map[int][]time.Time
}

func (p *pace) wait(ctx context.Context, op int) error {
	for {
		left := p.take(op, time.Now())
		if left <= 0 {
			return nil
		}
		if !pause(ctx, left) {
			return ctx.Err()
		}
	}
}

// take returns how long to wait, or 0 if it may be sent now.
func (p *pace) take(op int, now time.Time) time.Duration {
	limit, ok := commandLimits[op]
	if !ok {
		return 0
	}
	per := limit.per + 250*time.Millisecond // the first one may have taken longer to arrive than the last one
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.sent[op]
	for len(list) > 0 && now.Sub(list[0]) >= per {
		list = list[1:]
	}
	if len(list) >= limit.n {
		p.sent[op] = list
		return per - now.Sub(list[0])
	}
	if p.sent == nil {
		p.sent = map[int][]time.Time{}
	}
	p.sent[op] = append(list, now)
	return 0
}

type shard struct {
	c         *Client
	id, count int

	conn    atomic.Pointer[link] // nil until identified
	status  atomic.Value         // ConnectionStatus
	seq     atomic.Int64
	session string
	signIns atomic.Int64 // counts the sessions
	latency atomic.Int64
	beatAt  atomic.Int64
	pace    pace
	pingAt  atomic.Int64
	acked   atomic.Bool

	start    startup
	missing  []Snowflake // guilds the server has to tell about once more, because another program had the session before
	held     []heldFrame // what waits for them
	began    *time.Timer // gives up when the login takes too long
	started  sync.Once
	ready    chan struct{} // closed once the shard is ready for the first time
	sent     *presence     // what the server knows
	replayed int           // events since the connection is back
	healthy  bool          // the last connection got as far as Ready or Resume
	opened   bool          // it got through to the server
}

type heldFrame struct {
	frame
	buf *buffer
}

func newShard(c *Client, id, count int) *shard {
	s := &shard{c: c, id: id, count: count, ready: make(chan struct{})}
	s.status.Store(Status.Idle)
	return s
}

func (s *shard) is(status ConnectionStatus) { s.status.Store(status) }
func (s *shard) state() ConnectionStatus    { return s.status.Load().(ConnectionStatus) }

// notify tells handlers of WebSocketShardEvents.
func (s *shard) notify[H any](event WebSocketEvent[H], call func(H)) {
	if s.c.events.listening(event.event.info) {
		s.tell(func() { s.c.emit(event.event, call) })
	}
}

// closed comes after the status, so that everybody can see whether it is for good.
func (s *shard) closed(code websocket.StatusCode) {
	if code <= 0 { // it broke without a word
		code = websocket.StatusAbnormalClosure
	}
	if s.opened {
		s.notify(WebSocketShardEvents.Closed, two(int(code), s.id))
	}
}

func (s *shard) run(ctx context.Context, url string) error {
	defer s.is(Status.Disconnected)
	var wait backoff
	for {
		s.healthy, s.opened = false, false
		resuming := s.session != ""
		err := s.connect(ctx, url)
		if ctx.Err() != nil {
			s.is(Status.Disconnected)
			s.closed(websocket.StatusNormalClosure)
			return nil
		}
		s.is(Status.Reconnecting)
		var closed websocket.CloseError
		_ = errors.As(err, &closed)
		if resuming && closed.Code == closeAuthFailed { // the session belongs to another token
			closed.Code = closeInvalidSeq
		}
		switch closed.Code {
		case closeAuthFailed, closeInvalidShard, closeShardingRequired, closeInvalidVersion:
			s.is(Status.Disconnected)
			if closed.Code != closeShardingRequired || s.c.options.WS.ShardCount != 0 { // otherwise it starts again with more
				s.closed(closed.Code)
				if closed.Code == closeAuthFailed && !s.c.ReadyAt().IsZero() {
					s.tell(func() { s.c.emit(Events.Invalidated, func(h func()) { h() }) })
				}
			}
			return fmt.Errorf("fluxer: gateway refused the connection: %w", err)
		case closeNotAuthenticated, closeInvalidSeq:
			s.session = ""
		}
		// Reconnect at once after a healthy connection, then back off. A server that only refuses the old session is back.
		if s.healthy || resuming && s.session == "" {
			wait = 0
		}
		delay := wait.next(retryHint(err))
		s.c.log.Info("fluxer: connection lost", "shard", s.id, "error", err, "retry_in", delay)
		s.notify(WebSocketShardEvents.SocketError, two(err, s.id))
		s.closed(closed.Code)
		if !pause(ctx, delay) {
			return nil
		}
	}
}

// These are no IDs, so nothing else waits for handlers of the connection.
const (
	laneConnection = 1
	laneReady      = 2
)

// tell calls handlers without making the connection wait for them.
func (s *shard) tell(fn func()) { s.c.lanes.add(s.c, laneConnection, task{free: true, run: fn}) }

func (s *shard) connect(login context.Context, url string) error {
	if s.session != "" {
		s.is(Status.Resuming)
	} else {
		s.is(Status.Connecting)
	}
	o := &s.c.options.WS
	dialCtx, stop := context.WithTimeout(login, 30*time.Second)
	conn, _, err := websocket.Dial(dialCtx, url, &websocket.DialOptions{HTTPClient: s.c.REST.HTTP})
	stop()
	if err != nil {
		return err
	}
	s.opened = true
	l := &link{conn: conn}
	defer l.close()
	defer s.conn.Store(nil)
	conn.SetReadLimit(readLimit)

	ctx, cancel := context.WithCancelCause(context.WithoutCancel(login))
	defer cancel(nil)
	// Signing off ends the session, otherwise the bot would look online for a few more seconds.
	defer context.AfterFunc(login, func() {
		defer time.AfterFunc(goodbye, func() { cancel(nil) }).Stop()
		code := websocket.StatusNormalClosure
		if o.UpdateSessionInfo != nil { // somebody wants to go on later
			code = 4000
		}
		_ = conn.Close(code, "")
		cancel(nil)
	})()
	broken := func(err error) error {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return cause
		}
		return err
	}

	buf := buffers.Get().(*buffer)
	defer func() { buf.release() }()
	silent := time.AfterFunc(orElse(o.HelloTimeout, 20*time.Second), func() { cancel(errNoHello) })
	hello, err := l.read(ctx, buf)
	silent.Stop()
	if err != nil {
		return broken(err)
	}
	var h struct {
		Interval int `json:"heartbeat_interval"`
	}
	if err := jsonv2.Unmarshal(hello.Data, &h); err != nil || hello.Op != opHello || h.Interval <= 0 {
		return errors.New("fluxer: no valid hello from the gateway")
	}
	s.notify(WebSocketShardEvents.Hello, one(s.id))
	s.replayed = 0
	if err := s.login(ctx, l); err != nil {
		return broken(err)
	}
	s.began = time.AfterFunc(orElse(o.ReadyTimeout, time.Minute), func() { cancel(errNotReady) })
	defer s.began.Stop()
	s.acked.Store(true)
	go s.heartbeat(ctx, cancel, l, time.Duration(h.Interval)*time.Millisecond)

	for {
		f, err := l.read(ctx, buf)
		if err != nil {
			return broken(err)
		}
		switch f.Op {
		case opDispatch:
			taken, err := s.dispatch(ctx, l, f, buf)
			if err != nil {
				return err
			}
			s.seq.Store(f.Seq) // only now, otherwise a resume would skip an event that found no room
			if taken {
				buf = buffers.Get().(*buffer)
			}
		case opHeartbeat:
			if err := s.beat(ctx, l); err != nil {
				return err
			}
		case opHeartbeatACK:
			s.acked.Store(true)
			if at := s.beatAt.Swap(0); at != 0 {
				now := time.Now()
				s.pingAt.Store(at)
				s.latency.Store(now.UnixNano() - at)
				s.notify(WebSocketShardEvents.HeartbeatComplete, two(HeartbeatStats{time.Unix(0, at), now, time.Duration(now.UnixNano() - at)}, s.id))
			}
		case opGatewayError:
			ge := &GatewayError{}
			if err := jsonv2.Unmarshal(f.Data, ge); err != nil {
				return fmt.Errorf("fluxer: read gateway error: %w", err)
			}
			s.c.emitWatchers(eventError, one[error](ge)) // at once: an event that comes right after it may depend on it
			s.tell(func() { s.c.emitHandlers(eventError, one[error](ge), s.c.lanes.handle) })
		case opReconnect:
			return errReconnect
		case opInvalidSession:
			if string(f.Data) != "true" { // true: the session can still be resumed
				s.session = ""
			}
			return errInvalidSession
		}
		s.checkReady()
		if err := s.release(ctx, l); err != nil {
			return err
		}
	}
}

func orElse(d, otherwise time.Duration) time.Duration {
	switch {
	case d == 0:
		return otherwise
	case d < 0: // never
		return math.MaxInt64
	}
	return d
}

func (s *shard) login(ctx context.Context, l *link) error {
	s.c.debug("signing in", "shard", s.id, "resume", s.session != "", "compressed", l.zip != nil)
	if s.session != "" {
		return l.send(ctx, opResume, resume{s.c.token, s.session, s.seq.Load()}, true)
	}
	s.is(Status.Identifying)
	s.sent = s.c.presences.of(s.id)
	id := identify{Token: s.c.token, Properties: identifyProps{runtime.GOOS, "fluxergo", "fluxergo", true}, Flags: identifyFlags | s.c.options.WS.Flags, Presence: s.sent, Ignored: s.c.options.Intents.ignored(), Guild: s.c.options.WS.InitialGuild}
	if s.count > 1 {
		id.Shard = &[2]int{s.id, s.count}
	}
	return l.send(ctx, opIdentify, id, true)
}

// command sends something other than a heartbeat.
func (s *shard) command(ctx context.Context, op int, data any) error {
	if s.conn.Load() == nil {
		return ErrNotConnected
	}
	if err := ctx.Err(); err != nil {
		return err // without using up a turn
	}
	own := &s.pace
	if commandLimits[op].account {
		own = &s.c.pace
	}
	if err := own.wait(ctx, op); err != nil {
		return err
	}
	if err := s.pace.wait(ctx, allCommands); err != nil {
		return err
	}
	l := s.conn.Load() // it may be another one by now
	if l == nil {
		return ErrNotConnected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The connection closes when the context of a write ends, so a write gets some more time once whoever asked is gone.
	write, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(10*time.Second, stop) })()
	return l.write(write, op, data)
}

func (s *shard) beat(ctx context.Context, l *link) error {
	s.beatAt.Store(time.Now().UnixNano())
	return l.write(ctx, opHeartbeat, s.seq.Load())
}

func (s *shard) heartbeat(ctx context.Context, cancel context.CancelCauseFunc, l *link, interval time.Duration) {
	t := time.NewTimer(rand.N(interval)) // jitter, so that many bots don't beat in sync
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !s.acked.Swap(false) {
			cancel(errNoACK)
			return
		}
		if err := s.beat(ctx, l); err != nil {
			cancel(err)
			return
		}
		t.Reset(interval)
	}
}

// taken means: buf now belongs to the task.
func (s *shard) dispatch(ctx context.Context, l *link, f frame, buf *buffer) (taken bool, err error) {
	c := s.c
	defer func() {
		if r := recover(); r != nil {
			c.panicked(string(f.Type), r)
			if string(f.Type) == "READY" { // nothing works without it
				s.session, err = "", errNotReady
			}
		}
	}()
	if s.missing != nil { // first the guilds, then what has happened there
		switch string(f.Type) {
		case "READY", "RESUMED":
		case "GUILD_SYNC":
			if s.start.loaded(f.Data) {
				c.loadGuild(f.Data)
				return false, nil
			}
		default:
			s.held = append(s.held, heldFrame{f, buf})
			return true, nil
		}
	}
	if raw := WebSocketShardEvents.Dispatch.event; c.events.listening(raw.info) {
		packet := &RawPacket{Op: f.Op, T: string(f.Type), S: f.Seq, D: bytes.Clone(f.Data)}
		c.emitWatchers(raw, two(packet, s.id))
		if c.events.handlers[raw.info.id].Any() {
			if err := c.lanes.push(ctx, c, laneKey(f), task{run: func() { c.emitHandlers(raw, two(packet, s.id), c.lanes.handle) }}); err != nil {
				return false, err
			}
		}
	}
	switch string(f.Type) {
	case "READY":
		s.seq.Store(f.Seq) // onReady already reports it
		return false, s.onReady(ctx, l, f.Data)
	case "RESUMED":
		return false, s.onResumed(ctx, l)
	case "GUILD_CREATE":
		if s.start.loaded(f.Data) {
			c.loadGuild(f.Data) // immediately: ClientReady handlers see the cache
			return false, nil
		}
	}
	s.replayed++
	ev := eventByName[string(f.Type)]
	if ev == nil || !c.wants(f) {
		return false, nil
	}
	ev = c.outage(ev, f.Data)
	if c.events.watchers[ev.id].Any() {
		ev.wake(c, f.Data) // not through the lanes: WaitFor may block inside handlers
	}
	if !c.events.handlers[ev.id].Any() && !c.needs(ev, f.Data) {
		return false, nil // nobody is listening: neither decode nor enqueue
	}
	if err := c.lanes.push(ctx, c, laneKey(f), task{ev: ev, buf: buf, data: f.Data}); err != nil {
		return false, err
	}
	return true, nil
}

// release continues with the events that had to wait.
func (s *shard) release(ctx context.Context, l *link) error {
	for s.missing == nil && len(s.held) > 0 {
		h := s.held[0]
		s.held = s.held[1:]
		taken, err := s.dispatch(ctx, l, h.frame, h.buf)
		if err != nil {
			return err
		}
		if !taken {
			h.buf.release()
		}
	}
	return nil
}

func (c *Client) runTask(t task) {
	defer func() {
		if r := recover(); r != nil {
			where := "the background"
			if t.ev != nil {
				where = t.ev.name
			}
			c.panicked(where, r)
		}
	}()
	if t.run != nil {
		t.run()
		return
	}
	t.ev.handle(c, t.data)
	t.buf.release()
}

// --- Startup ---

// Holds back Ready until the initial guilds are loaded (like discord.js).
type startup struct {
	waiting  bool
	resumed  bool // goes on where another program has stopped
	account  *AccountState
	pending  map[int64]bool
	deadline time.Time
}

func (s *shard) onReady(ctx context.Context, l *link, data []byte) error {
	var r struct {
		SessionID string     `json:"session_id"`
		User      Account    `json:"user"`
		Guilds    []RawJSON  `json:"guilds"`
		DMs       []*Channel `json:"private_channels"`
		Latitude  string     `json:"latitude"`
		Longitude string     `json:"longitude"`
	}
	if err := jsonv2.Unmarshal(data, &r, s.c.REST.DecodeOptions()); err != nil {
		return fmt.Errorf("fluxer: read READY: %w", err)
	}
	if r.Latitude != "" && r.Longitude != "" {
		s.c.place.Store(&[2]string{r.Latitude, r.Longitude})
	}
	s.began.Stop()
	s.is(Status.WaitingForGuilds)
	s.session, s.missing = r.SessionID, nil
	s.c.setUser(&r.User)
	s.conn.Store(l)
	s.signIns.Add(1)
	s.start = startup{waiting: true, pending: make(map[int64]bool), deadline: time.Now().Add(orElse(s.c.options.WaitGuildTimeout, 15*time.Second))}
	if s.c.options.UserAccount {
		s.start.account = s.c.accountState(data)
	}
	for _, ch := range r.DMs {
		ch.bind(s.c)
	}
	s.c.cache.putChannels(r.DMs...)
	if s.id == 0 { // direct messages belong to it
		if err := s.c.lanes.push(ctx, s.c, 0, task{run: s.c.calls.reset}); err != nil {
			return err
		}
	}
	for _, data := range r.Guilds {
		var id []byte
		inline := false // for user accounts the data is already here
		members(data, func(name, v []byte) {
			switch string(name) {
			case "id":
				id = unquote(v)
			case "properties":
				inline = true
			}
		})
		if inline {
			s.c.loadGuild(data)
		} else if s.c.options.Intents.guilds() { // bots receive one GUILD_CREATE per guild afterwards
			s.start.pending[number(id)] = true
		}
	}
	if len(s.start.pending) > 0 {
		// The heartbeat reply wakes the read loop in case a guild never arrives.
		time.AfterFunc(time.Until(s.start.deadline), func() { _ = s.beat(ctx, l) })
	}
	// Something may have changed in the meantime, and for user accounts the stored status would win.
	if now := s.c.presences.of(s.id); now != nil && (now != s.sent || s.c.options.UserAccount) {
		if err := l.write(ctx, opPresence, now); err != nil {
			return err
		}
	}
	return s.beat(ctx, l) // measure right away, otherwise Ping would start at 0
}

func (s *shard) onResumed(ctx context.Context, l *link) error {
	s.began.Stop()
	s.healthy = true
	s.conn.Store(l)
	s.c.debug("resumed", "shard", s.id, "replayed", s.replayed+len(s.held))
	s.notify(WebSocketShardEvents.Resumed, one(s.id))
	if s.missing != nil {
		return s.askForGuilds(ctx, l)
	}
	s.is(Status.Ready)
	s.started.Do(func() { close(s.ready) })
	return s.beat(ctx, l)
}

// askForGuilds: a session that goes on does not tell again which guilds there are.
func (s *shard) askForGuilds(ctx context.Context, l *link) error {
	s.is(Status.WaitingForGuilds)
	s.start = startup{waiting: true, resumed: true, pending: make(map[int64]bool), deadline: time.Now().Add(orElse(s.c.options.WaitGuildTimeout, 15*time.Second))}
	for ids := range slices.Chunk(s.missing, 300) { // a command may have 16 KB
		ask := make(map[Snowflake]Subscription, len(ids))
		for _, id := range ids {
			ask[id] = Subscription{Sync: new(true)}
			s.start.pending[number([]byte(id))] = true
		}
		if err := l.write(ctx, opSubscribe, map[string]any{"subscriptions": ask}); err != nil {
			return err
		}
	}
	time.AfterFunc(time.Until(s.start.deadline), func() { _ = s.beat(ctx, l) })
	return s.beat(ctx, l)
}

func (s *startup) loaded(data []byte) bool {
	if len(s.pending) == 0 {
		return false
	}
	var id int64
	members(data, func(name, v []byte) {
		if string(name) == "id" {
			id = number(unquote(v))
		}
	})
	was := s.pending[id]
	delete(s.pending, id)
	return was
}

func (s *shard) checkReady() {
	if !s.start.waiting || len(s.start.pending) > 0 && time.Now().Before(s.start.deadline) {
		return
	}
	s.start.waiting = false
	s.healthy = true
	s.is(Status.Ready)
	if s.start.resumed {
		s.missing = nil
		s.started.Do(func() { close(s.ready) })
		return
	}
	account := s.start.account
	var missing []Snowflake
	for id := range s.start.pending {
		missing = append(missing, Snowflake(strconv.FormatInt(id, 10)))
	}
	if account != nil {
		s.tell(func() { s.c.emit(Events.AccountReady, one(account)) })
	}
	s.notify(WebSocketShardEvents.Ready, two(missing, s.id))
	s.started.Do(func() { close(s.ready) })
}

var retryAfterReason = regexp.MustCompile(`retry after (\d+)s`)

// Close 4008 only states the wait time in its text.
func retryHint(err error) time.Duration {
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return 0
	}
	m := retryAfterReason.FindStringSubmatch(ce.Reason)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return time.Duration(n) * time.Second
}
