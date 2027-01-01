package fluxer

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/aethuel/fluxergo/internal/listeners"
)

// ShardingManagerOptions change how a ShardingManager starts the programs. All of them are optional.
type ShardingManagerOptions struct {
	Token       string   // the programs find it in the environment as FLUXER_TOKEN; also needed if TotalShards is not set
	Instance    string   // like ClientOptions.Instance, to ask for the number of shards
	TotalShards int      // without it as many as the server recommends
	ShardList   []int    // only these, if other computers have the rest
	ShardArgs   []string // passed on to the programs
	NoRespawn   bool     // does not start a program again that has ended
	Silent      bool     // does not show what the programs print
}

// ShardingManager starts a bot several times, each with some of the guilds, and starts those again that end. Only bots in many
// thousands of guilds need it: a single program can handle several shards, too.
type ShardingManager struct {
	file    string
	options ShardingManagerOptions
	secret  string

	mu        sync.Mutex
	shards    Collection[*Shard]
	total     int
	onCreate  handlers[func(*Shard)]
	preparing sync.Mutex
	listener  net.Listener
	users     int // who still needs the listener, it closes after the last one
	running   sync.WaitGroup
}

// NewShardingManager creates a manager for a program, for example "./bot". With "" it starts itself again, then
// client.Shard == nil tells which one is the manager.
func NewShardingManager(file string, options ...ShardingManagerOptions) *ShardingManager {
	return &ShardingManager{file: file, options: first(options), secret: rand.Text()}
}

// Shards are the programs that were started.
func (m *ShardingManager) Shards() Collection[*Shard] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.shards)
}

// TotalShards is into how many parts the bot is split, 0 before Spawn.
func (m *ShardingManager) TotalShards() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total
}

// OnShardCreate calls fn for every shard before it is started.
func (m *ShardingManager) OnShardCreate(fn func(shard *Shard)) (off func()) {
	return m.onCreate.add(fn)
}

// MultipleShardSpawnOptions change how Spawn starts the programs.
type MultipleShardSpawnOptions struct {
	Delay   time.Duration // between two of them, without it 5.5 seconds, a negative one for none
	Timeout time.Duration // how long to wait until one is ready, without it 30 seconds, a negative one for any time
}

// Spawn starts the programs one after another, each as soon as the one before is ready. They run until ctx ends, see Wait.
func (m *ShardingManager) Spawn(ctx context.Context, options ...MultipleShardSpawnOptions) error {
	o := first(options)
	if len(m.Shards()) > 0 {
		return errors.New("fluxer: the shards are already running")
	}
	if err := m.prepare(ctx); err != nil {
		return err
	}
	defer m.release()
	ids := m.options.ShardList
	if len(ids) == 0 {
		for id := range m.TotalShards() {
			ids = append(ids, id)
		}
	}
	for i, id := range ids {
		if i > 0 && !pause(ctx, gap(o.Delay, 5500*time.Millisecond)) {
			return ctx.Err()
		}
		if err := m.CreateShard(id).Spawn(ctx, o.Timeout); err != nil {
			return err
		}
	}
	return nil
}

// CreateShard adds a shard without starting it, if ShardingManager.Spawn should not start all of them:
// manager.CreateShard(3).Spawn(ctx). Without an ID it gets the next number.
func (m *ShardingManager) CreateShard(id ...int) *Shard {
	m.mu.Lock()
	s := &Shard{ID: len(m.shards), Manager: m}
	if len(id) > 0 {
		s.ID = id[0]
	}
	m.shards = append(m.shards, s)
	m.mu.Unlock()
	m.onCreate.tell(one(s))
	return s
}

// prepare finds out how many shards there are, once, and lets the programs report until release.
func (m *ShardingManager) prepare(ctx context.Context) error {
	m.preparing.Lock()
	defer m.preparing.Unlock()
	if m.listener != nil {
		m.users++
		return nil
	}
	total := cmp.Or(m.TotalShards(), m.options.TotalShards)
	if total <= 0 {
		n, err := FetchRecommendedShardCount(ctx, m.options.Token, FetchRecommendedShardCountOptions{Instance: m.options.Instance})
		if err != nil {
			return err
		}
		total = n
	}
	if err := m.listen(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.total, m.users = total, 1
	return nil
}

func (m *ShardingManager) release() {
	m.preparing.Lock()
	defer m.preparing.Unlock()
	if m.users--; m.users == 0 {
		_ = m.listener.Close()
		m.listener = nil
	}
}

// gap: without a pause, a negative one is none.
func gap(d, otherwise time.Duration) time.Duration {
	if d == 0 {
		return otherwise
	}
	return max(d, 0)
}

// Wait waits until all programs have ended, which is some time after the ctx of Spawn.
func (m *ShardingManager) Wait() { m.running.Wait() }

func (m *ShardingManager) listen(ctx context.Context) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("fluxer: sharding manager: %w", err)
	}
	m.listener = l
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go m.accept(newShardPipe(conn))
		}
	}()
	return nil
}

