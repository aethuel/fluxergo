package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// SilenceFrame is an Opus packet with 20 ms of silence.
var SilenceFrame = []byte{0xf8, 0xff, 0xfe}

const (
	frameTime     = 20 * time.Millisecond
	silenceFrames = 5 // after a sound, otherwise the others hear its last bit stretched
)

// PlayerStatus is one of AudioPlayerStatus.
type PlayerStatus string

// AudioPlayerStatus is what a player can be doing. Buffering means that it waits for the first sound of the resource, and
// AutoPaused that there is no connection to play to.
var AudioPlayerStatus = struct{ Idle, Buffering, Playing, Paused, AutoPaused PlayerStatus }{"idle", "buffering", "playing", "paused", "autopaused"}

// NoSubscriber is one of NoSubscriberBehavior.
type NoSubscriber string

// NoSubscriberBehavior is what a player does while there is no connection to play to: wait for one, play on or stop.
var NoSubscriberBehavior = struct{ Pause, Play, Stop NoSubscriber }{"pause", "play", "stop"}

// CreateAudioPlayerOptions are all optional.
type CreateAudioPlayerOptions struct {
	NoSubscriber NoSubscriber // NoSubscriberBehavior.Pause without it
	// MaxMissedFrames is how often in a row the resource may have nothing to play until the player stops, 5 without it. Each time is
	// 20 ms of silence. For something that sometimes pauses, like a person, take more.
	MaxMissedFrames int
}

// AudioPlayerState is what a player is doing at one moment.
type AudioPlayerState struct {
	Status                  PlayerStatus
	Resource                *AudioResource // nil while it is idle
	PlaybackDuration        time.Duration  // with the silence that was put in while the resource had nothing to play
	MissedFrames            int            // how often in a row that has happened
	SilencePacketsRemaining int            // after pausing
}

// AudioPlayerError is why a resource could not be played to its end.
type AudioPlayerError struct {
	Err      error
	Resource *AudioResource
}

func (e *AudioPlayerError) Error() string { return "voice: resource: " + e.Err.Error() }
func (e *AudioPlayerError) Unwrap() error { return e.Err }

// ErrPlayed: a resource can only be played once. Create a new one to play it again.
var ErrPlayed = errors.New("voice: the resource was already played or belongs to another player")

// AudioPlayer plays audio resources, one at a time, to all connections that are subscribed to it. It can be used again and again. If
// you do not need it any more in the middle of a resource, stop it, otherwise it waits for another connection.
type AudioPlayer struct {
	m       machine[PlayerStatus, AudioPlayerState]
	options CreateAudioPlayerOptions
	wake    chan struct{}
	running bool
	due     time.Time // when the next packet has to go out
	subs    []*PlayerSubscription

	onError       hooks[func(*AudioPlayerError)]
	onSubscribe   hooks[func(*PlayerSubscription)]
	onUnsubscribe hooks[func(*PlayerSubscription)]
}

// CreateAudioPlayer creates a player. VoiceConnection.Subscribe connects it to a channel, and Play starts a resource.
func CreateAudioPlayer(options ...CreateAudioPlayerOptions) *AudioPlayer {
	p := &AudioPlayer{options: first(options), wake: make(chan struct{}, 1)}
	if p.options.NoSubscriber == "" {
		p.options.NoSubscriber = NoSubscriberBehavior.Pause
	}
	if p.options.MaxMissedFrames <= 0 {
		p.options.MaxMissedFrames = 5
	}
	p.m = newMachine(AudioPlayerState{Status: AudioPlayerStatus.Idle}, func(s AudioPlayerState) PlayerStatus { return s.Status }, p.log)
	return p
}

func (p *AudioPlayer) log() *slog.Logger {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if len(p.subs) > 0 {
		return p.subs[0].Connection.log()
	}
	return slog.Default()
}

// State is what the player is doing right now.
func (p *AudioPlayer) State() AudioPlayerState {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	return p.m.state
}

func (p *AudioPlayer) enters(ctx context.Context, status PlayerStatus) error {
	return p.m.enters(ctx, status)
}

// On calls fn every time the player gets into this state, for example Idle when a song is over. off ends it, and so does Off.
// Handlers never disturb the sound.
func (p *AudioPlayer) On(status PlayerStatus, fn func(old, now AudioPlayerState)) (off func()) {
	return p.m.listen(&status, fn)
}

// Off removes a handler of On and reports whether it was there. It has to be the same function, so keep it in a variable.
func (p *AudioPlayer) Off(status PlayerStatus, fn func(old, now AudioPlayerState)) bool {
	return p.m.forget(status, fn)
}

// OnStateChange calls fn every time the state changes.
func (p *AudioPlayer) OnStateChange(fn func(old, now AudioPlayerState)) (off func()) {
	return p.m.listen(nil, fn)
}

