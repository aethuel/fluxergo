// Package voice lets Fluxer bots play, receive and record audio and video in voice channels.
package voice

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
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
	// ErrDestroyed: the connection was ended with Destroy, or the client was.
	ErrDestroyed = errors.New("voice: the connection is destroyed")
	// ErrDisconnected: the connection has ended, for example because somebody removed the bot from the channel.
	ErrDisconnected = errors.New("voice: disconnected from the channel")
	// ErrTimeout: the server did not grant access to the voice channel.
	ErrTimeout = errors.New("voice: no answer from the server")
	// ErrPeerToPeer: the call runs directly between the participants. User accounts join it with PeerToPeer, bots cannot.
	ErrPeerToPeer = errors.New("voice: this call runs directly between the participants")
	// ErrUnreachable: no way to the others was found, neither directly nor through the voice server.
	ErrUnreachable = errors.New("voice: the others cannot be reached")
	// ErrNoAnswer: it stopped ringing and nobody came.
	ErrNoAnswer = errors.New("voice: nobody answered")
	// ErrFormat: nobody in a direct call can play this video. H.264 and VP8 always work.
	ErrFormat = errors.New("voice: nobody in the call can play this video format")
	// ErrNotVoice: the channel is not a voice channel.
	ErrNotVoice = errors.New("voice: not a voice channel")
	// ErrListener: the bot may not speak here, for example as a listener on a stage. A player goes on as soon as it may.
	ErrListener = errors.New("voice: the bot may not speak in this channel")
)

const (
	joinTimeout = 15 * time.Second
	moveGrace   = 1500 * time.Millisecond
)

// ConnectionStatus is one of VoiceConnectionStatus.
type ConnectionStatus string

// VoiceConnectionStatus is what a connection can be doing: asking Fluxer for a place in the channel (Signalling), connecting to
// the voice server (Connecting), being there (Ready), having lost it until Rejoin (Disconnected) or for good (Destroyed).
var VoiceConnectionStatus = struct{ Signalling, Connecting, Ready, Disconnected, Destroyed ConnectionStatus }{
	"signalling", "connecting", "ready", "disconnected", "destroyed",
}

// DisconnectReason is one of VoiceConnectionDisconnectReason.
type DisconnectReason string

// VoiceConnectionDisconnectReason is why a connection is disconnected.
var VoiceConnectionDisconnectReason = struct {
	WebSocketClose     DisconnectReason // the voice server cannot be reached any more
	AdapterUnavailable DisconnectReason // the client has no connection to Fluxer itself
	EndpointRemoved    DisconnectReason // somebody has removed the bot, or the channel is gone
	Manual             DisconnectReason // Disconnect was called
}{"websocket close", "adapter unavailable", "endpoint removed", "manual"}

// VoiceConnectionState is what a connection is doing at one moment.
type VoiceConnectionState struct {
	Status       ConnectionStatus
	Reason       DisconnectReason    // only with Disconnected
	Err          error               // what went wrong, if something did
	Subscription *PlayerSubscription // the player it is listening to
}

// JoinVoiceChannelOptions say where to go and how.
type JoinVoiceChannelOptions struct {
	ChannelID fluxer.Snowflake
	GuildID   fluxer.Snowflake // empty: the call in a direct message, only for user accounts
	SelfMute  bool             // the bot is shown as muted, and nobody hears it
	// SelfDeaf: the bot is shown as deafened, and it hears nobody, which saves traffic. As in discord.js, bots are deaf unless it is
	// new(false). User accounts are not.
	SelfDeaf *bool

	// What only Fluxer has, and only for user accounts.

	// PeerToPeer lets calls run directly between the participants, without a voice server, where the instance offers that. Everybody
	// in the call then learns the IP address of the others. If nobody can be reached that way, the call moves to the voice server.
	PeerToPeer bool
	// ICEServers are STUN or TURN servers in addition to those of the instance, for direct calls between different networks.
	ICEServers []webrtc.ICEServer
}

type nullableID = rest.Nullable[fluxer.Snowflake]