func (m *ShardingManager) accept(p *shardPipe) {
	_ = p.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	hello, err := p.receive()
	_ = p.conn.SetReadDeadline(time.Time{})
	var s *Shard
	if err == nil && hello.Shard != nil && subtle.ConstantTimeCompare([]byte(hello.Secret), []byte(m.secret)) == 1 {
		s = m.Shards().Find(func(s *Shard) bool { return s.ID == *hello.Shard })
	}
	if s == nil { // some other program on this computer
		_ = p.conn.Close()
		return
	}
	s.mu.Lock()
	s.pipe = p
	s.mu.Unlock()
	p.listen(func(q shardMessage) { s.handle(p, q) })
}

// each asks all programs, or only one.
func (m *ShardingManager) each(ctx context.Context, q shardMessage) ([]RawJSON, error) {
	all := m.Shards()
	if q.Shard != nil {
		if all = all.Filter(func(s *Shard) bool { return s.ID == *q.Shard }); len(all) == 0 {
			return nil, fmt.Errorf("fluxer: there is no shard %d", *q.Shard)
		}
	} else if want := len(m.options.ShardList); len(all) == 0 || want > 0 && len(all) < want || want == 0 && len(all) < m.TotalShards() {
		return nil, errors.New("fluxer: the shards are still starting")
	}
	out, failed := make([]RawJSON, len(all)), make([]error, len(all))
	var wg sync.WaitGroup
	for i, s := range all {
		wg.Go(func() {
			out[i], failed[i] = s.connection().ask(ctx, shardMessage{Kind: q.Kind, Name: q.Name, Data: q.Data})
		})
	}
	wg.Wait()
	return out, errors.Join(failed...)
}

func (m *ShardingManager) collect[T any](ctx context.Context, q shardMessage) ([]T, error) {
	list, err := m.each(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(list))
	for i, data := range list {
		if err := jsonv2.Unmarshal(data, &out[i], durations); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Broadcast sends any data to all programs, see ShardClientUtil.OnMessage.
func (m *ShardingManager) Broadcast(message any) error {
	var failed []error
	for _, s := range m.Shards() {
		failed = append(failed, s.Send(message))
	}
	return errors.Join(failed...)
}

// BroadcastEval calls a function in all programs and returns what they answer, see NewShardEval.
func (m *ShardingManager) BroadcastEval[C, R any](ctx context.Context, fn *ShardEval[C, R], options ...BroadcastEvalOptions[C]) ([]R, error) {
	q, err := fn.message(options)
	if err != nil {
		return nil, err
	}
	return m.collect[R](ctx, q)
}

// FetchClientValues asks all programs for a value of their client, see ShardClientUtil.FetchClientValues.
func (m *ShardingManager) FetchClientValues[T any](ctx context.Context, property string, shard ...int) ([]T, error) {
	return m.collect[T](ctx, shardMessage{Kind: kindFetch, Name: property, Shard: optional(shard)})
}

// MultipleShardRespawnOptions change how RespawnAll restarts the programs.
type MultipleShardRespawnOptions struct {
	ShardDelay   time.Duration // between two of them, without it 5 seconds, a negative one for none
	RespawnDelay time.Duration // between the end and the start of one, without it half a second
	Timeout      time.Duration // how long to wait until one is ready, without it 30 seconds
}

// RespawnAll restarts the programs one after another, so that only a part of the bot is away at any time.
func (m *ShardingManager) RespawnAll(ctx context.Context, options ...MultipleShardRespawnOptions) error {
	o := first(options)
	for i, s := range m.Shards() {
		if i > 0 && !pause(ctx, gap(o.ShardDelay, 5*time.Second)) {
			return ctx.Err()
		}
		if err := s.Respawn(ctx, ShardRespawnOptions{Delay: o.RespawnDelay, Timeout: o.Timeout}); err != nil {
			return err
		}
	}
	return nil
}

// --- A single program ---

// Shard is one of the programs of a ShardingManager.
type Shard struct {
	ID      int
	Manager *ShardingManager

	mu     sync.Mutex
	life   context.Context // the ctx of Spawn
	leave  func() bool     // forgets that the listener is needed until life ends
	cmd    *exec.Cmd
	pipe   *shardPipe
	ready  bool
	wake   chan struct{} // closed once it is ready
	exited chan struct{} // closed once it has ended
	killed bool          // on purpose, so it does not start again
	tries  backoff
	rest   context.CancelFunc // ends the pause before the next start, which then does not happen

	onSpawn, onReady, onDisconnect, onResume handlers[func()]
	onDeath, onError                         handlers[func(error)]
	onMessage                                handlers[func(RawJSON)]
}

// handlers are for programs that talk to each other. The next message does not wait for one that takes long: it may contain the
// answer the handler is waiting for.
type handlers[H any] struct{ list listeners.List }

func (h *handlers[H]) add(fn H) (off func()) { return h.list.Add(fn, false) }

func (h *handlers[H]) tell(call func(H)) {
	for _, l := range h.list.All() {
		listeners.Call(func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("fluxer: panic in event handler", "event", "shard", "panic", r, "stack", string(debug.Stack()))
				}
			}()
			call(l.Fn.(H))
		})
	}
}