// OnError calls fn when a resource cannot be played, for example because the file is broken. The player is idle afterwards.
// Without a handler, errors are only in the log.
func (p *AudioPlayer) OnError(fn func(err *AudioPlayerError)) (off func()) { return p.onError.add(fn) }

// OnSubscribe calls fn when a connection starts listening to the player.
func (p *AudioPlayer) OnSubscribe(fn func(subscription *PlayerSubscription)) (off func()) {
	return p.onSubscribe.add(fn)
}

// OnUnsubscribe calls fn when a connection stops listening to the player.
func (p *AudioPlayer) OnUnsubscribe(fn func(subscription *PlayerSubscription)) (off func()) {
	return p.onUnsubscribe.add(fn)
}

// Playable are the connections that can play something right now.
func (p *AudioPlayer) Playable() (out []*VoiceConnection) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	for _, s := range p.playable() {
		out = append(out, s.Connection)
	}
	return out
}

func (p *AudioPlayer) playable() []*PlayerSubscription {
	return slices.DeleteFunc(slices.Clone(p.subs), func(s *PlayerSubscription) bool { return !s.ready.Load() })
}

// Play starts a resource and returns at once. What was playing before ends.
func (p *AudioPlayer) Play(resource *AudioResource) error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.state.Resource == resource && resource != nil {
		return nil
	}
	if resource == nil || !resource.take(p) {
		return ErrPlayed
	}
	if old := p.m.state.Resource; old != nil {
		old.close()
	}
	p.m.become(AudioPlayerState{Status: AudioPlayerStatus.Buffering, Resource: resource}, true)
	go resource.load()
	if !p.running {
		p.running, p.due = true, time.Now()
		go p.run()
	}
	p.nudge()
	return nil
}

// Pause stops where it is, Unpause goes on from there. It reports whether something was playing. With Pause(false) the few
// packets of silence are left out that keep the last sound from being stretched.
func (p *AudioPlayer) Pause(interpolateSilence ...bool) bool {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	now := p.m.state
	if now.Status != AudioPlayerStatus.Playing && now.Status != AudioPlayerStatus.AutoPaused {
		return false
	}
	now.Status, now.SilencePacketsRemaining = AudioPlayerStatus.Paused, silenceFrames
	if len(interpolateSilence) > 0 && !interpolateSilence[0] {
		now.SilencePacketsRemaining = 0
	}
	p.m.become(now, false)
	p.nudge()
	return true
}

// Unpause goes on after Pause. It reports whether the player was paused.
func (p *AudioPlayer) Unpause() bool {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	now := p.m.state
	if now.Status != AudioPlayerStatus.Paused {
		return false
	}
	now.Status, now.MissedFrames, now.SilencePacketsRemaining = AudioPlayerStatus.Playing, 0, 0
	p.m.become(now, false)
	p.nudge()
	return true
}

// Stop ends the resource, and the player is idle after a few packets of silence, with Stop(true) at once. It reports whether
// there was something to stop.
func (p *AudioPlayer) Stop(force ...bool) bool {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	now := p.m.state
	if now.Status == AudioPlayerStatus.Idle {
		return false
	}
	if now.Status != AudioPlayerStatus.Playing || first(force) || !now.Resource.fade() {
		p.finish()
	}
	return true
}

// finish makes the player idle. mu must be held.
func (p *AudioPlayer) finish() {
	if r := p.m.state.Resource; r != nil {
		r.close()
	}
	p.m.become(AudioPlayerState{Status: AudioPlayerStatus.Idle}, false)
	p.nudge()
}

func (p *AudioPlayer) nudge() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// run sends a packet whenever one is due, as long as the player has something to do.
func (p *AudioPlayer) run() {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		d, more := p.step()
		switch {
		case !more:
			return
		case d == 0: // nothing to send until something changes
			<-p.wake
			p.due = time.Now()
			continue
		}
		// Relative to the clock instead of the last packet, so that delays do not add up.
		p.due = p.due.Add(d)
		if time.Since(p.due) > 200*time.Millisecond {
			p.due = time.Now() // after a long gap, do not catch up all at once
		}
		timer.Reset(time.Until(p.due))
		<-timer.C
	}
}

