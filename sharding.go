package fluxer

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// Very large bots run as several programs, each with some of the connections. A ShardingManager starts them, and here is how
// they talk to each other.

// What a program finds in its environment when a ShardingManager has started it.
const (
	envManager    = "FLUXER_SHARDING_MANAGER" // where to report
	envSecret     = "FLUXER_SHARDING_SECRET"
	envShards     = "FLUXER_SHARDS"
	envShardCount = "FLUXER_SHARD_COUNT"
	envToken      = "FLUXER_TOKEN"
)

type shardMessage struct {
	Kind   string  `json:"kind"`
	ID     uint64  `json:"id,omitzero"` // of a question or its answer
	Secret string  `json:"secret,omitzero"`
	Shard  *int    `json:"shard,omitzero"`
	Name   string  `json:"name,omitzero"`
	Data   RawJSON `json:"data,omitzero"`
	Error  string  `json:"error,omitzero"`
}

const (
	kindHello      = "hello"
	kindReady      = "ready"
	kindDisconnect = "disconnect"
	kindResume     = "resume"
	kindMessage    = "message"
	kindEval       = "eval"  // call a ShardEval
	kindFetch      = "fetch" // look up a value of the client
	kindAnswer     = "answer"
	kindRespawn    = "respawn"
	kindStop       = "stop"
)

// shardPipe connects two programs. Every message is one line of JSON.
type shardPipe struct {
	conn  net.Conn
	lines *bufio.Reader

	mu      sync.Mutex
	last    uint64
	waiting map[uint64]chan shardMessage
	closed  bool
}

func newShardPipe(conn net.Conn) *shardPipe {
	return &shardPipe{conn: conn, lines: bufio.NewReader(conn), waiting: make(map[uint64]chan shardMessage)}
}

var errShardGone = errors.New("fluxer: no connection to the other program")

func (p *shardPipe) send(m shardMessage) error {
	if p == nil {
		return errShardGone
	}
	b, err := jsonv2.Marshal(m)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err = p.conn.Write(append(b, '\n'))
	return err
}

func (p *shardPipe) receive() (m shardMessage, err error) {
	line, err := p.lines.ReadBytes('\n')
	if err == nil {
		err = jsonv2.Unmarshal(line, &m)
	}
	return m, err
}

