package voice

import (
	"bytes"
	"context"
	"io"
	"iter"
	"maps"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/pion/opus"

	fluxer "github.com/aethuel/fluxergo"
)

// AudioPacket is a received Opus packet, usually 20 ms of sound.
type AudioPacket struct {
	UserID    fluxer.Snowflake
	Payload   []byte // Opus
	Sequence  uint16 // gaps mean lost packets
	Timestamp uint32 // when it was said, in 1/48000 seconds
}

// EndType is one of EndBehaviorType.
type EndType string

// EndBehaviorType is when an AudioReceiveStream ends: only with Close, when somebody has stopped speaking for a while, or when
// nothing at all has arrived for a while, for example because they are muted.
var EndBehaviorType = struct{ Manual, AfterSilence, AfterInactivity EndType }{"manual", "after silence", "after inactivity"}

// EndBehavior is when a stream ends, and after how long. AfterSilence first waits until they speak at all.
type EndBehavior struct {
	Behavior EndType // EndBehaviorType.Manual without it
	Duration time.Duration
}

// AudioReceiveStreamOptions are all optional.
type AudioReceiveStreamOptions struct {
	End    EndBehavior
	Screen bool // the sound of their shared screen instead of the microphone
}

// Fluxer's app sends packets all the time while the microphone is on, with silence in them while nobody speaks. So what counts is the
// first packet with a sound in it, and how long there has been none. The app shows it with the same values.
const (
	audible     = 0.0003
	speakingEnd = 220 * time.Millisecond
)

type trackKey struct {
	user   fluxer.Snowflake
	screen bool
}

// VoiceReceiver is VoiceConnection.Receiver. It only downloads what somebody has asked for, and nothing at all while the bot is
// deaf. To hear something, join with SelfDeaf: new(false).
type VoiceReceiver struct {
	// Speaking tells who is speaking.
	Speaking *SpeakingMap

	c      *VoiceConnection
	mu     sync.Mutex
	audio  map[trackKey]*AudioReceiveStream
	video  map[trackKey]*VideoReceiveStream
	recent map[fluxer.Snowflake][]*AudioPacket // of those who have just begun to speak
	closed bool
	hint   sync.Once
}

// listens tells beginners why nothing arrives.
func (r *VoiceReceiver) listens() {
	if r.c.deaf() {
		r.hint.Do(func() {
			r.c.log().Warn("voice: the bot is deaf and receives nothing. To hear, join with SelfDeaf: new(false)")
		})
	}
	r.c.choose()
}

func newReceiver(c *VoiceConnection) *VoiceReceiver {
	r := &VoiceReceiver{c: c, audio: map[trackKey]*AudioReceiveStream{}, video: map[trackKey]*VideoReceiveStream{}, recent: map[fluxer.Snowflake][]*AudioPacket{}}
	r.Speaking = &SpeakingMap{r: r, users: map[fluxer.Snowflake]*speaker{}}
	return r
}

// Subscribe lets the bot hear somebody. There is one stream for each person, calling it again returns the same one.
// In a handler of Speaking.OnStart nothing is missing at the beginning. The bot must not be deaf, see SelfDeaf.
func (r *VoiceReceiver) Subscribe(userID fluxer.Snowflake, options ...AudioReceiveStreamOptions) *AudioReceiveStream {
	o := first(options)
	key := trackKey{userID, o.Screen}
	r.mu.Lock()
	if s := r.audio[key]; s != nil {
		r.mu.Unlock()
		return s
	}
	s := &AudioReceiveStream{UserID: userID, End: o.End, pipe: newPipe[*AudioPacket](3000)}
	s.leave = func() {
		r.mu.Lock()
		if r.audio[key] == s {
			delete(r.audio, key)
		}
		r.mu.Unlock()
		r.c.choose()
	}
	if r.closed {
		s.leave = nil
		s.close()
	} else {
		r.audio[key] = s
	}
	if !o.Screen {
		for _, p := range r.recent[userID] {
			s.push(p, true)
		}
	}
	r.mu.Unlock()
	r.listens()
	return s
}

