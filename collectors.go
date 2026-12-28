package fluxer

import (
	"context"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aethuel/fluxergo/internal/listeners"
)

// CollectorEnd are the reasons why a collector ends. Stop can also give any other one.
var CollectorEnd = struct {
	Time, Idle, Limit, ProcessedLimit, EmojiLimit, UserLimit, MessageDelete, ChannelDelete, ThreadDelete, GuildDelete, User, Destroy string
}{
	Time: "time", Idle: "idle", // nothing came for too long
	Limit: "limit", ProcessedLimit: "processedLimit", EmojiLimit: "emojiLimit", UserLimit: "userLimit",
	MessageDelete: "messageDelete", ChannelDelete: "channelDelete", ThreadDelete: "threadDelete", GuildDelete: "guildDelete",
	User:    "user",    // Stop without a reason
	Destroy: "destroy", // the bot signed off
}

// collector is what all collectors have in common. H is what a handler for a collected thing looks like. Everything happens one
// after another in a goroutine of its own, only a handler that waits for something goes on beside it.
type collector[H any] struct {
	client   *Client
	incoming *queue[func()]
	over     chan struct{} // closed after the last handler has begun
	finished chan struct{} // closed after all of them are done
	running  tally

	mu                             sync.Mutex
	onCollect, onIgnore, onDispose []*listener[H]
	waiting                        []H // for a single call, see next
	onEnd                          []*listener[func()]
	past                           []func(H)     // what was collected, also for handlers and loops that come later
	more                           chan struct{} // closed when past grows
	reason                         string        // "" while it runs
	done                           bool          // run is about to end, see later
	last                           chan struct{} // closed when the last function of later is done
	lastAt                         time.Time
	limit, quiet                   time.Duration
	limitTimer, quietTimer         *time.Timer
	round                          int // counts the restarts of quietTimer
	offs                           []func()
}

// listener is a handler that can be called off.
type listener[H any] struct {
	handler H
	gone    atomic.Bool
}

func (l *listener[H]) off() { l.gone.Store(true) }

// start prepares everything. The constructor lets run begin once it is done.
func (k *collector[H]) start(c *Client, limit, quiet time.Duration) {
	k.client, k.incoming, k.more = c, newQueue[func()](), make(chan struct{})
	k.over, k.finished = make(chan struct{}), make(chan struct{})
	k.last = k.over
	stop := context.AfterFunc(c.life(), k.expire(CollectorEnd.Destroy))
	k.until(func() { stop() })
	k.ResetTimer(CollectorResetTimerOptions{limit, quiet})
}

// until calls off when the collector ends. Only for the constructor.
func (k *collector[H]) until(off func()) { k.offs = append(k.offs, off) }

func (k *collector[H]) run() {
	defer close(k.finished)
	defer k.running.wait()
	defer close(k.over)
	for !k.Ended() {
		<-k.incoming.wake
		for _, fn := range k.incoming.take() {
			fn()
		}
	}
	for _, off := range k.offs {
		off()
	}
	k.mu.Lock()
	k.done = true
	list := k.onEnd
	k.mu.Unlock()
	for _, fn := range k.incoming.take() { // handlers that came at the last moment
		fn()
	}
	for _, l := range list {
		k.call(l.handler, &l.gone)
	}
}

// arrive handles something from outside, in the goroutine of the collector and only as long as it collects.
func (k *collector[H]) arrive(fn func()) {
	k.incoming.push(func() {
		if !k.Ended() {
			fn()
		}
	})
}

// later runs fn after everything that has arrived until now, even if the collector has ended.
func (k *collector[H]) later(fn func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.done {
		k.incoming.push(fn)
		return
	}
	before, after := k.last, make(chan struct{})
	k.last = after
	go func() {
		<-before
		fn()
		close(after)
	}()
}

var collectorInfo = &eventInfo{name: "collector"}

// call runs a handler unless it is gone. A panic in it must not take down the whole bot.
func (k *collector[H]) call(handler func(), gone *atomic.Bool) {
	if gone.Load() {
		return
	}
	run := listeners.Call
	if k.client.lanes.strict {
		run = atOnce
	}
	k.running.add(1)
	run(func() {
		defer k.running.add(-1)
		guard(k.client, collectorInfo, func(fn func()) { fn() }, handler)
	})
}