func noValue(fn func()) { fn() }

// ErrShardNotReady: a program was started, but it did not connect in time. It keeps trying.
var ErrShardNotReady = errors.New("fluxer: the shard was not ready in time")

// Ready reports whether the program is connected to Fluxer.
func (s *Shard) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready
}

// Process is the running program, nil if there is none.
func (s *Shard) Process() *os.Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil {
		return nil
	}
	return s.cmd.Process
}

func (s *Shard) connection() *shardPipe {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pipe
}

// lifetime is the ctx of Spawn.
func (s *Shard) lifetime() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.life
}

const stopTime = 10 * time.Second // then it is killed

// Spawn starts the program and waits until it is ready, without a timeout 30 seconds. It runs until ctx ends. ShardingManager.Spawn
// does this by itself.
func (s *Shard) Spawn(ctx context.Context, timeout ...time.Duration) error {
	return s.spawn(ctx, nil, first(timeout))
}

// spawn starts it again under the ctx from before with planned, and not at all if planned has ended.
func (s *Shard) spawn(ctx, planned context.Context, timeout time.Duration) error {
	m := s.Manager
	if err := m.prepare(ctx); err != nil {
		return err
	}
	release, address := m.release, m.listener.Addr().String()
	defer func() { release() }()
	file := m.file
	if file == "" {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		file = self
	}
	s.mu.Lock()
	if planned != nil && planned.Err() != nil {
		s.mu.Unlock()
		return nil
	}
	if s.cmd != nil {
		s.mu.Unlock()
		return fmt.Errorf("fluxer: shard %d is already running", s.ID)
	}
	if s.rest != nil {
		s.rest()
	}
	if planned == nil || s.life == nil {
		if s.leave != nil && s.leave() {
			m.release()
		}
		s.life, s.leave = ctx, context.AfterFunc(ctx, m.release) // it may start again until then
		release = func() {}
	}
	cmd := exec.CommandContext(s.life, file, m.options.ShardArgs...)
	cmd.Env = append(os.Environ(), envManager+"="+address, envSecret+"="+m.secret,
		envShards+"="+strconv.Itoa(s.ID), envShardCount+"="+strconv.Itoa(m.TotalShards()))
	if m.options.Token != "" {
		cmd.Env = append(cmd.Env, envToken+"="+m.options.Token)
	}
	if !m.options.Silent {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	}
	cmd.Cancel = func() error { // lets it sign off first
		if s.connection().send(shardMessage{Kind: kindStop}) != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = stopTime
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("fluxer: shard %d: %w", s.ID, err)
	}
	ready, exited := make(chan struct{}), make(chan struct{})
	s.cmd, s.ready, s.wake, s.exited, s.killed = cmd, false, ready, exited, false
	s.mu.Unlock()
	m.running.Add(1)
	go func() {
		defer m.running.Done()
		err := cmd.Wait()
		s.ended(err, timeout)
	}()
	s.onSpawn.tell(noValue)

	select {
	case <-ready:
		return nil
	case <-exited:
		return fmt.Errorf("fluxer: shard %d ended before it was ready", s.ID)
	case <-time.After(orElse(timeout, 30*time.Second)):
		return ErrShardNotReady
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Shard) ended(err error, timeout time.Duration) {
	s.mu.Lock()
	life, again := s.life, !s.killed && !s.Manager.options.NoRespawn
	if s.ready {
		s.tries = 0
	}
	delay := s.tries.next(0)
	s.cmd, s.pipe, s.ready, s.wake = nil, nil, false, nil
	close(s.exited)
	planned, rest := context.WithCancel(life)
	s.rest = rest
	s.mu.Unlock()
	s.onDeath.tell(one(err))
	if !again || life.Err() != nil {
		rest()
		return
	}
	s.Manager.running.Go(func() {
		defer rest()
		if !pause(planned, delay) {
			return
		}
		if err := s.spawn(life, planned, timeout); err != nil && life.Err() == nil && !errors.Is(err, ErrShardNotReady) {
			s.onError.tell(one(err))
		}
	})
}

// Kill ends the program and does not start it again. It gets some seconds to sign off.
func (s *Shard) Kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.killed = true
	if s.rest != nil {
		s.rest()
	}
	if s.cmd == nil {
		return
	}
	cmd, exited := s.cmd, s.exited
	if s.pipe.send(shardMessage{Kind: kindStop}) != nil {
		_ = cmd.Process.Kill()
		return
	}
	go func() {
		select {
		case <-exited:
		case <-time.After(stopTime):
			_ = cmd.Process.Kill()
		}
	}()
}