// ask sends a question and waits for the answer.
func (p *shardPipe) ask(ctx context.Context, m shardMessage) (RawJSON, error) {
	if p == nil {
		return nil, errShardGone
	}
	answer := make(chan shardMessage, 1)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errShardGone
	}
	p.last++
	m.ID = p.last
	p.waiting[m.ID] = answer
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, m.ID)
		p.mu.Unlock()
	}()
	if err := p.send(m); err != nil {
		return nil, err
	}
	select {
	case a, ok := <-answer:
		switch {
		case !ok:
			return nil, errShardGone
		case a.Error != "":
			return nil, errors.New(a.Error)
		}
		return a.Data, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Without it, version 2 refuses a time.Duration in what is passed on.
var durations = json.FormatDurationAsNano(true)

// answer replies to a question with what fn returns.
func (p *shardPipe) answer(question shardMessage, fn func() (any, error)) {
	a := shardMessage{Kind: kindAnswer, ID: question.ID}
	v, err := fn()
	if err == nil {
		var data []byte
		if data, err = jsonv2.Marshal(v, durations); err == nil {
			a.Data = data
		}
	}
	if err != nil {
		a.Error = cmp.Or(err.Error(), "failed")
	}
	_ = p.send(a)
}

// listen passes on everything but answers until the connection ends.
func (p *shardPipe) listen(handle func(shardMessage)) {
	for {
		m, err := p.receive()
		if err != nil {
			break
		}
		if m.Kind != kindAnswer {
			handle(m)
			continue
		}
		p.mu.Lock()
		waiting := p.waiting[m.ID]
		p.mu.Unlock()
		if waiting != nil {
			waiting <- m
		}
	}
	_ = p.conn.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for id, c := range p.waiting {
		close(c)
		delete(p.waiting, id)
	}
}

// --- client.Shard ---

// ShardClientUtil is client.Shard. It is only there if a ShardingManager has started the program.
type ShardClientUtil struct {
	client *Client

	once      sync.Once
	pipe      *shardPipe
	onMessage handlers[func(RawJSON)]
}

func newShardClientUtil(c *Client) *ShardClientUtil {
	if os.Getenv(envManager) == "" {
		return nil
	}
	s := &ShardClientUtil{client: c}
	if n, err := strconv.Atoi(os.Getenv(envShardCount)); err == nil && c.options.WS.ShardCount == 0 {
		c.options.WS.ShardCount = n
		for id := range strings.SplitSeq(os.Getenv(envShards), ",") {
			if n, err := strconv.Atoi(id); err == nil {
				c.options.WS.ShardIDs = append(slices.Clip(c.options.WS.ShardIDs), n)
			}
		}
	}
	tell := func(kind string) { _ = s.connection().send(shardMessage{Kind: kind}) }
	c.Watch(Events.ClientReady, func(*Client) { tell(kindReady) })
	c.WS.Watch(WebSocketShardEvents.Closed, func(int, int) { tell(kindDisconnect) })
	c.WS.Watch(WebSocketShardEvents.Resumed, func(int) { tell(kindResume) })
	return s
}

// connection reports to the manager as soon as it is needed.
func (s *ShardClientUtil) connection() *shardPipe {
	s.once.Do(func() {
		conn, err := net.Dial("tcp", os.Getenv(envManager))
		if err != nil {
			s.client.report(fmt.Errorf("fluxer: sharding manager: %w", err))
			return
		}
		p := newShardPipe(conn)
		if err := p.send(shardMessage{Kind: kindHello, Secret: os.Getenv(envSecret), Shard: new(first(s.client.WS.ShardIDs()))}); err != nil {
			s.client.report(fmt.Errorf("fluxer: sharding manager: %w", err))
			return
		}
		s.pipe = p
		go func() {
			p.listen(s.handle)
			s.client.Destroy() // the manager is gone. A new one would start the same shards again.
		}()
	})
	return s.pipe
}

func (s *ShardClientUtil) handle(m shardMessage) {
	switch m.Kind {
	case kindMessage:
		s.onMessage.tell(one(m.Data))
	case kindEval:
		go s.pipe.answer(m, func() (any, error) { return callShardEval(s.client, m.Name, m.Data) })
	case kindFetch:
		go s.pipe.answer(m, func() (any, error) { return valueAt(s.client, m.Name) })
	case kindStop:
		s.client.Destroy()
	}
}

// Send sends any data to the ShardingManager, see Shard.OnMessage.
func (s *ShardClientUtil) Send(message any) error {
	data, err := jsonv2.Marshal(message, durations)
	if err != nil {
		return err
	}
	return s.connection().send(shardMessage{Kind: kindMessage, Data: data})
}

// OnMessage calls fn for everything the ShardingManager sends, see Shard.Send and ShardingManager.Broadcast.
func (s *ShardClientUtil) OnMessage(fn func(message RawJSON)) (off func()) {
	return s.onMessage.add(fn)
}

func (s *ShardClientUtil) ask[T any](ctx context.Context, m shardMessage) (out []T, err error) {
	data, err := s.connection().ask(ctx, m)
	if err != nil {
		return nil, err
	}
	return out, jsonv2.Unmarshal(data, &out, durations)
}

// FetchClientValues asks all programs for a value of their client, for example the number of their guilds:
// client.Shard.FetchClientValues[int](ctx, "guilds.cache.size"). With shard only that one answers.
func (s *ShardClientUtil) FetchClientValues[T any](ctx context.Context, property string, shard ...int) ([]T, error) {
	return s.ask[T](ctx, shardMessage{Kind: kindFetch, Name: property, Shard: optional(shard)})
}

// BroadcastEval calls a function in all programs of the bot, also in this one, and returns what they answer.
func (s *ShardClientUtil) BroadcastEval[C, R any](ctx context.Context, fn *ShardEval[C, R], options ...BroadcastEvalOptions[C]) ([]R, error) {
	m, err := fn.message(options)
	if err != nil {
		return nil, err
	}
	return s.ask[R](ctx, m)
}

// RespawnAll restarts all programs of the bot one after another, also this one.
func (s *ShardClientUtil) RespawnAll(options ...MultipleShardRespawnOptions) error {
	data, err := jsonv2.Marshal(first(options), durations)
	if err != nil {
		return err
	}
	return s.connection().send(shardMessage{Kind: kindRespawn, Data: data})
}

func optional[T any](list []T) *T {
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

// --- Functions for other programs ---

// ShardEval is a function that BroadcastEval can call in other programs, see NewShardEval.
type ShardEval[C, R any] struct{ name string }

var shardEvals = map[string]func(*Client, RawJSON) (any, error){}

// NewShardEval gives a function a name under which other programs find it. All of them need it, so best make it a global variable.
// The context comes from BroadcastEvalOptions; it and the result travel as JSON.
func NewShardEval[C, R any](name string, fn func(client *Client, context C) (R, error)) *ShardEval[C, R] {
	if shardEvals[name] != nil {
		panic("fluxer: there are two shard evals named " + name)
	}
	shardEvals[name] = func(c *Client, data RawJSON) (any, error) {
		var context C
		if len(data) > 0 {
			if err := jsonv2.Unmarshal(data, &context, durations); err != nil {
				return nil, err
			}
		}
		return fn(c, context)
	}
	return &ShardEval[C, R]{name}
}

// BroadcastEvalOptions change what BroadcastEval does.
type BroadcastEvalOptions[C any] struct {
	Context C    // goes to the function
	Shard   *int // only this one instead of all
}

func (e *ShardEval[C, R]) message(options []BroadcastEvalOptions[C]) (shardMessage, error) {
	o := first(options)
	data, err := jsonv2.Marshal(o.Context, durations)
	return shardMessage{Kind: kindEval, Name: e.name, Data: data, Shard: o.Shard}, err
}

func callShardEval(c *Client, name string, data RawJSON) (v any, err error) {
	fn := shardEvals[name]
	if fn == nil {
		return nil, fmt.Errorf("fluxer: this program has no shard eval named %s", name)
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("fluxer: panic in shard eval %s: %v", name, r)
		}
	}()
	return fn(c, data)
}

// valueAt follows a path like "guilds.cache.size" through fields and methods without arguments.
func valueAt(c *Client, path string) (any, error) {
	v := reflect.ValueOf(c)
	for name := range strings.SplitSeq(path, ".") {
		same := func(s string) bool { return strings.EqualFold(s, name) }
		if m := method(v, same); m.IsValid() {
			v = m.Call(nil)[0]
			continue
		}
		s := reflect.Indirect(v)
		if s.Kind() != reflect.Struct {
			return nil, fmt.Errorf("fluxer: the client has no %s", path)
		}
		f, ok := s.Type().FieldByNameFunc(same)
		if !ok || !f.IsExported() {
			return nil, fmt.Errorf("fluxer: the client has no %s", path)
		}
		v = s.FieldByIndex(f.Index)
	}
	return v.Interface(), nil
}

func method(v reflect.Value, same func(string) bool) reflect.Value {
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return reflect.Value{}
	}
	for i := range v.NumMethod() {
		if m := v.Method(i); same(v.Type().Method(i).Name) && m.Type().NumIn() == 0 && m.Type().NumOut() == 1 {
			return m
		}
	}
	return reflect.Value{}
}

