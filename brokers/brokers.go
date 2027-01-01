// Package brokers passes messages between programs through Redis, for example events from one program that only receives them to
// several others that do the work.
package brokers

import (
	"context"
	"crypto/rand"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisBrokerOptions say how a broker works. Only Group is needed, and only to receive.
type RedisBrokerOptions struct {
	// Group is a name for programs that share the work: each message goes to only one of them. Programs with another group get all
	// messages again.
	Group string
	// Name is what this program is called within the group. It has to be unique, without it the broker chooses one.
	Name string
	// MaxChunk is how many messages to fetch at once, 10 without it.
	MaxChunk int
	// BlockTimeout is how long one question for new messages waits for an answer, 5 seconds without it.
	BlockTimeout time.Duration
	// MaxLength is about how many messages Redis keeps for each event. When nobody fetches them for a long time, the oldest go first.
	// Without it there are 100,000, a negative value keeps all of them forever.
	MaxLength int64
	// Encode and Decode translate the data, without them as JSON.
	Encode func(data any) ([]byte, error)
	Decode func(data []byte, into any) error
	// Logger gets the errors as long as there is no handler for them, see OnError.
	Logger *slog.Logger
}

const (
	dataKey  = "data"
	replyKey = "reply"
)

// Message is something another program has sent.
type Message[T any] struct {
	Event string
	Data  T

	id     string
	reply  string
	broker *redisBroker
}

// Ack confirms that the message is done. Redis keeps what nobody confirms in a list of the group, see XPENDING.
func (m *Message[T]) Ack(ctx context.Context) error {
	return m.broker.client.XAck(ctx, m.Event, m.broker.options.Group, m.id).Err()
}

// ErrNoReply: nobody is waiting for an answer to this message, it was published and not called.
var ErrNoReply = errors.New("brokers: nobody waits for an answer to this message")

// Reply answers a message that was sent with RPCRedisBroker.Call.
func (m *Message[T]) Reply(ctx context.Context, data any) error {
	if m.reply == "" {
		return ErrNoReply
	}
	b, err := m.broker.options.Encode(data)
	if err != nil {
		return err
	}
	return m.broker.client.Publish(ctx, m.reply, b).Err()
}

type incoming struct {
	event, id, reply string
	data             []byte
}

// redisBroker is what both kinds of brokers share.
type redisBroker struct {
	client  redis.UniversalClient
	options RedisBrokerOptions
	life    context.Context //nolint:containedctx // until Destroy
	end     context.CancelFunc

	mu       sync.Mutex
	handlers map[string][]*func(incoming)
	onError  []*func(error)
	events   map[string]bool // subscribed
	stop     context.CancelFunc
	done     chan struct{} // closed when the current round of listening has ended

	turn sync.Mutex // one message after another, also with several listeners
}

func newBroker(client redis.UniversalClient, o RedisBrokerOptions) *redisBroker {
	if o.Name == "" {
		o.Name = rand.Text()
	}
	if o.MaxChunk <= 0 {
		o.MaxChunk = 10
	}
	if o.BlockTimeout <= 0 {
		o.BlockTimeout = 5 * time.Second
	}
	if o.MaxLength == 0 {
		o.MaxLength = 100_000
	}
	durations := jsonv1.FormatDurationAsNano(true) // without it, version 2 refuses a time.Duration
	if o.Encode == nil {
		o.Encode = func(data any) ([]byte, error) { return json.Marshal(data, durations) }
	}
	if o.Decode == nil {
		o.Decode = func(data []byte, into any) error { return json.Unmarshal(data, into, durations) }
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	b := &redisBroker{client: client, options: o, handlers: map[string][]*func(incoming){}, events: map[string]bool{}}
	b.life, b.end = context.WithCancel(context.Background())
	return b
}

// On calls fn for every message of an event, one after another. T is what the data is decoded to, and off ends it.
// Nothing arrives before Subscribe. For something that takes long, start a goroutine in fn.
func (b *redisBroker) On[T any](event string, fn func(message *Message[T])) (off func()) {
	h := new(func(in incoming) {
		m := &Message[T]{Event: in.event, id: in.id, reply: in.reply, broker: b}
		if err := b.options.Decode(in.data, &m.Data); err != nil {
			b.report(fmt.Errorf("brokers: message %s of %q: %w", in.id, in.event, err))
			return
		}
		fn(m)
	})
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[event] = append(slices.Clone(b.handlers[event]), h)
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.handlers[event] = slices.DeleteFunc(slices.Clone(b.handlers[event]), func(x *func(incoming)) bool { return x == h })
	}
}

// OnError calls fn when Redis cannot be reached or a message cannot be read. The broker goes on trying by itself.
func (b *redisBroker) OnError(fn func(err error)) (off func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onError = append(slices.Clone(b.onError), &fn)
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.onError = slices.DeleteFunc(slices.Clone(b.onError), func(x *func(error)) bool { return x == &fn })
	}
}

