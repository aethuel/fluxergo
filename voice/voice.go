// Package voice lets Fluxer bots play, receive and record audio and video in voice channels.
package voice

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
	protologger "github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/rest"
)

// Errors of this package.
var (
	// ErrClosed: the connection has ended, for example because the bot was removed from the channel.
	ErrClosed = errors.New("voice: connection closed")
	// ErrTimeout: the server did not grant access to the voice channel.
	ErrTimeout = errors.New("voice: no answer from the server")
	// ErrPeerToPeer: the call runs directly between two users, without a voice server.
	ErrPeerToPeer = errors.New("voice: direct connections are not supported")
	// ErrNotVoice: the channel is not a voice channel.
	ErrNotVoice = errors.New("voice: not a voice channel")
	// ErrListener: the bot may not speak here, e.g. as a listener on a stage.
	ErrListener = errors.New("voice: the bot may not speak in this channel")
)

const (
	joinTimeout = 15 * time.Second
	moveGrace   = 1500 * time.Millisecond
)

// Packet is a received Opus frame.
type Packet struct {
	UserID    fluxer.Snowflake
	Opus      []byte
	Sequence  uint16 // gaps mean lost packets
	Timestamp uint32 // time in 1/48000 seconds
}

type nullableID = rest.Nullable[fluxer.Snowflake]

// Option configures a connection.
type Option func(*Connection)

// WithReceiver calls fn for every frame of the others, in order per participant, otherwise
// concurrently. Without this option the bot downloads no audio.
func WithReceiver(fn func(*Packet)) Option { return func(c *Connection) { c.receive = fn } }

// WithVideoReceiver calls fn for every picture of the other participants (camera and
// screen). Without this option the bot downloads no video.
func WithVideoReceiver(fn func(*Picture)) Option { return func(c *Connection) { c.watch = fn } }

// WithSelfDeaf shows the bot as deafened.
func WithSelfDeaf() Option { return func(c *Connection) { c.deaf = true } }

// Connection is the connection to a voice channel.
type Connection struct {
	client  *fluxer.Client
	guild   fluxer.Snowflake
	receive func(*Packet)
	watch   func(*Picture)
	deaf    bool

	servers chan *fluxer.VoiceServer
	failed  chan error // rejections by the gateway
	done    chan struct{}
	once    sync.Once
	off     []func()
	playing sync.Mutex // only one stream of each kind runs at a time
	camera  sync.Mutex
	screen  sync.Mutex
	mic     *output

	mu                 sync.Mutex
	channel            fluxer.Snowflake
	connID             string
	called             chan struct{} // closed as soon as new credentials arrive
	pending            int           // credentials not processed yet
	absent             bool          // Fluxer currently lists the connection in no channel
	arrived            chan struct{} // closed as soon as the next connection is up
	room               *lksdk.Room
	crypt              *crypt // nil: the channel is not encrypted
	muted              bool
	filming, streaming bool
	err                error
}

func init() { lksdk.SetLogger(protologger.GetDiscardLogger()) } // otherwise the SDK writes to stderr