// allows asks a filter. If it panics, the answer is no.
func (k *collector[H]) allows(filter func() bool) (ok bool) {
	guard(k.client, collectorInfo, func(fn func() bool) { ok = fn() }, filter)
	return ok
}

func (k *collector[H]) tell(list *[]*listener[H], call func(H)) {
	k.mu.Lock()
	handlers := slices.Clone(*list)
	k.mu.Unlock()
	for _, l := range handlers {
		k.call(func() { call(l.handler) }, &l.gone)
	}
}

func (k *collector[H]) add(list *[]*listener[H], h H) (off func()) {
	l := &listener[H]{handler: h}
	k.mu.Lock()
	defer k.mu.Unlock()
	*list = append(*list, l)
	return l.off
}

// collected tells the handlers about something that has passed the filter.
func (k *collector[H]) collected(call func(H)) {
	k.mu.Lock()
	k.past, k.lastAt = append(k.past, call), time.Now()
	close(k.more)
	k.more = make(chan struct{})
	waiting := k.waiting
	k.waiting = nil
	k.restartQuiet()
	k.mu.Unlock()
	for _, h := range waiting {
		call(h)
	}
	k.tell(&k.onCollect, call)
}

// onCollected adds a handler for what gets collected. It also gets what came before it was there.
func (k *collector[H]) onCollected(h H) (off func()) {
	l := &listener[H]{handler: h}
	k.later(func() {
		for _, call := range k.past { // cannot change meanwhile
			k.call(func() { call(h) }, &l.gone)
		}
		k.mu.Lock()
		defer k.mu.Unlock()
		k.onCollect = append(k.onCollect, l)
	})
	return l.off
}

func (k *collector[H]) atEnd(fn func()) (off func()) {
	l := &listener[func()]{handler: fn}
	k.mu.Lock()
	ended := k.done
	if !ended {
		k.onEnd = append(k.onEnd, l)
	}
	k.mu.Unlock()
	if ended {
		k.later(func() { k.call(fn, &l.gone) })
	}
	return l.off
}

// expire ends the collector, after everything that has arrived until now.
func (k *collector[H]) expire(reason string) func() {
	return func() { k.incoming.push(func() { k.Stop(reason) }) }
}

// Only call with the lock held.
func (k *collector[H]) restartQuiet() {
	if k.quietTimer != nil {
		k.quietTimer.Stop()
	}
	if k.quiet <= 0 || k.reason != "" {
		return
	}
	k.round++
	round := k.round
	k.quietTimer = time.AfterFunc(k.quiet, func() {
		k.incoming.push(func() {
			k.mu.Lock()
			late := round != k.round // something has arrived just before
			k.mu.Unlock()
			if !late {
				k.Stop(CollectorEnd.Idle)
			}
		})
	})
}

// CollectorResetTimerOptions are new times for ResetTimer. What is not set begins again with the old one.
type CollectorResetTimerOptions struct {
	Time time.Duration
	Idle time.Duration
}

// ResetTimer lets the time of the collector begin again.
func (k *collector[H]) ResetTimer(options ...CollectorResetTimerOptions) {
	o := first(options)
	k.mu.Lock()
	defer k.mu.Unlock()
	if o.Time > 0 {
		k.limit = o.Time
	}
	if o.Idle > 0 {
		k.quiet = o.Idle
	}
	k.restartQuiet()
	if k.limitTimer != nil {
		k.limitTimer.Stop()
	}
	if k.limit > 0 && k.reason == "" {
		k.limitTimer = time.AfterFunc(k.limit, k.expire(CollectorEnd.Time))
	}
}

// Stop ends the collector. The reason goes to OnEnd, without one it is "user".
func (k *collector[H]) Stop(reason ...string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.reason != "" {
		return
	}
	if k.reason = first(reason); k.reason == "" {
		k.reason = CollectorEnd.User
	}
	for _, t := range []*time.Timer{k.limitTimer, k.quietTimer} {
		if t != nil {
			t.Stop()
		}
	}
	k.incoming.push(func() {}) // wakes run
}

// Ended reports whether the collector has ended.
func (k *collector[H]) Ended() bool { return k.EndReason() != "" }

// EndReason is why the collector has ended, see CollectorEnd. It is "" while it still runs.
func (k *collector[H]) EndReason() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.reason
}

// LastCollectedAt is when something was collected the last time, zero before.
func (k *collector[H]) LastCollectedAt() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.lastAt
}