// Subscriptions are the microphones the bot is listening to, by user.
func (r *VoiceReceiver) Subscriptions() map[fluxer.Snowflake]*AudioReceiveStream {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[fluxer.Snowflake]*AudioReceiveStream, len(r.audio))
	for key, s := range r.audio {
		if !key.screen {
			out[key.user] = s
		}
	}
	return out
}

// wants reports whether anybody needs what comes from there.
func (r *VoiceReceiver) wants(user fluxer.Snowflake, l line) bool {
	if r.c.deaf() {
		return false
	}
	listening := l == lineMic && r.Speaking.active()
	r.mu.Lock()
	defer r.mu.Unlock()
	key := trackKey{user, l == lineScreen || l == lineScreenSound}
	if l.isVideo() {
		return r.video[key] != nil
	}
	return listening || r.audio[key] != nil
}

// ear follows how loud somebody is.
type ear struct {
	dec     opus.Decoder
	works   bool
	numbers [sampleRate / 1000 * 120]float32
}

func (e *ear) hears(p []byte) bool { return e.loudness(p) >= audible }

// loudness is the average of a packet, between 0 and 1.
func (e *ear) loudness(p []byte) float64 {
	if !e.works {
		var err error
		if e.dec, err = opus.NewDecoderWithOutput(sampleRate, 1); err != nil {
			return float64(min(max(len(p)-len(SilenceFrame), 0), 1))
		}
		e.works = true
	}
	n, err := e.dec.DecodeToFloat32(p, e.numbers[:])
	if err != nil || n == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range e.numbers[:n] {
		sum += float64(x) * float64(x)
	}
	return math.Sqrt(sum / float64(n))
}

// level is what the voice server wants to know about each packet: 0 is as loud as possible, 127 is silence. Without it, the server tells
// nobody that the bot is speaking. It ignores what is quieter than 35, but everything people can hear should count.
func (e *ear) level(p []byte) uint8 {
	loud := e.loudness(p)
	if loud < audible {
		return 127
	}
	return uint8(max(0, min(30, -20*math.Log10(loud))))
}

// hear takes what somebody says. e belongs to the track it comes from.
func (r *VoiceReceiver) hear(p *AudioPacket, screen bool, e *ear) {
	listening := !screen && r.Speaking.active()
	r.mu.Lock()
	s := r.audio[trackKey{p.UserID, screen}]
	r.mu.Unlock()
	if s == nil && !listening {
		return
	}
	loud := false
	if listening || s.End.Behavior == EndBehaviorType.AfterSilence {
		loud = e.hears(p.Payload)
	}
	var since time.Duration
	if listening {
		since = r.Speaking.heard(p.UserID, loud)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if listening {
		r.remember(p, since)
	}
	if s = r.audio[trackKey{p.UserID, screen}]; s != nil { // again, it may have come in the meantime
		s.push(p, loud)
	}
}

// remember keeps the first second of what somebody says, and a little of what was before.
func (r *VoiceReceiver) remember(p *AudioPacket, speaksSince time.Duration) {
	switch list := r.recent[p.UserID]; {
	case speaksSince == 0: // not at all
		if len(list) >= 3 {
			list = list[len(list)-2:]
		}
		r.recent[p.UserID] = append(list, p)
	case speaksSince < time.Second:
		r.recent[p.UserID] = append(list, p)
	default:
		delete(r.recent, p.UserID)
	}
}

// forget: nothing more comes from this microphone.
func (r *VoiceReceiver) forget(user fluxer.Snowflake, screen bool) {
	if !screen {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.recent, user)
	}
}

// close ends all streams.
func (r *VoiceReceiver) close() {
	r.mu.Lock()
	r.closed = true
	audio, video := maps.Clone(r.audio), maps.Clone(r.video)
	r.mu.Unlock()
	for _, s := range audio {
		_ = s.Close()
	}
	for _, s := range video {
		_ = s.Close()
	}
}

// --- Who is speaking ---

// SpeakingMap is VoiceReceiver.Speaking. It follows everybody as soon as there is a handler, but only if the bot is not deaf.
type SpeakingMap struct {
	r       *VoiceReceiver
	mu      sync.Mutex
	users   map[fluxer.Snowflake]*speaker
	onStart hooks[func(fluxer.Snowflake)]
	onEnd   hooks[func(fluxer.Snowflake)]
}