// ShardRespawnOptions change how Respawn restarts a program.
type ShardRespawnOptions struct {
	Delay   time.Duration // between the end and the start, without it half a second, a negative one for none
	Timeout time.Duration // how long to wait until it is ready, without it 30 seconds
}

// Respawn restarts the program and waits until it is ready again.
func (s *Shard) Respawn(ctx context.Context, options ...ShardRespawnOptions) error {
	o := first(options)
	s.Kill()
	s.mu.Lock()
	exited, life := s.exited, s.life
	s.mu.Unlock()
	if exited != nil {
		select {
		case <-exited:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if !pause(ctx, gap(o.Delay, 500*time.Millisecond)) {
		return ctx.Err()
	}
	if life == nil {
		life = ctx
	}
	if err := s.spawn(ctx, life, o.Timeout); err != nil {
		return err
	}
	return life.Err() // once that has ended, only Spawn starts it again
}

func (s *Shard) handle(p *shardPipe, q shardMessage) {
	switch q.Kind {
	case kindReady:
		s.mu.Lock()
		if s.wake == nil || p != s.pipe { // the program has already ended
			s.mu.Unlock()
			return
		}
		if !s.ready {
			s.ready = true
			close(s.wake)
		}
		s.mu.Unlock()
		s.onReady.tell(noValue)
	case kindDisconnect:
		s.onDisconnect.tell(noValue)
	case kindResume:
		s.onResume.tell(noValue)
	case kindMessage:
		s.onMessage.tell(one(q.Data))
	case kindEval, kindFetch:
		go p.answer(q, func() (any, error) { return s.Manager.each(s.lifetime(), q) })
	case kindRespawn:
		var o MultipleShardRespawnOptions
		if jsonv2.Unmarshal(q.Data, &o, durations) == nil {
			go func() {
				life := s.lifetime()
				if err := s.Manager.RespawnAll(life, o); err != nil && life.Err() == nil {
					s.onError.tell(one(err))
				}
			}()
		}
	}
}

// Send sends any data to the program, see ShardClientUtil.OnMessage.
func (s *Shard) Send(message any) error {
	data, err := jsonv2.Marshal(message, durations)
	if err != nil {
		return err
	}
	return s.connection().send(shardMessage{Kind: kindMessage, Data: data})
}

// Eval calls a function in this program, see NewShardEval.
func (s *Shard) Eval[C, R any](ctx context.Context, fn *ShardEval[C, R], context C) (R, error) {
	list, err := s.Manager.BroadcastEval(ctx, fn, BroadcastEvalOptions[C]{Context: context, Shard: &s.ID})
	return Collection[R](list).First(), err
}

// FetchClientValue asks this program for a value of its client, see ShardClientUtil.FetchClientValues.
func (s *Shard) FetchClientValue[T any](ctx context.Context, property string) (T, error) {
	list, err := s.Manager.FetchClientValues[T](ctx, property, s.ID)
	return Collection[T](list).First(), err
}

// OnSpawn calls fn when the program was started. off ends it, here and with all the others.
func (s *Shard) OnSpawn(fn func()) (off func()) { return s.onSpawn.add(fn) }

// OnReady calls fn when the program is connected to Fluxer.
func (s *Shard) OnReady(fn func()) (off func()) { return s.onReady.add(fn) }

// OnDisconnect calls fn when its connection has ended. It usually comes back by itself.
func (s *Shard) OnDisconnect(fn func()) (off func()) { return s.onDisconnect.add(fn) }

// OnResume calls fn when it is connected again and has missed nothing.
func (s *Shard) OnResume(fn func()) (off func()) { return s.onResume.add(fn) }

// OnDeath calls fn when the program has ended. err is an *exec.ExitError if it reports a failure.
func (s *Shard) OnDeath(fn func(err error)) (off func()) { return s.onDeath.add(fn) }

// OnError calls fn when the program could not be started again.
func (s *Shard) OnError(fn func(err error)) (off func()) { return s.onError.add(fn) }

// OnMessage calls fn for everything the program sends with client.Shard.Send.
func (s *Shard) OnMessage(fn func(message RawJSON)) (off func()) { return s.onMessage.add(fn) }