// Wait waits until the collector has ended and all its handlers are done.
func (k *collector[H]) Wait(ctx context.Context) error {
	select {
	case <-k.finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CollectorError is why AwaitMessages or AwaitReactions ended, if this reason counts as an error.
type CollectorError struct {
	Reason string // see CollectorEnd
}

func (e *CollectorError) Error() string { return "fluxer: collecting has ended: " + e.Reason }

func (k *collector[H]) awaited(ctx context.Context, asError []string) error {
	if err := k.Wait(ctx); err != nil {
		k.Stop()
		return err
	}
	if r := k.EndReason(); slices.Contains(asError, r) {
		return &CollectorError{r}
	}
	return nil
}

// Next waits for what is collected next, All goes through everything.
func (k *collector[H]) next[T any](ctx context.Context, handler func(give func(T)) H) (v T, err error) {
	got := make(chan T, 1)
	k.mu.Lock()
	k.waiting = append(k.waiting, handler(func(v T) { got <- v }))
	k.mu.Unlock()
	select {
	case v = <-got:
		return v, nil
	case <-k.over:
	case <-ctx.Done():
		return v, ctx.Err()
	}
	select {
	case v = <-got:
		return v, nil
	default:
		return v, &CollectorError{k.EndReason()}
	}
}

func (k *collector[H]) all[T any](handler func(give func(T)) H) iter.Seq[T] {
	return func(yield func(T) bool) {
		defer k.Stop()
		for i := 0; ; i++ {
			call := k.at(i)
			if call == nil {
				return
			}
			var v T
			call(handler(func(got T) { v = got }))
			if !yield(v) {
				return
			}
		}
	}
}

// at waits until more than i things have been collected and returns number i, nil if the collector ends before.
func (k *collector[H]) at(i int) func(H) {
	for ended := false; ; {
		k.mu.Lock()
		past, more := k.past, k.more
		k.mu.Unlock()
		if i < len(past) {
			return past[i]
		}
		if ended {
			return nil
		}
		select {
		case <-more:
		case <-k.over:
			ended = true // look once more, it may have come just before
		}
	}
}

// untilGone ends the collector when the message, its channel or the guild is deleted.
func (k *collector[H]) untilGone(ch *Channel, message Snowflake) {
	c := k.client
	var parent Snowflake // a thread disappears with its channel
	if t := ch.latest(); t.IsThread() {
		parent = t.ParentID
	}
	k.until(c.Watch(Events.ChannelDelete, func(x *Channel) {
		if x.ID == ch.ID || parent != "" && x.ID == parent {
			k.expire(CollectorEnd.ChannelDelete)()
		}
	}))
	k.until(c.Watch(Events.ThreadDelete, func(x *Channel) {
		if x.ID == ch.ID {
			k.expire(CollectorEnd.ThreadDelete)()
		}
	}))
	k.until(c.Watch(Events.GuildDelete, func(g *Guild) {
		if g.ID == ch.GuildID {
			k.expire(CollectorEnd.GuildDelete)()
		}
	}))
	if message == "" {
		return
	}
	k.until(c.watchDeleted(func(m *Message) {
		if m.ID == message {
			k.expire(CollectorEnd.MessageDelete)()
		}
	}))
}

// watchDeleted calls fn for every message that is deleted, alone or with others.
func (c *Client) watchDeleted(fn func(*Message)) (off func()) {
	single := c.Watch(Events.MessageDelete, fn)
	many := c.Watch(Events.MessageBulkDelete, func(list Collection[*Message], _ *Channel) { list.Each(fn) })
	return func() {
		single()
		many()
	}
}

// --- Messages ---

// MessageCollectorOptions say what a MessageCollector collects and when it ends. All of them are optional.
type MessageCollectorOptions struct {
	Filter       func(*Message) bool // only those for which it returns true
	Time         time.Duration       // ends after this time
	Idle         time.Duration       // ends when nothing new comes for so long
	Max          int                 // ends after so many messages
	MaxProcessed int                 // the same, but also counts those that Filter rejects
	Dispose      bool                // forgets messages that are deleted, see OnDispose

	// Errors are the reasons for which AwaitMessages returns an error, for example "time".
	Errors []string
}

// AwaitMessagesOptions are the same.
type AwaitMessagesOptions = MessageCollectorOptions

// MessageCollector collects new messages in a channel, see Channel.CreateMessageCollector.
type MessageCollector struct {
	collector[func(*Message)]

	options  MessageCollectorOptions
	list     Collection[*Message]
	received int
}

// CreateMessageCollector collects new messages in the channel until Time is over, Max is reached, Stop is called or the channel
// is deleted. What the bot writes itself counts as well, unless Filter says no. Only use it on channels that come from the client.
func (ch *Channel) CreateMessageCollector(options ...MessageCollectorOptions) *MessageCollector {
	k, c := &MessageCollector{options: first(options)}, ch.client
	k.start(c, k.options.Time, k.options.Idle)
	k.untilGone(ch, "")
	k.until(c.Watch(Events.MessageCreate, func(m *Message) {
		if m.ChannelID == ch.ID {
			k.arrive(func() { k.handle(m) })
		}
	}))
	if k.options.Dispose {
		k.until(c.watchDeleted(func(m *Message) { k.arrive(func() { k.dispose(m.ID) }) }))
	}
	go k.run()
	return k
}

func (k *MessageCollector) handle(m *Message) {
	ok := k.options.Filter == nil || k.allows(func() bool { return k.options.Filter(m) })
	k.mu.Lock()
	k.received++
	if ok {
		k.list = append(slices.Clip(k.list), m)
	}
	collected, received := len(k.list), k.received
	k.mu.Unlock()
	if ok {
		k.collected(one(m))
	} else {
		k.tell(&k.onIgnore, one(m))
	}
	switch {
	case k.options.Max > 0 && collected >= k.options.Max:
		k.Stop(CollectorEnd.Limit)
	case k.options.MaxProcessed > 0 && received >= k.options.MaxProcessed:
		k.Stop(CollectorEnd.ProcessedLimit)
	}
}

func (k *MessageCollector) dispose(id Snowflake) {
	if m := k.Collected().Get(id); m != nil {
		k.mu.Lock()
		k.list = k.list.Filter(func(x *Message) bool { return x != m })
		k.mu.Unlock()
		k.tell(&k.onDispose, one(m))
	}
}

// Collected are the messages so far.
func (k *MessageCollector) Collected() Collection[*Message] {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.list
}

// Received is how many messages there were, also those that Filter has rejected.
func (k *MessageCollector) Received() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.received
}

// OnCollect calls fn for every message that is collected. off ends it, here and with all the others.
func (k *MessageCollector) OnCollect(fn func(message *Message)) (off func()) {
	return k.onCollected(fn)
}

// OnIgnore calls fn for every message that Filter rejects.
func (k *MessageCollector) OnIgnore(fn func(message *Message)) (off func()) {
	return k.add(&k.onIgnore, fn)
}

// OnDispose calls fn when a collected message is deleted. It needs the option Dispose.
func (k *MessageCollector) OnDispose(fn func(message *Message)) (off func()) {
	return k.add(&k.onDispose, fn)
}

// OnEnd calls fn at the end with everything that was collected and why it ended, see CollectorEnd.
func (k *MessageCollector) OnEnd(fn func(collected Collection[*Message], reason string)) (off func()) {
	return k.atEnd(func() { fn(k.Collected(), k.EndReason()) })
}

func giveOne[T any](give func(T)) func(T) { return give }

// Next waits for the next message. If the collector ends before, the error is a CollectorError.
func (k *MessageCollector) Next(ctx context.Context) (*Message, error) {
	return k.next(ctx, giveOne[*Message])
}

// All goes through the messages in a loop: for message := range collector.All(). It ends with the collector, and leaving it with
// break ends the collector.
func (k *MessageCollector) All() iter.Seq[*Message] { return k.all(giveOne[*Message]) }

// AwaitMessages collects messages like CreateMessageCollector, but waits for the end and returns them.
func (ch *Channel) AwaitMessages(ctx context.Context, options ...AwaitMessagesOptions) (Collection[*Message], error) {
	if ch.owner() == nil {
		return nil, errNoClient
	}
	k := ch.CreateMessageCollector(options...)
	err := k.awaited(ctx, k.options.Errors)
	return k.Collected(), err
}

// --- Reactions ---

// ReactionCollectorOptions say what a ReactionCollector collects and when it ends. All of them are optional.
type ReactionCollectorOptions struct {
	Filter    func(*MessageReaction, *User) bool // only those for which it returns true
	Time      time.Duration                      // ends after this time
	Idle      time.Duration                      // ends when nothing new comes for so long
	Max       int                                // ends after so many reactions
	MaxEmojis int                                // ends after so many different emojis
	MaxUsers  int                                // ends after so many different people
	Dispose   bool                               // forgets reactions that are taken back, see OnRemove and OnDispose

	// Errors are the reasons for which AwaitReactions returns an error, for example "time".
	Errors []string
}

// AwaitReactionsOptions are the same.
type AwaitReactionsOptions = ReactionCollectorOptions

// ReactionCollector collects new reactions to a message, see Message.CreateReactionCollector.
type ReactionCollector struct {
	collector[func(*MessageReaction, *User)]

	options            ReactionCollectorOptions
	message            *Message // its reactions are up to date, even if the cache is not yet
	list               Collection[*MessageReaction]
	users              Collection[*User]
	total              int
	onCreate, onRemove []*listener[func(*MessageReaction, *User)]
}

// CreateReactionCollector collects new reactions to the message until Time is over, Max is reached, Stop is called or the message
// is deleted. Those of the bot itself count as well, unless Filter says no. Only use it on messages that come from the client.
func (m *Message) CreateReactionCollector(options ...ReactionCollectorOptions) *ReactionCollector {
	k, c := &ReactionCollector{options: first(options)}, m.client
	k.start(c, k.options.Time, k.options.Idle)
	k.untilGone(m.Channel(), m.ID)
	k.until(c.Watch(Events.MessageReactionAdd, func(r *MessageReaction, u *User) {
		if r.Message.ID == m.ID {
			k.arrive(func() { k.handle(k.count(r.Emoji, u, true), u) })
		}
	}))
	k.until(c.Watch(Events.MessageReactionRemove, func(r *MessageReaction, u *User) {
		if r.Message.ID == m.ID {
			k.arrive(func() {
				if now := k.count(r.Emoji, u, false); k.options.Dispose {
					k.takeBack(now, u)
				}
			})
		}
	}))
	k.until(c.Watch(Events.MessageReactionRemoveAll, func(x *Message, _ Collection[*MessageReaction]) {
		if x.ID == m.ID {
			k.arrive(func() {
				k.message = k.message.copied()
				k.message.ReactionList = nil
				k.Empty()
			})
		}
	}))
	if k.message = c.cache.messages.get(m.ChannelID, m.ID); k.message == nil { // after Watch, see count
		k.message = m
	}
	go k.run()
	return k
}

// count keeps the reactions of the message up to date, because the cache is behind while a handler waits for the collector.
// Whoever is in seen was counted by the cache already.
func (k *ReactionCollector) count(e *Emoji, u *User, added bool) *MessageReaction {
	m := k.message.copied()
	i := slices.IndexFunc(m.ReactionList, func(r *MessageReaction) bool { return r.key() == e.key() })
	if i < 0 {
		m.ReactionList = append(m.ReactionList, (&MessageReaction{Emoji: e}).in(m))
		i = len(m.ReactionList) - 1
	}
	r := m.ReactionList[i]
	known := slices.IndexFunc(r.seen, func(x *User) bool { return x.ID == u.ID })
	switch {
	case added && known < 0:
		r.Count++
		r.seen = append(slices.Clip(r.seen), u)
	case !added && r.Count > 0:
		r.Count--
		if known >= 0 {
			r.seen = slices.Delete(slices.Clone(r.seen), known, known+1)
		}
	}
	if r.Count == 0 {
		m.ReactionList = slices.Delete(m.ReactionList, i, i+1)
	}
	k.message = m
	return r
}

func (k *ReactionCollector) handle(r *MessageReaction, u *User) {
	if k.options.Filter != nil && !k.allows(func() bool { return k.options.Filter(r, u) }) {
		k.tell(&k.onIgnore, two(r, u))
		return
	}
	k.mu.Lock()
	k.total++
	if i := slices.IndexFunc(k.list, func(x *MessageReaction) bool { return x.key() == r.key() }); i >= 0 {
		k.list = slices.Clone(k.list)
		k.list[i] = r
	} else {
		k.list = append(slices.Clip(k.list), r)
	}
	if !k.users.Has(u.ID) {
		k.users = append(slices.Clip(k.users), u)
	}
	total, emojis, users := k.total, len(k.list), len(k.users)
	k.mu.Unlock()
	if r.Count == 1 {
		k.tell(&k.onCreate, two(r, u))
	}
	k.collected(two(r, u))
	switch o := &k.options; {
	case o.Max > 0 && total >= o.Max:
		k.Stop(CollectorEnd.Limit)
	case o.MaxEmojis > 0 && emojis >= o.MaxEmojis:
		k.Stop(CollectorEnd.EmojiLimit)
	case o.MaxUsers > 0 && users >= o.MaxUsers:
		k.Stop(CollectorEnd.UserLimit)
	}
}

func (k *ReactionCollector) takeBack(r *MessageReaction, u *User) {
	if !k.Collected().Has(r.key()) || !k.Users().Has(u.ID) {
		return
	}
	k.mu.Lock()
	k.total--
	k.list = slices.Clone(k.list)
	for i, x := range k.list {
		if x.key() == r.key() {
			k.list[i] = r
		}
	}
	if !k.list.Some(func(x *MessageReaction) bool { return x.Users.Cache.Has(u.ID) }) {
		k.users = k.users.Filter(func(x *User) bool { return x.ID != u.ID })
	}
	if r.Count == 0 {
		k.list = k.list.Filter(func(x *MessageReaction) bool { return x != r })
	}
	k.mu.Unlock()
	k.tell(&k.onRemove, two(r, u))
	if r.Count == 0 {
		k.tell(&k.onDispose, two(r, u))
	}
}

// Collected are the reactions so far, one for each emoji.
func (k *ReactionCollector) Collected() Collection[*MessageReaction] {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.list
}

// Users is who has reacted so far.
func (k *ReactionCollector) Users() Collection[*User] {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.users
}

// Total is how many reactions there are, of all emojis together.
func (k *ReactionCollector) Total() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.total
}