type speaker struct {
	since time.Time
	quiet *time.Timer
}

// OnStart calls fn when somebody begins to speak, just like Fluxer's app shows it.
func (s *SpeakingMap) OnStart(fn func(userID fluxer.Snowflake)) (off func()) {
	return s.listen(&s.onStart, fn)
}

// OnEnd calls fn when somebody has stopped speaking.
func (s *SpeakingMap) OnEnd(fn func(userID fluxer.Snowflake)) (off func()) {
	return s.listen(&s.onEnd, fn)
}

func (s *SpeakingMap) listen(h *hooks[func(fluxer.Snowflake)], fn func(fluxer.Snowflake)) (off func()) {
	remove := h.add(fn)
	s.r.listens()
	return func() {
		remove()
		s.r.c.choose()
	}
}

// Users are those who are speaking right now, and since when.
func (s *SpeakingMap) Users() map[fluxer.Snowflake]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[fluxer.Snowflake]time.Time, len(s.users))
	for id, u := range s.users {
		out[id] = u.since
	}
	return out
}

func (s *SpeakingMap) active() bool { return len(s.onStart.all())+len(s.onEnd.all()) > 0 }

// heard returns since when they are speaking, 0 if they are not.
func (s *SpeakingMap) heard(user fluxer.Snowflake, loud bool) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[user]
	switch {
	case u != nil && loud:
		u.quiet.Reset(speakingEnd)
	case loud:
		u = &speaker{since: time.Now()}
		u.quiet = time.AfterFunc(speakingEnd, func() { s.silent(user, u) })
		s.users[user] = u
		s.tell(&s.onStart, user)
	case u == nil:
		return 0
	}
	return time.Since(u.since) + 1
}

func (s *SpeakingMap) silent(user fluxer.Snowflake, u *speaker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users[user] == u {
		delete(s.users, user)
		s.tell(&s.onEnd, user)
	}
}

func (s *SpeakingMap) tell(h *hooks[func(fluxer.Snowflake)], user fluxer.Snowflake) {
	for _, fn := range h.all() {
		s.r.c.m.tell(func() { (*fn)(user) })
	}
}

// --- Streams ---

// pipe hands things from one goroutine to another and never holds up the sender.
type pipe[T any] struct {
	mu     sync.Mutex
	list   []T
	limit  int
	more   chan struct{}
	closed bool
	leave  func()
}

func newPipe[T any](limit int) pipe[T] { return pipe[T]{limit: limit, more: make(chan struct{}, 1)} }

// put reports whether something old had to go for it, because nobody has fetched anything for a long time.
func (p *pipe[T]) put(x T) (lost bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	if len(p.list) >= p.limit {
		p.list, lost = p.list[1:], true
	}
	p.list = append(p.list, x)
	p.wake()
	return lost
}

func (p *pipe[T]) wake() {
	select {
	case p.more <- struct{}{}:
	default:
	}
}

func (p *pipe[T]) take(ctx context.Context) (x T, err error) {
	for {
		p.mu.Lock()
		if len(p.list) > 0 {
			x, p.list = p.list[0], p.list[1:]
			p.mu.Unlock()
			return x, nil
		}
		closed := p.closed
		p.mu.Unlock()
		if closed {
			p.wake() // for the others who are waiting
			return x, io.EOF
		}
		select {
		case <-p.more:
		case <-ctx.Done():
			return x, ctx.Err()
		}
	}
}

// close lets the reader still get what is there.
func (p *pipe[T]) close() {
	p.mu.Lock()
	was := p.closed
	p.closed = true
	p.wake()
	p.mu.Unlock()
	if !was && p.leave != nil {
		p.leave()
	}
}

// AudioReceiveStream is what somebody says, see VoiceReceiver.Subscribe. Read it in one of three ways: as an Ogg Opus file with
// Read, for example io.Copy(file, stream), packet by packet with Packets, or play it with CreateAudioResource(stream).
type AudioReceiveStream struct {
	UserID fluxer.Snowflake
	End    EndBehavior

	pipe[*AudioPacket]
	quiet *time.Timer // ends it

	// for Read
	file bytes.Buffer
	ogg  *oggWriter
	last *AudioPacket
	at   time.Time // when the last one was read
}