// VoiceConnection is the connection to a voice channel.
type VoiceConnection struct {
	// Receiver lets the bot hear and see the others.
	Receiver *VoiceReceiver

	m       machine[ConnectionStatus, VoiceConnectionState]
	client  *fluxer.Client
	guild   fluxer.Snowflake
	rings   bool // Call has rung the others
	onError hooks[func(error)]
	life    context.Context //nolint:containedctx // until Destroy
	end     context.CancelFunc
	asking  chan struct{} // full while somebody talks to the gateway
	servers chan *fluxer.VoiceServer
	failed  chan error // why the gateway or the voice server refused
	tracks  queue      // chooses what to receive
	off     []func()
	camera  reel
	screen  reel
	mic     *output

	// m.mu protects the rest.
	config             JoinVoiceChannelOptions
	attempts           int
	ending             bool            // Destroy was called
	waits              bool            // somebody waits for an answer
	stay               context.Context //nolint:containedctx // until it is disconnected
	leave              context.CancelCauseFunc
	phase              context.Context //nolint:containedctx // as long as it is ready
	endPhase           context.CancelFunc
	up                 chan struct{} // closed when it is ready the next time
	channel            fluxer.Snowflake
	connID             string
	called             chan struct{} // closed as soon as new credentials arrive
	pending            int           // credentials not processed yet
	absent             bool          // Fluxer currently lists the connection in no channel
	broken             bool          // the voice server has hung up
	mistaken           bool          // probably by mistake, see askTwice
	round              int           // counts the rooms and meshes
	since              time.Time     // when the last one was up
	unwanted           time.Time     // when the server last refused a direct call
	arrived            chan struct{} // closed as soon as there is another room or mesh
	room               *lksdk.Room
	mesh               *mesh                 // instead of room in a direct call
	waiting            []*fluxer.VoiceSignal // for the mesh
	hangUp             func()                // ends room or mesh and what belongs to it
	watched            map[webrtc.TrackLocal]bool
	chosen             map[string]bool // the tracks of the others that we receive
	crypt              *crypt          // nil: the channel is not encrypted
	filming, streaming bool
}

func init() { lksdk.SetLogger(protologger.GetDiscardLogger()) } // otherwise the SDK writes to stderr

// desk knows all connections, and which of them wait for an answer. The gateway does not say whom a refusal is for.
var desk struct {
	sync.Mutex
	all   []*VoiceConnection
	asked []*VoiceConnection
	taken error
}

// JoinVoiceChannel joins a voice channel and waits until the connection is up.
// There is one connection per guild: if it already exists, it moves to the channel and is returned.
func JoinVoiceChannel(ctx context.Context, client *fluxer.Client, options JoinVoiceChannelOptions) (*VoiceConnection, error) {
	options = options.complete(client)
	c, known, err := connectionFor(client, options)
	if err != nil {
		return nil, err
	}
	if known {
		switch err := c.Rejoin(ctx, options); {
		case err == nil:
			return c, nil
		case errors.Is(err, ErrDestroyed) && ctx.Err() == nil: // in the meantime
			return JoinVoiceChannel(ctx, client, options)
		default:
			return nil, err
		}
	}
	err = c.askTwice(ctx)
	if err == nil && client.Call(options.ChannelID) == nil {
		err = c.keepCall(ctx)
	}
	<-c.asking
	if err != nil {
		c.destroy(!refused(err)) // never got in, and signing off would end another connection of this client
		return nil, err
	}
	return c, nil
}

func refused(err error) bool {
	_, ok := errors.AsType[*fluxer.GatewayError](err)
	return ok
}

// connectionFor returns the connection of the guild, or a new one that is already asking.
func connectionFor(client *fluxer.Client, options JoinVoiceChannelOptions) (c *VoiceConnection, known bool, err error) {
	desk.Lock()
	defer desk.Unlock()
	for _, c := range desk.all {
		if c.client == client && c.guild == options.GuildID && (c.guild != "" || c.ChannelID() == options.ChannelID) {
			return c, true, nil
		}
	}
	if !fits(client, options.GuildID, options.ChannelID) {
		return nil, false, ErrNotVoice // the server would not answer at all
	}
	c = newConnection(client, options)
	c.asking <- struct{}{}
	c.watch()
	go c.follow()
	desk.all = append(desk.all, c)
	return c, false, nil
}

// complete sets what depends on the account.
func (o JoinVoiceChannelOptions) complete(client *fluxer.Client) JoinVoiceChannelOptions {
	if o.SelfDeaf == nil {
		o.SelfDeaf = new(!client.Options().UserAccount)
	}
	return o
}

func newConnection(client *fluxer.Client, options JoinVoiceChannelOptions) *VoiceConnection {
	options = options.complete(client)
	c := &VoiceConnection{
		client: client, guild: options.GuildID, channel: options.ChannelID, config: options,
		asking: make(chan struct{}, 1), servers: make(chan *fluxer.VoiceServer, 1), failed: make(chan error, 1),
		called: make(chan struct{}), arrived: make(chan struct{}), up: make(chan struct{}),
	}
	c.life, c.end = context.WithCancel(context.Background())
	c.stay, c.leave = context.WithCancelCause(c.life)
	c.phase, c.endPhase = context.WithCancel(c.life)
	c.endPhase()
	c.m = newMachine(VoiceConnectionState{Status: VoiceConnectionStatus.Signalling}, func(s VoiceConnectionState) ConnectionStatus { return s.Status }, c.log)
	c.m.final = &VoiceConnectionStatus.Destroyed
	c.mic = &output{c: c, name: "fluxergo", mime: webrtc.MimeTypeOpus, source: livekit.TrackSource_MICROPHONE}
	c.Receiver = newReceiver(c)
	c.tracks.failed = c.panicked
	return c
}