// Empty forgets everything that was collected, and goes on.
func (k *ReactionCollector) Empty() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.list, k.users, k.total = nil, nil, 0
}

// OnCollect calls fn for every reaction that is collected. off ends it, here and with all the others.
func (k *ReactionCollector) OnCollect(fn func(reaction *MessageReaction, user *User)) (off func()) {
	return k.onCollected(fn)
}

// OnCreate is like OnCollect, but only for the first one with an emoji.
func (k *ReactionCollector) OnCreate(fn func(reaction *MessageReaction, user *User)) (off func()) {
	return k.add(&k.onCreate, fn)
}

// OnIgnore calls fn for every reaction that Filter rejects.
func (k *ReactionCollector) OnIgnore(fn func(reaction *MessageReaction, user *User)) (off func()) {
	return k.add(&k.onIgnore, fn)
}

// OnRemove calls fn when somebody takes a reaction back. It needs the option Dispose.
func (k *ReactionCollector) OnRemove(fn func(reaction *MessageReaction, user *User)) (off func()) {
	return k.add(&k.onRemove, fn)
}

// OnDispose is like OnRemove, but only for the last one with an emoji.
func (k *ReactionCollector) OnDispose(fn func(reaction *MessageReaction, user *User)) (off func()) {
	return k.add(&k.onDispose, fn)
}

