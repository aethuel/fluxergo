package fluxer

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"runtime"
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
const identifyFlags = 1<<2 /* CHANNEL_THREADS */ | 1<<4 /* STAGE_CHANNELS */

const (
	startupTimeout = 15 * time.Second
	goodbye        = time.Second
	readLimit      = 64 << 20 // GUILD_CREATE of large guilds is far above the default limit
)

var (
	// ErrNotConnected: there is currently no gateway connection.
	ErrNotConnected = errors.New("fluxer: not connected to the gateway")
	// ErrAlreadyRunning: Login is already running for this client.
	ErrAlreadyRunning = errors.New("fluxer: client is already logged in")

	errReconnect      = errors.New("fluxer: gateway requested a reconnect")
	errInvalidSession = errors.New("fluxer: invalid session")
	errNoACK          = errors.New("fluxer: gateway stopped responding")
)

// GatewayError is sent when the gateway rejects a request. The connection stays open.
type GatewayError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *GatewayError) Error() string {
	return "fluxer: gateway: " + e.Code + ": " + e.Message
}

type outFrame struct {
	Op   int `json:"op"`
	Data any `json:"d"`
}

type identify struct {
	Token      string        `json:"token"`
	Properties identifyProps `json:"properties"`
	Flags      int           `json:"flags"`
	Shard      *[2]int       `json:"shard,omitzero"`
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

type buffer struct{ bytes.Buffer }

var buffers = sync.Pool{New: func() any { return new(buffer) }}

func (b *buffer) release() {
	if b.Cap() <= 1<<20 { // don't hold on to single huge buffers
		buffers.Put(b)
	}
}

type shard struct {
	c         *Client
	id, count int

	conn    atomic.Pointer[websocket.Conn] // nil until identified
	seq     atomic.Int64
	session string
	latency atomic.Int64
	beatAt  atomic.Int64
	acked   atomic.Bool

	start   startup
	started sync.Once
	ready   chan *Ready // exactly one value once the shard is ready for the first time
	healthy bool        // the last connection got as far as Ready or Resume
}

func newShard(c *Client, id, count int) *shard {
	return &shard{c: c, id: id, count: count, ready: make(chan *Ready, 1)}
}

func (s *shard) run(ctx context.Context, url string) error {
	var wait backoff
	for {
		s.healthy = false
		err := s.connect(ctx, url)
		if ctx.Err() != nil {
			return nil
		}
		switch websocket.CloseStatus(err) {
		case closeAuthFailed, closeInvalidShard, closeShardingRequired, closeInvalidVersion:
			return fmt.Errorf("fluxer: gateway refused the connection: %w", err)
		case closeNotAuthenticated, closeInvalidSeq, closeSessionTimeout:
			s.session = ""
		}
		// Reconnect at once after a healthy connection, then back off.
		if s.healthy {
			wait = 0
		}
		delay := wait.next(retryHint(err))

		s.c.log.Info("fluxer: connection lost", "shard", s.id, "error", err, "retry_in", delay)
		s.c.emit(Events.ShardDisconnect, &ShardDisconnect{Shard: s.id, Err: err})
		if !pause(ctx, delay) {
			return nil
		}
	}
}

func (s *shard) connect(login context.Context, url string) error {
	dialCtx, stop := context.WithTimeout(login, 30*time.Second)
	conn, _, err := websocket.Dial(dialCtx, url, &websocket.DialOptions{HTTPClient: s.c.REST.HTTP})
	stop()
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseNow() }()
	defer s.conn.Store(nil)
	conn.SetReadLimit(readLimit)

	ctx, cancel := context.WithCancelCause(context.WithoutCancel(login))
	defer cancel(nil)
	// Signing off ends the session, otherwise the bot would look online for a few more seconds.
	defer context.AfterFunc(login, func() {
		defer time.AfterFunc(goodbye, func() { cancel(nil) }).Stop()
		_ = conn.Close(websocket.StatusNormalClosure, "")
		cancel(nil)
	})()

	buf := buffers.Get().(*buffer)
	defer func() { buf.release() }()
	hello, err := read(ctx, conn, buf)
	if err != nil {
		return err
	}
	var h struct {
		Interval int `json:"heartbeat_interval"`
	}
	if err := jsonv2.Unmarshal(hello.Data, &h); err != nil || hello.Op != opHello || h.Interval <= 0 {
		return errors.New("fluxer: no valid hello from the gateway")
	}
	if err := s.login(ctx, conn); err != nil {
		return err
	}
	s.acked.Store(true)
	go s.heartbeat(ctx, cancel, conn, time.Duration(h.Interval)*time.Millisecond)

	for {
		f, err := read(ctx, conn, buf)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
				return cause
			}
			return err
		}
		switch f.Op {
		case opDispatch:
			taken, err := s.dispatch(ctx, conn, f, buf)
			if err != nil {
				return err
			}
			s.seq.Store(f.Seq) // only now, otherwise a resume would skip an event that found no room
			if taken {
				buf = buffers.Get().(*buffer)
			}
		case opHeartbeat:
			if err := s.beat(ctx, conn); err != nil {
				return err
			}
		case opHeartbeatACK:
			s.acked.Store(true)
			if at := s.beatAt.Swap(0); at != 0 {
				s.latency.Store(time.Now().UnixNano() - at)
			}
		case opGatewayError:
			ge := &GatewayError{}
			if err := jsonv2.Unmarshal(f.Data, ge); err != nil {
				return fmt.Errorf("fluxer: read gateway error: %w", err)
			}
			s.c.emit(eventError, error(ge))
		case opReconnect:
			return errReconnect
		case opInvalidSession:
			if string(f.Data) != "true" { // true: the session can still be resumed
				s.session = ""
			}
			return errInvalidSession
		}
		s.checkReady()
	}
}