// FetchRecommendedShardCountOptions change what FetchRecommendedShardCount returns.
type FetchRecommendedShardCountOptions struct {
	GuildsPerShard int    // without it as many as the server recommends, 2500 at most
	MultipleOf     int    // rounds up to a multiple of this
	Instance       string // like ClientOptions.Instance
	REST           rest.Options
}

// How many guilds per shard the server counts with. Up to 2026.1223 it was the most a shard can have.
const (
	guildsRecommended = 1000
	guildsPossible    = 2500
)

// FetchRecommendedShardCount asks the server into how many connections a bot should be split.
func FetchRecommendedShardCount(ctx context.Context, token string, options ...FetchRecommendedShardCountOptions) (int, error) {
	o := first(options)
	info, err := rest.New(cmp.Or(o.Instance, DefaultInstance), rest.Bot(token), o.REST).GetGatewayBot(ctx)
	if err != nil {
		return 0, err
	}
	n, of := float64(info.Shards), max(o.MultipleOf, 1)
	if per := o.GuildsPerShard; per > guildsRecommended { // rather too many shards on an older server than one that is too large
		n *= guildsPossible / float64(per)
	} else if per > 0 {
		n *= guildsRecommended / float64(per)
	}
	return int(math.Ceil(n/float64(of))) * of, nil
}