func (b *redisBroker) report(err error) {
	b.mu.Lock()
	list := b.onError
	b.mu.Unlock()
	if len(list) == 0 {
		b.options.Logger.Error(err.Error())
	}
	for _, fn := range list {
		b.guard(func() { (*fn)(err) })
	}
}

// A panic in a handler must not end the listening.
func (b *redisBroker) guard(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			b.options.Logger.Error("brokers: panic in handler", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn()
}

// Subscribe begins to receive these events. The first program of a group also gets what was sent before.
func (b *redisBroker) Subscribe(ctx context.Context, events ...string) error {
	if b.options.Group == "" {
		return errors.New("brokers: to receive something, the broker needs RedisBrokerOptions.Group")
	}
	for _, event := range events {
		if err := b.join(ctx, event); err != nil {
			return err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, event := range events {
		b.events[event] = true
	}
	b.restart()
	return nil
}

// join creates the group if it does not exist yet.
func (b *redisBroker) join(ctx context.Context, event string) error {
	err := b.client.XGroupCreateMkStream(ctx, event, b.options.Group, "0").Err()
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("brokers: subscribe to %q: %w", event, err)
	}
	return nil
}

// Unsubscribe stops receiving these events. It waits until the handler that is still running is done, but at most until ctx ends, and
// not at all if a handler calls it.
func (b *redisBroker) Unsubscribe(ctx context.Context, events ...string) error {
	b.mu.Lock()
	for _, event := range events {
		delete(b.events, event)
	}
	done := b.done
	b.restart()
	b.mu.Unlock()
	if done != nil && !inHandler() {
		select {
		case <-done: // otherwise the question that is still running would sign in again
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var errs []error
	for _, event := range events {
		errs = append(errs, b.client.XGroupDelConsumer(ctx, event, b.options.Group, b.options.Name).Err())
	}
	return errors.Join(errs...)
}

// inHandler reports whether handle is among the callers. A handler that waited for itself would never end.
func inHandler() bool {
	pcs := make([]uintptr, 1024)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, ".(*redisBroker).handle") {
			return true
		}
		if !more {
			return false
		}
	}
}

// restart listens to what is subscribed by now. mu must be held.
func (b *redisBroker) restart() {
	before := b.done
	if b.stop != nil {
		b.stop()
	}
	b.stop, b.done = nil, nil
	if len(b.events) == 0 || b.life.Err() != nil {
		return
	}
	ctx, stop := context.WithCancel(b.life)
	b.stop, b.done = stop, make(chan struct{})
	go func(events []string, done chan struct{}) {
		defer close(done)
		if before != nil { // one after another, so that the order stays
			<-before
		}
		if _, one := b.client.(*redis.Client); one {
			b.listen(ctx, events)
			return
		}
		var all sync.WaitGroup // in a cluster the events are on different servers, one question cannot ask for all
		for _, event := range events {
			all.Go(func() { b.listen(ctx, []string{event}) })
		}
		all.Wait()
	}(slices.Sorted(maps.Keys(b.events)), b.done)
}

func (b *redisBroker) listen(ctx context.Context, events []string) {
	streams := slices.Clone(events)
	for range events {
		streams = append(streams, ">") // what nobody in the group has got yet
	}
	for wait := time.Duration(0); ctx.Err() == nil; {
		found, err := b.client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: b.options.Group, Consumer: b.options.Name, Streams: streams, Count: int64(b.options.MaxChunk), Block: b.options.BlockTimeout,
		}).Result()
		switch {
		case errors.Is(err, redis.Nil): // nothing new
			continue
		case ctx.Err() != nil && err != nil:
			return
		case err != nil:
			b.report(fmt.Errorf("brokers: %w", err))
			if strings.HasPrefix(err.Error(), "NOGROUP") { // Redis has lost its memory
				for _, event := range events {
					_ = b.join(ctx, event)
				}
			}
			wait = min(max(2*wait, 100*time.Millisecond), 10*time.Second)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
			}
			continue
		}
		wait = 0
		for _, stream := range found {
			for _, m := range stream.Messages {
				data, _ := m.Values[dataKey].(string)
				reply, _ := m.Values[replyKey].(string)
				b.handle(incoming{stream.Stream, m.ID, reply, []byte(data)})
			}
		}
	}
}