// GetVoiceConnection returns the connection in a guild, nil without one. If several clients run in this program, name the one it
// is about.
func GetVoiceConnection(guildID fluxer.Snowflake, client ...*fluxer.Client) *VoiceConnection {
	for _, c := range GetVoiceConnections(client...) {
		if c.guild == guildID {
			return c
		}
	}
	return nil
}

// GetVoiceConnections returns all connections of this program, or those of a client.
func GetVoiceConnections(client ...*fluxer.Client) []*VoiceConnection {
	desk.Lock()
	defer desk.Unlock()
	return slices.DeleteFunc(slices.Clone(desk.all), func(c *VoiceConnection) bool {
		return len(client) > 0 && c.client != client[0]
	})
}

func fits(client *fluxer.Client, guild, channel fluxer.Snowflake) bool {
	ch := client.Channels.Cache.Get(channel)
	if ch == nil {
		return true // the server decides
	}
	if guild == "" {
		return ch.Type == fluxer.ChannelType.DM || ch.Type == fluxer.ChannelType.GroupDM
	}
	return ch.IsVoiceBased()
}

func (c *VoiceConnection) log() *slog.Logger {
	if l := c.client.Options().Logger; l != nil {
		return l
	}
	return slog.Default()
}

// --- State ---

// State is what the connection is doing right now.
func (c *VoiceConnection) State() VoiceConnectionState {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.m.state
}

func (c *VoiceConnection) enters(ctx context.Context, status ConnectionStatus) error {
	return c.m.enters(ctx, status)
}

// On calls fn every time the connection gets into this state. off ends it, and so does Off.
// If the voice server fails, the connection first tries to come back by itself, so Disconnected is final unless you call Rejoin.
func (c *VoiceConnection) On(status ConnectionStatus, fn func(old, now VoiceConnectionState)) (off func()) {
	return c.m.listen(&status, fn)
}

// Off removes a handler of On and reports whether it was there. It has to be the same function, so keep it in a variable.
func (c *VoiceConnection) Off(status ConnectionStatus, fn func(old, now VoiceConnectionState)) bool {
	return c.m.forget(status, fn)
}

// OnStateChange calls fn every time the state changes.
func (c *VoiceConnection) OnStateChange(fn func(old, now VoiceConnectionState)) (off func()) {
	return c.m.listen(nil, fn)
}

// OnError calls fn when something does not work, for example because the bot may not speak in the channel. Without a handler,
// errors are only in the log.
func (c *VoiceConnection) OnError(fn func(err error)) (off func()) { return c.onError.add(fn) }

func (c *VoiceConnection) fail(err error) {
	handlers := c.onError.all()
	if len(handlers) == 0 {
		c.log().Error("voice: connection", "guild", c.guild, "channel", c.ChannelID(), "error", err)
	}
	for _, fn := range handlers {
		c.m.tell(func() { (*fn)(err) })
	}
}

func (c *VoiceConnection) panicked(r any) {
	c.log().Error("voice: panic", "panic", r, "stack", string(debug.Stack()))
	c.fail(fmt.Errorf("voice: panic: %v", r))
}

// become changes the state. m.mu must be held.
func (c *VoiceConnection) become(status ConnectionStatus, reason DisconnectReason, err error) {
	now := c.m.state
	now.Status, now.Reason, now.Err = status, reason, err
	c.endPhase()
	switch status {
	case VoiceConnectionStatus.Ready:
		c.attempts = 0
		c.phase, c.endPhase = context.WithCancel(c.stay)
		close(c.up)
		c.up = make(chan struct{})
	case VoiceConnectionStatus.Disconnected:
		c.leave(cmp.Or(err, ErrDisconnected))
	case VoiceConnectionStatus.Destroyed:
		c.leave(ErrDestroyed)
	case VoiceConnectionStatus.Signalling:
		if c.stay.Err() != nil {
			c.stay, c.leave = context.WithCancelCause(c.life)
		}
	}
	c.m.become(now, false)
}

// whileReady is ctx until the connection is not ready any more.
func (c *VoiceConnection) whileReady(ctx context.Context) (context.Context, context.CancelFunc) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return both(ctx, c.phase)
}

// whileThere is ctx until the connection has left the channel for good. Moving and coming back do not count.
func (c *VoiceConnection) whileThere(ctx context.Context) (context.Context, context.CancelFunc) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return both(ctx, c.stay)
}

func both(ctx, other context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	unlink := context.AfterFunc(other, func() { stop(context.Cause(other)) })
	return ctx, func() { unlink(); stop(context.Canceled) }
}

// JoinConfig is where the connection is, or wants to be, and how. To change only a part of it, take it as a start for Rejoin.
func (c *VoiceConnection) JoinConfig() JoinVoiceChannelOptions {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.config
}