// OnEnd calls fn at the end with everything that was collected and why it ended, see CollectorEnd.
func (k *ReactionCollector) OnEnd(fn func(collected Collection[*MessageReaction], reason string)) (off func()) {
	return k.atEnd(func() { fn(k.Collected(), k.EndReason()) })
}

// Next waits for the next reaction. If the collector ends before, the error is a CollectorError.
func (k *ReactionCollector) Next(ctx context.Context) (*MessageReaction, *User, error) {
	p, err := k.next(ctx, givePair)
	return p.a, p.b, err
}

func givePair(give func(pair[*MessageReaction, *User])) func(*MessageReaction, *User) {
	return func(r *MessageReaction, u *User) { give(pair[*MessageReaction, *User]{r, u}) }
}

// All goes through the reactions in a loop: for reaction, user := range collector.All(). It ends with the collector, and leaving
// it with break ends the collector.
func (k *ReactionCollector) All() iter.Seq2[*MessageReaction, *User] {
	return func(yield func(*MessageReaction, *User) bool) {
		for p := range k.all(givePair) {
			if !yield(p.a, p.b) {
				return
			}
		}
	}
}

// AwaitReactions collects reactions like CreateReactionCollector, but waits for the end and returns them.
func (m *Message) AwaitReactions(ctx context.Context, options ...AwaitReactionsOptions) (Collection[*MessageReaction], error) {
	if m.client == nil {
		return nil, errNoClient
	}
	k := m.CreateReactionCollector(options...)
	err := k.awaited(ctx, k.options.Errors)
	return k.Collected(), err
}