func (b *redisBroker) handle(in incoming) {
	b.mu.Lock()
	list := b.handlers[in.event]
	b.mu.Unlock()
	b.turn.Lock()
	defer b.turn.Unlock()
	for _, fn := range list {
		b.guard(func() { (*fn)(in) })
	}
}

func (b *redisBroker) send(ctx context.Context, event string, data any, more ...any) error {
	raw, err := b.options.Encode(data)
	if err != nil {
		return err
	}
	args := &redis.XAddArgs{Stream: event, Values: append([]any{dataKey, raw}, more...)}
	if b.options.MaxLength > 0 {
		args.MaxLen, args.Approx = b.options.MaxLength, true
	}
	return b.client.XAdd(ctx, args).Err()
}

// Destroy stops receiving, see Unsubscribe. The Redis client stays open.
func (b *redisBroker) Destroy(ctx context.Context) error {
	b.mu.Lock()
	events := slices.Collect(maps.Keys(b.events))
	b.mu.Unlock()
	defer b.end()
	return b.Unsubscribe(ctx, events...)
}

// PubSubRedisBroker sends messages with Publish to whoever has subscribed to them.
type PubSubRedisBroker struct{ *redisBroker }

// NewPubSubRedisBroker creates a broker that uses this Redis client.
func NewPubSubRedisBroker(client redis.UniversalClient, options ...RedisBrokerOptions) *PubSubRedisBroker {
	return &PubSubRedisBroker{newBroker(client, first(options))}
}

// Publish sends a message.
func (b *PubSubRedisBroker) Publish(ctx context.Context, event string, data any) error {
	return b.send(ctx, event, data)
}

// RPCRedisBrokerOptions say how an RPCRedisBroker works.
type RPCRedisBrokerOptions struct {
	RedisBrokerOptions
	// Timeout is how long Call waits for an answer, 5 seconds without it.
	Timeout time.Duration
}

// RPCRedisBroker sends messages and waits for the answers. The other side has the same kind of broker and uses Message.Reply.
type RPCRedisBroker struct {
	*redisBroker
	timeout time.Duration
}

// NewRPCRedisBroker creates a broker that uses this Redis client.
func NewRPCRedisBroker(client redis.UniversalClient, options ...RPCRedisBrokerOptions) *RPCRedisBroker {
	o := first(options)
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Second
	}
	return &RPCRedisBroker{newBroker(client, o.RedisBrokerOptions), o.Timeout}
}

// ErrTimeout: nobody has answered in time.
var ErrTimeout = errors.New("brokers: nobody has answered in time")

// Call sends a message and returns the answer of the first who replies. R is what the answer is decoded to.
func (b *RPCRedisBroker) Call[R any](ctx context.Context, event string, data any) (answer R, err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, b.timeout, ErrTimeout)
	defer cancel()
	channel := event + ":" + rand.Text()
	inbox := b.client.Subscribe(ctx, channel)
	defer func() { _ = inbox.Close() }()
	if _, err := inbox.Receive(ctx); err != nil { // wait until Redis knows it, the answer may come at once
		return answer, late(ctx, err)
	}
	if err := b.send(ctx, event, data, replyKey, channel); err != nil {
		return answer, late(ctx, err)
	}
	m, err := inbox.ReceiveMessage(ctx)
	if err != nil {
		return answer, late(ctx, err)
	}
	err = b.options.Decode([]byte(m.Payload), &answer)
	return answer, err
}

func late(ctx context.Context, err error) error {
	// The connection has the same deadline and can be a moment quicker than ctx. Far before it, the limit was one of the client itself.
	if end, _ := ctx.Deadline(); errors.Is(err, context.DeadlineExceeded) && time.Until(end) < 100*time.Millisecond {
		<-ctx.Done()
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func first[T any](list []T) (v T) {
	if len(list) > 0 {
		return list[0]
	}
	return v
}