// ChannelID is the channel the connection is in.
func (c *VoiceConnection) ChannelID() fluxer.Snowflake {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.channel
}

// RejoinAttempts is how often the connection has tried to come back since it was ready.
func (c *VoiceConnection) RejoinAttempts() int {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.attempts
}

func (c *VoiceConnection) deaf() bool {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return *c.config.SelfDeaf
}

func (c *VoiceConnection) muted() bool {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.config.SelfMute
}

// Ping is how long a packet to the voice server and back takes, 0 as long as it is not known. In a direct call it is the average
// of the others.
func (c *VoiceConnection) Ping() time.Duration {
	c.m.mu.Lock()
	m, room := c.mesh, c.room
	c.m.mu.Unlock()
	var all []*webrtc.PeerConnection
	switch {
	case m != nil:
		m.wait(func() {
			for _, p := range m.peers {
				if p.state == connected && p.pc != nil {
					all = append(all, p.pc)
				}
			}
		})
	case room != nil:
		all = append(all, room.LocalParticipant.GetSubscriberPeerConnection(), room.LocalParticipant.GetPublisherPeerConnection())
	}
	var sum, n float64
	for _, pc := range all {
		if pc == nil || pc.SCTP() == nil || pc.SCTP().Transport() == nil {
			continue
		}
		if s, ok := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePairStats(); ok && s.CurrentRoundTripTime > 0 {
			sum, n = sum+s.CurrentRoundTripTime, n+1
		}
	}
	if n == 0 {
		return 0
	}
	return time.Duration(sum / n * float64(time.Second))
}

// Subscribe lets the connection play what the player plays. Several connections can listen to the same player, but a connection
// only to one: this ends the subscription it had before. It returns nil if the connection is destroyed.
func (c *VoiceConnection) Subscribe(player *AudioPlayer) *PlayerSubscription {
	c.m.mu.Lock()
	old := c.m.state.Subscription
	if c.m.state.Status == VoiceConnectionStatus.Destroyed {
		c.m.mu.Unlock()
		return nil
	}
	if old != nil && old.Player == player {
		c.m.mu.Unlock()
		return old
	}
	s := newSubscription(c, player)
	now := c.m.state
	now.Subscription = s
	c.m.become(now, false)
	c.m.mu.Unlock()
	if old != nil {
		old.Unsubscribe()
	}
	return s
}

func (c *VoiceConnection) unsubscribed(s *PlayerSubscription) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	if now := c.m.state; now.Subscription == s {
		now.Subscription = nil
		c.m.become(now, false)
	}
}

// PlayOpusPacket sends a single Opus packet, for programs that take care of the timing themselves. All others use a player.
func (c *VoiceConnection) PlayOpusPacket(ctx context.Context, packet []byte) error {
	ctx, stop := c.whileReady(ctx)
	defer stop()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return c.mic.send(ctx, packet, frameDuration(packet), time.Now())
}

// --- Join, move, leave ---

// watch follows what the gateway says. Watch instead of On, because joining in a handler of the same guild has to work.
func (c *VoiceConnection) watch() {
	c.off = append(c.off,
		c.client.Watch(fluxer.Events.VoiceServerUpdate, func(v *fluxer.VoiceServer) {
			if v.GuildID != c.guild || c.guild == "" && v.ChannelID != c.ChannelID() {
				return
			}
			c.m.mu.Lock()
			close(c.called)
			c.pending++
			c.called = make(chan struct{})
			defer c.m.mu.Unlock()
			select {
			case <-c.servers: // only the newest ones count, and the gateway must not wait
				c.pending--
			default:
			}
			c.servers <- v // there is room, because this only happens under the lock
		}),
		c.client.Watch(fluxer.Events.VoiceStateUpdate, func(_, v *fluxer.VoiceState) {
			c.stateChanged(v)
			if m := c.current(); m != nil && v.GuildID == c.guild {
				m.see(v)
			}
		}),
		c.client.Watch(fluxer.Events.VoiceSignal, c.signaled),
		c.client.Watch(fluxer.Events.CallCreate, c.inCall),
		c.client.Watch(fluxer.Events.CallUpdate, c.inCall),
		c.client.WS.Watch(fluxer.WebSocketShardEvents.Resumed, func(id int) {
			if m := c.current(); m != nil && c.shardID() == id {
				m.resume()
			}
		}),
		c.client.WS.Watch(fluxer.WebSocketShardEvents.Ready, func(_ []fluxer.Snowflake, id int) { // a new session, in which nobody knows us
			if status := c.State().Status; c.shardID() == id && (status == VoiceConnectionStatus.Ready || status == VoiceConnectionStatus.Connecting) {
				go c.comeBack(errors.New("voice: the client had to sign in again"), c.rounds())
			}
		}),
		c.client.WS.Watch(fluxer.WebSocketShardEvents.Closed, func(_, id int) {
			status, known := c.client.WS.FetchStatus()[id]
			if forGood := !known || status == fluxer.Status.Disconnected; forGood && c.shardID() == id {
				go c.destroy(false)
			}
		}),
		c.client.Watch(fluxer.Events.Error, c.refusal),
	)
}