// step sends the next packet and returns how long it lasts.
func (p *AudioPlayer) step() (d time.Duration, more bool) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	now := p.m.state
	switch now.Status {
	case AudioPlayerStatus.Idle:
		p.running = false
		return 0, false
	case AudioPlayerStatus.Buffering:
		if !now.Resource.loaded() {
			return 0, true
		}
		now.Status = AudioPlayerStatus.Playing
		p.m.become(now, false)
	}
	ready := p.playable()
	if now.Status == AudioPlayerStatus.AutoPaused && len(ready) > 0 {
		now.Status, now.MissedFrames, now.SilencePacketsRemaining = AudioPlayerStatus.Playing, 0, 0
		p.m.become(now, false)
	}
	if now.Status != AudioPlayerStatus.Playing {
		if now.SilencePacketsRemaining == 0 {
			return 0, true
		}
		p.m.state.SilencePacketsRemaining--
		p.send(ready, SilenceFrame, frameTime)
		return frameTime, true
	}
	if len(ready) == 0 {
		switch p.options.NoSubscriber {
		case NoSubscriberBehavior.Pause:
			now.Status = AudioPlayerStatus.AutoPaused
			p.m.become(now, false)
			return 0, true
		case NoSubscriberBehavior.Stop:
			p.finish()
			return 0, true
		}
	}
	packet, d, err := now.Resource.read()
	switch {
	case errors.Is(err, errNothing): // for the moment
		if p.m.state.MissedFrames++; p.m.state.MissedFrames >= p.options.MaxMissedFrames && !now.Resource.fade() {
			p.finish()
			return 0, true
		}
		packet, d = SilenceFrame, frameTime
	case err != nil:
		if err = now.Resource.failure(); err != nil {
			p.fail(&AudioPlayerError{err, now.Resource})
		}
		p.finish()
		return 0, true
	default:
		p.m.state.MissedFrames = 0
	}
	p.m.state.PlaybackDuration += d
	p.send(ready, packet, d)
	return d, true
}

func (p *AudioPlayer) send(to []*PlayerSubscription, packet []byte, d time.Duration) {
	for _, s := range to {
		select {
		case s.packets <- playerPacket{packet, d, p.due}:
		default: // this connection does not keep up, the others must not wait for it
		}
	}
}

func (p *AudioPlayer) fail(err *AudioPlayerError) {
	handlers := p.onError.all()
	if len(handlers) == 0 {
		p.m.tell(func() { p.log().Error("voice: cannot play the resource", "error", err.Err) })
	}
	for _, fn := range handlers {
		p.m.tell(func() { (*fn)(err) })
	}
}

// --- Subscriptions ---

// PlayerSubscription is a connection that plays what a player plays, see VoiceConnection.Subscribe.
type PlayerSubscription struct {
	Connection *VoiceConnection
	Player     *AudioPlayer

	packets chan playerPacket
	ready   atomic.Bool // the connection can play something
	once    sync.Once
	ctx     context.Context //nolint:containedctx // ends with the subscription
	stop    context.CancelFunc
}

type playerPacket struct {
	opus []byte
	d    time.Duration
	at   time.Time
}

func newSubscription(c *VoiceConnection, p *AudioPlayer) *PlayerSubscription {
	s := &PlayerSubscription{Connection: c, Player: p, packets: make(chan playerPacket, 10)}
	s.ctx, s.stop = context.WithCancel(context.Background())
	p.m.mu.Lock()
	p.subs = append(p.subs, s)
	p.m.mu.Unlock()
	for _, fn := range p.onSubscribe.all() {
		p.m.tell(func() { (*fn)(s) })
	}
	go s.run()
	return s
}

// Unsubscribe ends it. The player plays on for the other connections.
func (s *PlayerSubscription) Unsubscribe() {
	s.once.Do(func() {
		s.stop()
		p := s.Player
		p.m.mu.Lock()
		p.subs = slices.DeleteFunc(slices.Clone(p.subs), func(x *PlayerSubscription) bool { return x == s })
		p.m.mu.Unlock()
		s.ready.Store(false)
		s.Connection.unsubscribed(s)
		for _, fn := range p.onUnsubscribe.all() {
			p.m.tell(func() { (*fn)(s) })
		}
	})
}

// run passes the packets on whenever the connection is up. In between, the player knows that this one is not ready.
func (s *PlayerSubscription) run() {
	c := s.Connection
	for tries := 0; c.enters(s.ctx, VoiceConnectionStatus.Ready) == nil; {
		ctx, stop := c.whileReady(s.ctx)
		err := c.mic.begin(ctx)
		if err == nil {
			tries = 0
			s.ready.Store(true)
			s.Player.nudge()
			err = s.pass(ctx)
			s.ready.Store(false)
			for len(s.packets) > 0 {
				<-s.packets
			}
		}
		if ctx.Err() == nil {
			if tries++; tries == 2 { // once, and not if the connection is just about to move
				c.fail(err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(250 * time.Millisecond): // a listener on a stage may become a speaker
			}
		}
		stop()
	}
}

func (s *PlayerSubscription) pass(ctx context.Context) error {
	for {
		select {
		case p := <-s.packets:
			if err := s.Connection.mic.send(ctx, p.opus, p.d, p.at); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