func (s *AudioReceiveStream) push(p *AudioPacket, loud bool) {
	s.put(p)
	if s.End.Behavior == EndBehaviorType.AfterInactivity || s.End.Behavior == EndBehaviorType.AfterSilence && loud {
		if s.quiet == nil {
			s.quiet = time.AfterFunc(s.End.Duration, func() { _ = s.Close() })
		} else {
			s.quiet.Reset(s.End.Duration)
		}
	}
}

// Close ends the stream. What has arrived before can still be read.
func (s *AudioReceiveStream) Close() error {
	s.close()
	return nil
}

// Packets goes through what arrives until the stream ends. It includes silence, as long as they are not muted.
func (s *AudioReceiveStream) Packets() iter.Seq[*AudioPacket] {
	return func(yield func(*AudioPacket) bool) {
		for {
			p, err := s.take(context.Background())
			if err != nil || !yield(p) {
				return
			}
		}
	}
}

// NextFrame waits for the next packet, so that a stream is also a Source.
func (s *AudioReceiveStream) NextFrame() ([]byte, error) {
	p, err := s.take(context.Background())
	if err != nil {
		return nil, err
	}
	return p.Payload, nil
}

// Read gives an Ogg Opus file, which every player understands. Where nothing arrived, there is silence, so that everything stays at
// its place in time.
func (s *AudioReceiveStream) Read(b []byte) (int, error) {
	if s.ogg == nil {
		s.ogg, _ = newOggWriter(&s.file, rand.Uint32())
	}
	for s.file.Len() == 0 {
		p, err := s.take(context.Background())
		if err != nil {
			return 0, err
		}
		if s.last != nil {
			gap := time.Duration(int32(p.Timestamp-s.last.Timestamp))*time.Second/sampleRate - frameDuration(s.last.Payload)
			gap = min(gap, time.Since(s.at)+time.Second) // strange numbers must not make it endless
			if gap > 2*frameTime {
				_ = s.ogg.silence(int(gap / frameTime))
			}
		}
		s.last, s.at = p, time.Now()
		_ = s.ogg.write(p.Payload, frameDuration(p.Payload))
	}
	return s.file.Read(b)
}

// VideoReceiveStreamOptions are all optional.
type VideoReceiveStreamOptions struct {
	Screen bool // their shared screen instead of the camera
}

// VideoReceiveStream is what somebody shows, see VoiceReceiver.SubscribeVideo.
type VideoReceiveStream struct {
	UserID fluxer.Snowflake
	Screen bool

	pipe[*Picture]
}

// SubscribeVideo lets the bot see somebody's camera or screen. The stream stays open while both are off. What arrives is encoded,
// as in a file, see Picture.Codec.
func (r *VoiceReceiver) SubscribeVideo(userID fluxer.Snowflake, options ...VideoReceiveStreamOptions) *VideoReceiveStream {
	key := trackKey{userID, first(options).Screen}
	r.mu.Lock()
	if s := r.video[key]; s != nil {
		r.mu.Unlock()
		return s
	}
	s := &VideoReceiveStream{UserID: userID, Screen: key.screen, pipe: newPipe[*Picture](150)}
	s.leave = func() {
		r.mu.Lock()
		if r.video[key] == s {
			delete(r.video, key)
		}
		r.mu.Unlock()
		r.c.choose()
	}
	if r.closed {
		s.leave = nil
		s.close()
	} else {
		r.video[key] = s
	}
	r.mu.Unlock()
	r.listens()
	return s
}

// see takes a picture. It reports whether one got lost, so that a whole one is needed.
func (r *VoiceReceiver) see(p *Picture) (lost bool) {
	r.mu.Lock()
	s := r.video[trackKey{p.UserID, p.Screen}]
	r.mu.Unlock()
	return s != nil && s.put(p)
}

// Pictures goes through what arrives until the stream ends.
func (s *VideoReceiveStream) Pictures() iter.Seq[*Picture] {
	return func(yield func(*Picture) bool) {
		for {
			p, err := s.take(context.Background())
			if err != nil || !yield(p) {
				return
			}
		}
	}
}

// Close ends the stream.
func (s *VideoReceiveStream) Close() error {
	s.close()
	return nil
}