func (c *VoiceConnection) shardID() int {
	if c.guild == "" {
		return 0
	}
	return fluxer.ShardIDForGuildID(c.guild, c.client.WS.ShardCount())
}

// refusal takes an error of the gateway if it is meant for this connection.
func (c *VoiceConnection) refusal(err error) {
	ge, ok := errors.AsType[*fluxer.GatewayError](err)
	if !ok || !strings.HasPrefix(ge.Code, "VOICE_") && !strings.HasPrefix(ge.Code, "STAGE_") {
		return
	}
	if ge.Code == "VOICE_P2P_CONSENT_REQUIRED" {
		if c.current() != nil { // maybe not about us, the server does not say
			c.m.mu.Lock()
			c.unwanted = time.Now()
			c.m.mu.Unlock()
			return
		}
		err = fmt.Errorf("%w (%w)", ErrPeerToPeer, err)
	}
	desk.Lock()
	i := slices.IndexFunc(desk.asked, func(x *VoiceConnection) bool { return x.client == c.client })
	mine := i >= 0 && desk.asked[i] == c && !errors.Is(desk.taken, ge) // who has waited longest
	if mine {
		desk.taken = ge
	}
	desk.Unlock()
	if mine {
		c.reject(err)
	}
}

func (c *VoiceConnection) reject(err error) {
	select {
	case c.failed <- err:
	default:
	}
}