// Join joins a voice channel and waits until the connection is up. The client must
// be logged in. One connection per guild is possible.
func Join(ctx context.Context, client *fluxer.Client, guildID, channelID fluxer.Snowflake, opts ...Option) (*Connection, error) {
	if ch, ok := client.Channels.Get(channelID); ok && ch.Type != fluxer.ChannelVoice && ch.Type != fluxer.ChannelStage {
		return nil, ErrNotVoice // the server would not answer at all
	}
	c := &Connection{
		client: client, guild: guildID, channel: channelID,
		servers: make(chan *fluxer.VoiceServer, 4), failed: make(chan error, 1),
		done: make(chan struct{}), called: make(chan struct{}), arrived: make(chan struct{}),
	}
	c.mic = &output{c: c, name: "fluxergo", mime: webrtc.MimeTypeOpus, source: livekit.TrackSource_MICROPHONE}
	for _, o := range opts {
		o(c)
	}
	// Watch instead of On: Join may be called in a handler of the same guild.
	c.off = append(c.off,
		client.Watch(fluxer.Events.VoiceServerUpdate, func(v *fluxer.VoiceServer) {
			if v.GuildID == guildID {
				c.mu.Lock()
				close(c.called)
				c.pending++
				c.called = make(chan struct{})
				c.mu.Unlock()
				select {
				case c.servers <- v:
				case <-c.done:
				}
			}
		}),
		client.Watch(fluxer.Events.VoiceStateUpdate, c.stateChanged),
		client.Watch(fluxer.Events.Error, func(err error) {
			var ge *fluxer.GatewayError
			if errors.As(err, &ge) && (strings.HasPrefix(ge.Code, "VOICE_") || strings.HasPrefix(ge.Code, "STAGE_")) {
				select {
				case c.failed <- err:
				default:
				}
			}
		}),
	)
	if err := client.UpdateVoiceState(ctx, c.state(fluxer.Set(channelID))); err != nil {
		c.close(err)
		return nil, err
	}
	t := time.NewTimer(joinTimeout)
	defer t.Stop()
	var err error
	select {
	case v := <-c.servers:
		if err = c.connect(ctx, v); err == nil {
			go c.follow()
			return c, nil
		}
	case err = <-c.failed:
	case <-t.C:
		err = ErrTimeout
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.leave(err)
	return nil, err
}

func (c *Connection) state(channel nullableID) fluxer.VoiceUpdate {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := fluxer.VoiceUpdate{GuildID: c.guild, ChannelID: channel, SelfMute: c.muted, SelfDeaf: c.deaf, SelfVideo: c.filming, SelfStream: c.streaming}
	if c.connID != "" {
		u.ConnectionID = fluxer.Set(c.connID)
	}
	return u
}

// New credentials arrive when the bot is moved or the voice server changes.
func (c *Connection) follow() {
	for {
		select {
		case v := <-c.servers:
			ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
			err := c.connect(ctx, v)
			cancel()
			if err != nil {
				c.leave(err)
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *Connection) stateChanged(v *fluxer.VoiceState) {
	me := c.client.User()
	if v.GuildID != c.guild || me == nil || v.UserID != me.ID {
		return
	}
	c.mu.Lock()
	mine := v.ConnectionID == c.connID
	if mine {
		c.absent = v.ChannelID == ""
		if !c.absent {
			c.channel = v.ChannelID
		}
	}
	room := c.room
	c.mu.Unlock()
	if mine && v.ChannelID == "" {
		c.gone(room, false)
	}
}

// Fluxer reports both a kick and a move as "left the channel"; for a move, new credentials
// arrive at almost the same time. lost: the voice server itself hung up.
func (c *Connection) gone(room *lksdk.Room, lost bool) {
	c.mu.Lock()
	called, moving := c.called, c.pending > 0 || c.room != room
	c.mu.Unlock()
	if moving {
		return
	}
	go func() {
		t := time.NewTimer(moveGrace)
		defer t.Stop()
		select {
		case <-called:
		case <-c.done:
		case <-t.C:
			c.mu.Lock()
			over := c.room == room && (lost || c.absent)
			c.mu.Unlock()
			if over {
				c.close(ErrClosed)
			}
		}
	}()
}

// Format of the LiveKit identity: "user_<id>_<connection>"
func userID(identity string) fluxer.Snowflake {
	id, _, _ := strings.Cut(strings.TrimPrefix(identity, "user_"), "_")
	return fluxer.Snowflake(id)
}

// PlayFile plays an Ogg Opus file and returns when it is over.
func (c *Connection) PlayFile(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return c.PlayOgg(ctx, f)
}

// PlayOgg plays an Ogg Opus stream, e.g. the output of ffmpeg.
func (c *Connection) PlayOgg(ctx context.Context, r io.Reader) error {
	src, err := NewOggSource(r)
	if err != nil {
		return err
	}
	return c.Play(ctx, src)
}

// Play plays Opus frames in time until src or ctx ends or the connection closes.
// Concurrent calls run one after another.
func (c *Connection) Play(ctx context.Context, src Source) error {
	c.playing.Lock()
	defer c.playing.Unlock()
	if _, err := c.mic.track(ctx); err != nil {
		return err
	}
	return c.pace(ctx, c.mic, func() ([]byte, time.Duration, error) {
		p, err := src.NextFrame()
		return p, frameDuration(p), err
	})
}

// SetMute visibly mutes or unmutes the bot's microphone.
func (c *Connection) SetMute(ctx context.Context, muted bool) error {
	c.mu.Lock()
	c.muted = muted
	channel := c.channel
	c.mu.Unlock()
	return c.client.UpdateVoiceState(ctx, c.state(fluxer.Set(channel)))
}

// Move switches to another voice channel of the same guild and waits until the
// connection is up there. If the server refuses, the bot stays where it is.
func (c *Connection) Move(ctx context.Context, channelID fluxer.Snowflake) error {
	if ch, ok := c.client.Channels.Get(channelID); ok && ch.Type != fluxer.ChannelVoice && ch.Type != fluxer.ChannelStage {
		return ErrNotVoice
	}
	select {
	case <-c.failed: //nolint:errcheck // old rejection
	default:
	}
	c.mu.Lock()
	arrived, here := c.arrived, c.channel == channelID
	c.mu.Unlock()
	if here {
		return nil
	}
	if err := c.client.UpdateVoiceState(ctx, c.state(fluxer.Set(channelID))); err != nil {
		return err
	}
	t := time.NewTimer(joinTimeout)
	defer t.Stop()
	select {
	case <-arrived:
		return nil
	case err := <-c.failed:
		return err
	case <-c.done:
		return c.Err()
	case <-t.C:
		return ErrTimeout
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ChannelID is the current channel.
func (c *Connection) ChannelID() fluxer.Snowflake {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.channel
}

// Leave leaves the channel.
func (c *Connection) Leave() { c.leave(ErrClosed) }

// Done is closed as soon as the connection has ended.
func (c *Connection) Done() <-chan struct{} { return c.done }

// Err is the reason the connection ended, otherwise nil.
func (c *Connection) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Connection) leave(cause error) {
	c.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.client.UpdateVoiceState(ctx, c.state(fluxer.Null[fluxer.Snowflake]()))
		c.shutdown(cause)
	})
}

// Ends without signing off at the gateway.
func (c *Connection) close(cause error) { c.once.Do(func() { c.shutdown(cause) }) }

func (c *Connection) shutdown(cause error) {
	c.mu.Lock()
	c.err = cause
	room := c.room
	c.mu.Unlock()
	close(c.done)
	for _, off := range c.off {
		off()
	}
	if room != nil {
		room.Disconnect()
	}
}

// Recorder writes received frames of a user to an Ogg Opus file, see WithReceiver.
type Recorder struct {
	mu  sync.Mutex
	ogg *oggWriter
}

// NewRecorder starts a recording.
func NewRecorder(w io.Writer) (*Recorder, error) {
	o, err := newOggWriter(w, rand.Uint32())
	return &Recorder{ogg: o}, err
}

// Write appends a frame. Only frames of a single user belong in one recording.
func (r *Recorder) Write(p *Packet) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ogg.write(p.Opus, frameDuration(p.Opus))
}