func read(ctx context.Context, conn *websocket.Conn, buf *buffer) (frame, error) {
	_, r, err := conn.Reader(ctx)
	if err != nil {
		return frame{}, err
	}
	buf.Reset()
	if _, err := buf.ReadFrom(r); err != nil {
		return frame{}, err
	}
	return parseFrame(buf.Bytes())
}

func write(ctx context.Context, conn *websocket.Conn, op int, data any) error {
	b, err := jsonv2.Marshal(outFrame{op, data})
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, b)
}

func (s *shard) login(ctx context.Context, conn *websocket.Conn) error {
	if s.session != "" {
		return write(ctx, conn, opResume, resume{s.c.token, s.session, s.seq.Load()})
	}
	id := identify{Token: s.c.token, Properties: identifyProps{runtime.GOOS, "fluxergo", "fluxergo", true}, Flags: identifyFlags}
	if s.count > 1 {
		id.Shard = &[2]int{s.id, s.count}
	}
	return write(ctx, conn, opIdentify, id)
}

func (s *shard) beat(ctx context.Context, conn *websocket.Conn) error {
	s.beatAt.Store(time.Now().UnixNano())
	return write(ctx, conn, opHeartbeat, s.seq.Load())
}

func (s *shard) heartbeat(ctx context.Context, cancel context.CancelCauseFunc, conn *websocket.Conn, interval time.Duration) {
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
		if err := s.beat(ctx, conn); err != nil {
			cancel(err)
			return
		}
		t.Reset(interval)
	}
}

// taken means: buf now belongs to the task.
func (s *shard) dispatch(ctx context.Context, conn *websocket.Conn, f frame, buf *buffer) (taken bool, err error) {
	c := s.c
	if c.events.has(Events.Raw.info.id) {
		raw := &RawEvent{Shard: s.id, Type: string(f.Type), Data: bytes.Clone(f.Data)}
		if err := c.lanes.push(ctx, c, laneKey(f), task{run: func() { c.emit(Events.Raw, raw) }}); err != nil {
			return false, err
		}
	}
	switch string(f.Type) {
	case "READY":
		s.seq.Store(f.Seq) // onReady already reports it
		return false, s.onReady(ctx, conn, f.Data)
	case "RESUMED":
		s.healthy = true
		s.conn.Store(conn)
		info := &ShardReady{Shard: s.id}
		return false, c.lanes.push(ctx, c, 0, task{run: func() { c.emit(Events.ShardResume, info) }})
	case "GUILD_CREATE":
		if s.start.loaded(f.Data) {
			c.loadGuild(f.Data) // immediately: Ready handlers see the cache
			return false, nil
		}
	}
	ev := eventByName[string(f.Type)]
	if ev == nil {
		return false, nil
	}
	if load(&c.events.waiters[ev.id]) != nil {
		ev.wake(c, f.Data) // not through the lanes: WaitFor may block inside handlers
	}
	if !c.events.has(ev.id) && !c.needs(ev) {
		return false, nil // nobody is listening: neither decode nor enqueue
	}
	if err := c.lanes.push(ctx, c, laneKey(f), task{ev: ev, buf: buf, data: f.Data}); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) runTask(t task) {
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
	ready    *Ready
	pending  map[int64]bool
	deadline time.Time
}

func (s *shard) onReady(ctx context.Context, conn *websocket.Conn, data []byte) error {
	var r struct {
		SessionID string     `json:"session_id"`
		User      User       `json:"user"`
		Guilds    []RawJSON  `json:"guilds"`
		DMs       []*Channel `json:"private_channels"`
	}
	if err := jsonv2.Unmarshal(data, &r, s.c.REST.DecodeOptions()); err != nil {
		return fmt.Errorf("fluxer: read READY: %w", err)
	}
	s.session = r.SessionID
	s.c.user.Store(&r.User)
	s.conn.Store(conn)
	ready := &Ready{User: r.User}
	for _, ch := range r.DMs {
		ch.bind(s.c)
		if s.c.cache.has(CacheChannels) {
			s.c.cache.putChannels(ch)
		}
		s.c.observe(ch)
	}
	s.start = startup{ready: ready, pending: make(map[int64]bool), deadline: time.Now().Add(startupTimeout)}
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
		ready.Guilds = append(ready.Guilds, &ReadyGuild{Snowflake(id)})
		if inline {
			s.c.loadGuild(data)
		} else { // bots receive one GUILD_CREATE per guild afterwards
			s.start.pending[number(id)] = true
		}
	}
	if len(s.start.pending) > 0 {
		// The heartbeat reply wakes the read loop in case a guild never arrives.
		time.AfterFunc(startupTimeout, func() { _ = s.beat(ctx, conn) })
	}
	if p := s.c.presence.Load(); p != nil { // new session: set the status again
		if err := write(ctx, conn, opPresence, p); err != nil {
			return err
		}
	}
	return s.beat(ctx, conn) // measure right away, otherwise Latency would start at 0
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
	r := s.start.ready
	if r == nil || len(s.start.pending) > 0 && time.Now().Before(s.start.deadline) {
		return
	}
	s.start.ready = nil
	s.healthy = true
	info := &ShardReady{Shard: s.id, Guilds: len(r.Guilds)}
	_ = s.c.lanes.push(context.Background(), s.c, 0, task{run: func() { s.c.emit(Events.ShardReady, info) }})
	s.started.Do(func() { s.ready <- r })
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