// ask tells the gateway where the connection wants to be and waits until it is up there. asking must be held.
func (c *VoiceConnection) ask(ctx context.Context) error {
	select {
	case <-c.failed: //nolint:errcheck // too old to matter
	default:
	}
	c.m.mu.Lock()
	up, called, stay, to := c.up, c.called, c.stay, c.config.ChannelID
	c.waits = true
	c.m.mu.Unlock()
	desk.Lock()
	desk.asked = append(desk.asked, c)
	desk.Unlock()
	defer func() {
		c.m.mu.Lock()
		c.waits = false
		c.m.mu.Unlock()
		desk.Lock()
		desk.asked = slices.DeleteFunc(desk.asked, func(x *VoiceConnection) bool { return x == c })
		desk.Unlock()
	}()
	if err := c.client.UpdateVoiceState(ctx, c.update(rest.Set(to))); err != nil {
		return err
	}
	t := time.NewTimer(joinTimeout)
	defer t.Stop()
	late := t.C
	for {
		select {
		case <-up:
			return nil
		case err := <-c.failed:
			return err
		case <-called: // what comes now has its own time limits
			called, late = nil, nil
		case <-stay.Done():
			return context.Cause(stay)
		case <-late:
			return ErrTimeout
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// askTwice gives it a second try if only the voice server failed. When a bot hurries back into a channel it has just left, Fluxer
// sometimes takes it for its old self and throws it out. The second time it has a new identity.
func (c *VoiceConnection) askTwice(ctx context.Context) error {
	err := c.ask(ctx)
	if err == nil || refused(err) || ctx.Err() != nil || errors.Is(err, fluxer.ErrNotConnected) || errors.Is(err, ErrTimeout) {
		return err
	}
	c.m.mu.Lock()
	if c.m.state.Status != VoiceConnectionStatus.Connecting { // it has not even come that far, or is over
		c.m.mu.Unlock()
		return err
	}
	c.m.mu.Unlock()
	c.signOff()
	c.m.mu.Lock()
	c.connID = ""
	c.become(VoiceConnectionStatus.Signalling, "", err)
	c.m.mu.Unlock()
	return c.ask(ctx)
}

func (c *VoiceConnection) update(channel nullableID) fluxer.VoiceUpdate {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	u := fluxer.VoiceUpdate{
		GuildID: c.guild, ChannelID: channel, SelfMute: c.config.SelfMute, SelfDeaf: *c.config.SelfDeaf,
		SelfVideo: c.filming, SelfStream: c.streaming, P2P: c.config.PeerToPeer,
	}
	if c.connID != "" && !c.absent {
		u.ConnectionID = rest.Set(c.connID)
	}
	return u
}

// follow connects whenever new credentials arrive: after asking, when somebody moves the bot or when the voice server changes.
func (c *VoiceConnection) follow() {
	for {
		select {
		case v := <-c.servers:
			c.arrive(v)
		case <-c.life.Done():
			return
		}
	}
}

func (c *VoiceConnection) arrive(v *fluxer.VoiceServer) {
	c.m.mu.Lock()
	if s := c.m.state.Status; s == VoiceConnectionStatus.Disconnected || s == VoiceConnectionStatus.Destroyed {
		c.pending--
		c.m.mu.Unlock()
		return
	}
	c.become(VoiceConnectionStatus.Connecting, "", nil)
	stay := c.stay
	c.connID, c.absent = v.ConnectionID, false
	c.m.mu.Unlock()
	if err := c.connect(stay, v); err != nil {
		c.lost(err)
		return
	}
	m := c.current()
	if m == nil {
		c.ready(nil)
		return
	}
	go func() { // more credentials may come before anybody is reached
		err := c.settle(stay, m)
		if c.current() != m {
			return
		}
		if err != nil {
			c.lost(err)
			return
		}
		c.ready(m)
	}()
}

func (c *VoiceConnection) ready(m *mesh) {
	c.m.mu.Lock()
	if c.mesh == m && c.m.state.Status == VoiceConnectionStatus.Connecting {
		c.become(VoiceConnectionStatus.Ready, "", nil)
	}
	c.m.mu.Unlock()
	c.choose()
}

// interrupted: the SDK connects to the same room again.
func (c *VoiceConnection) interrupted(room *lksdk.Room, on bool) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	switch status := c.m.state.Status; {
	case c.room != room:
	case on && status == VoiceConnectionStatus.Ready:
		c.watched, c.chosen = nil, nil
		c.become(VoiceConnectionStatus.Connecting, "", nil)
	case !on && status == VoiceConnectionStatus.Connecting:
		c.become(VoiceConnectionStatus.Ready, "", nil)
	}
}

// lost: no way to the voice server.
func (c *VoiceConnection) lost(err error) {
	c.m.mu.Lock()
	waits := c.waits
	c.m.mu.Unlock()
	if waits {
		c.reject(err)
		return
	}
	go c.comeBack(err, c.rounds())
}

func (c *VoiceConnection) rounds() int {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.round
}

// comeBack asks again after the gateway or the voice server has lost the connection, with longer and longer pauses. round is the one
// that was lost.
func (c *VoiceConnection) comeBack(cause error, round int) {
	select {
	case c.asking <- struct{}{}:
	case <-c.life.Done():
		return
	}
	defer func() { <-c.asking }()
	for wait := time.Second; ; wait *= 2 {
		c.m.mu.Lock()
		if s := c.m.state.Status; s == VoiceConnectionStatus.Disconnected || s == VoiceConnectionStatus.Destroyed || c.round != round {
			c.m.mu.Unlock()
			return // over, or somebody else has already taken care of it
		}
		c.connID = ""
		c.attempts++
		c.config.ChannelID = c.channel
		c.become(VoiceConnectionStatus.Signalling, "", cause)
		stay := c.stay
		c.m.mu.Unlock()
		err := c.ask(stay)
		if err == nil {
			err = c.keepCall(stay)
		}
		if err == nil {
			return
		}
		if cause = err; refused(err) || wait > 16*time.Second {
			break
		}
		select {
		case <-time.After(wait):
		case <-stay.Done():
			return
		}
	}
	c.signOff()
	c.drop(VoiceConnectionDisconnectReason.WebSocketClose, cause)
}

// Rejoin comes back after the connection was lost, or changes it: take JoinConfig, change it and pass it on.
// It waits until the connection is up. If the server refuses to move the bot, it stays where it is.
func (c *VoiceConnection) Rejoin(ctx context.Context, options ...JoinVoiceChannelOptions) error {
	select {
	case c.asking <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.life.Done():
		return ErrDestroyed
	}
	defer func() { <-c.asking }()
	c.m.mu.Lock()
	status, before := c.m.state.Status, c.config
	next := before
	if len(options) > 0 {
		if next = options[0]; next.ChannelID == "" {
			next.ChannelID = before.ChannelID
		}
		if next.SelfDeaf == nil {
			next.SelfDeaf = before.SelfDeaf
		}
		next.GuildID = c.guild
	}
	here := c.channel == next.ChannelID && !c.broken
	c.m.mu.Unlock()
	switch {
	case status == VoiceConnectionStatus.Destroyed:
		return ErrDestroyed
	case !fits(c.client, c.guild, next.ChannelID) || c.guild == "" && next.ChannelID != before.ChannelID:
		return ErrNotVoice
	}
	c.m.mu.Lock()
	c.config = next
	ready := c.m.state.Status == VoiceConnectionStatus.Ready
	if !ready || c.broken {
		c.attempts++
		c.connID = ""
		c.become(VoiceConnectionStatus.Signalling, "", nil)
	}
	m := c.mesh
	c.m.mu.Unlock()
	if ready && here { // only muted or deafened
		if m != nil {
			m.mute(next.SelfMute)
		}
		c.choose()
		return c.client.UpdateVoiceState(ctx, c.update(rest.Set(next.ChannelID)))
	}
	err := c.askTwice(ctx)
	if err == nil {
		if err = c.keepCall(ctx); err == nil {
			return nil
		}
	}
	c.m.mu.Lock()
	stays, broken, round := c.m.state.Status == VoiceConnectionStatus.Ready, c.broken, c.round
	if stays = stays && (!broken || ready && (c.mistaken || !c.absent)); stays {
		before.ChannelID = c.channel
		c.config = before
	}
	c.m.mu.Unlock()
	switch {
	case stays && broken: // thrown out by mistake while waiting
		go c.comeBack(ErrDisconnected, round)
	case !stays:
		reason := VoiceConnectionDisconnectReason.WebSocketClose
		switch {
		case refused(err):
			reason = VoiceConnectionDisconnectReason.EndpointRemoved
		case errors.Is(err, fluxer.ErrNotConnected):
			reason = VoiceConnectionDisconnectReason.AdapterUnavailable
		default:
			c.signOff()
		}
		c.drop(reason, err)
	}
	return err
}

// Disconnect leaves the channel. The connection can come back with Rejoin, and it stays subscribed to its player. It reports whether
// it was there. If you do not need the connection any more, call Destroy instead.
func (c *VoiceConnection) Disconnect() bool {
	if s := c.State().Status; s == VoiceConnectionStatus.Disconnected || s == VoiceConnectionStatus.Destroyed {
		return false
	}
	c.signOff()
	c.drop(VoiceConnectionDisconnectReason.Manual, nil)
	return true
}

// Destroy leaves the channel for good and ends everything that belongs to the connection.
func (c *VoiceConnection) Destroy() { c.destroy(true) }

func (c *VoiceConnection) destroy(signOff bool) {
	c.m.mu.Lock()
	status, again := c.m.state.Status, c.ending
	c.ending = true
	c.m.mu.Unlock()
	if again {
		return
	}
	if signOff && status != VoiceConnectionStatus.Disconnected {
		c.signOff()
	}
	c.Receiver.close()
	c.m.mu.Lock()
	hangUp, sub := c.clear(), c.m.state.Subscription
	c.become(VoiceConnectionStatus.Destroyed, "", nil)
	c.m.mu.Unlock()
	desk.Lock()
	desk.all = slices.DeleteFunc(desk.all, func(x *VoiceConnection) bool { return x == c })
	desk.Unlock()
	c.end()
	for _, off := range c.off {
		off()
	}
	if sub != nil {
		sub.Unsubscribe()
	}
	hangUp()
}

// drop ends the connection until Rejoin.
func (c *VoiceConnection) drop(reason DisconnectReason, err error) {
	c.m.mu.Lock()
	if s := c.m.state.Status; s == VoiceConnectionStatus.Disconnected || s == VoiceConnectionStatus.Destroyed {
		c.m.mu.Unlock()
		return
	}
	hangUp := c.clear()
	c.become(VoiceConnectionStatus.Disconnected, reason, err)
	c.m.mu.Unlock()
	hangUp()
}

// clear forgets the room or the mesh. m.mu must be held, but not while hanging up.
func (c *VoiceConnection) clear() (hangUp func()) {
	hangUp = c.hangUp
	c.room, c.mesh, c.crypt, c.hangUp, c.connID, c.waiting, c.watched, c.chosen = nil, nil, nil, nil, "", nil, nil, nil
	if hangUp == nil {
		return func() {}
	}
	return hangUp
}

func (c *VoiceConnection) signOff() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u := c.update(rest.Null[fluxer.Snowflake]())
	if c.guild != "" { // after a move the newest connection may have an ID we have not read yet
		u.ConnectionID = rest.Nullable[string]{}
	}
	_ = c.client.UpdateVoiceState(ctx, u)
}

func (c *VoiceConnection) stateChanged(v *fluxer.VoiceState) {
	me := c.client.User()
	if v.GuildID != c.guild || me == nil || v.ID != me.ID {
		return
	}
	c.m.mu.Lock()
	mine := v.ConnectionID == c.connID
	if mine {
		c.absent = v.ChannelID == ""
		if !c.absent {
			c.channel = v.ChannelID
			if !c.waits { // somebody else has moved us
				c.config.ChannelID = v.ChannelID
			}
		}
	}
	room, unwanted := c.room, mine && c.refusedDirect()
	c.m.mu.Unlock()
	switch {
	case unwanted:
		go c.comeBack(ErrPeerToPeer, c.rounds())
	case mine && v.ChannelID == "":
		c.gone(room, false)
	}
}

// refusedDirect: somebody was quicker and does not want a direct call, so the server has put us out. Then come back through the
// server. m.mu must be held.
func (c *VoiceConnection) refusedDirect() bool {
	if !c.absent || c.mesh == nil || time.Since(c.unwanted) >= 5*time.Second {
		return false
	}
	c.unwanted, c.absent = time.Time{}, false
	return true
}

// Fluxer reports both a kick and a move as "left the channel". For a move, new credentials arrive at almost the same time. lost: the
// voice server itself hung up.
func (c *VoiceConnection) gone(room *lksdk.Room, lost bool) {
	c.m.mu.Lock()
	if lost && c.room == room && !c.broken {
		c.broken = true
		c.mistaken = !c.absent && time.Since(c.since) < 5*time.Second
	}
	called, stay, round, moving := c.called, c.stay, c.round, c.pending > 0 || c.room != room
	c.m.mu.Unlock()
	if moving {
		return
	}
	go func() {
		t := time.NewTimer(moveGrace)
		defer t.Stop()
		select {
		case <-called:
		case <-stay.Done():
		case <-t.C:
			c.m.mu.Lock()
			here, kicked, broken := c.round == round, c.absent && !c.mistaken, c.broken
			unwanted := here && kicked && c.refusedDirect() // the reason came after the kick
			c.m.mu.Unlock()
			switch {
			case unwanted:
				c.comeBack(ErrPeerToPeer, round)
			case here && kicked:
				c.drop(VoiceConnectionDisconnectReason.EndpointRemoved, nil)
			case here && broken:
				c.comeBack(ErrDisconnected, round)
			}
		}
	}()
}

// Format of the LiveKit identity: "user_<id>_<connection>"
func userID(identity string) fluxer.Snowflake {
	id, _, _ := strings.Cut(strings.TrimPrefix(identity, "user_"), "_")
	return fluxer.Snowflake(id)
}

// --- Calls ---

// Call calls the people in a direct message or group: it joins the call there and rings them if nobody is in it yet.
// WaitForOthers waits for an answer. Only user accounts can call; to answer a call, use JoinVoiceChannel with Call.ChannelID.
func Call(ctx context.Context, client *fluxer.Client, options JoinVoiceChannelOptions) (*VoiceConnection, error) {
	options.GuildID = ""
	options = options.complete(client)
	c, known, err := connectionFor(client, options)
	if err != nil {
		return nil, err
	}
	if known {
		return c, c.Rejoin(ctx, options)
	}
	if err = c.askTwice(ctx); err == nil {
		if ringing, there := c.answers(); !ringing && !there {
			c.rings = true
			err = client.REST.RingCallRecipients(ctx, options.ChannelID, &rest.CallRingBody{})
		}
	}
	<-c.asking
	if err != nil {
		c.destroy(!refused(err))
		return nil, err
	}
	return c, nil
}

// keepCall makes sure that there is a call, without ringing anybody. The gateway soon throws people out of none.
func (c *VoiceConnection) keepCall(ctx context.Context) error {
	if c.guild != "" {
		return nil
	}
	return c.client.REST.RingCallRecipients(ctx, c.ChannelID(), &rest.CallRingBody{Recipients: []fluxer.Snowflake{}})
}

// answers tells whether the call still rings for somebody and whether somebody is there already.
func (c *VoiceConnection) answers() (ringing, there bool) {
	call, me := c.client.Call(c.ChannelID()), c.client.User()
	if call == nil || me == nil {
		return false, false
	}
	return len(call.Ringing) > 0, slices.ContainsFunc(call.VoiceStates, func(v *fluxer.VoiceState) bool { return v.ID != me.ID })
}

// Users are the others who are connected at the moment.
func (c *VoiceConnection) Users() []fluxer.Snowflake {
	c.m.mu.Lock()
	m, room := c.mesh, c.room
	c.m.mu.Unlock()
	if m != nil {
		return m.users()
	}
	var out []fluxer.Snowflake
	if room != nil {
		for _, p := range room.GetRemoteParticipants() {
			if id := userID(p.Identity()); !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// awaited reports whether somebody is in the channel who could listen. Fluxer often knows it before the voice server does.
func (c *VoiceConnection) awaited() bool {
	me := c.client.User()
	return c.others() || me != nil && slices.ContainsFunc(c.present(c.ChannelID()), func(v *fluxer.VoiceState) bool { return v.ID != me.ID })
}

func (c *VoiceConnection) others() bool {
	c.m.mu.Lock()
	room, m := c.room, c.mesh
	c.m.mu.Unlock()
	if m != nil {
		up, _, _, _ := m.status()
		return up > 0
	}
	return room != nil && len(room.GetRemoteParticipants()) > 0
}

// WaitForOthers waits until somebody else is connected. After Call it fails with ErrNoAnswer as soon as it does not ring any more,
// for example because everybody declined or does not accept calls from this account.
func (c *VoiceConnection) WaitForOthers(ctx context.Context) error {
	ctx, stop := c.whileThere(ctx)
	defer stop()
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	quiet := time.Now()
	for !c.others() {
		if ringing, there := c.answers(); ringing || there {
			quiet = time.Now()
		} else if c.rings && time.Since(quiet) > time.Second { // the ringing may stop before they are there
			return ErrNoAnswer
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}
