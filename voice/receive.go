package voice

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/server-sdk-go/v2/e2ee/types"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"

	fluxer "github.com/aethuel/fluxergo"
)

// Picture is a received picture, still encoded.
type Picture struct {
	UserID    fluxer.Snowflake
	Codec     Codec
	Screen    bool // screen share instead of camera
	Data      []byte
	Timestamp uint32        // time in 1/90000 seconds
	Duration  time.Duration // until the next picture
}

func (c *VoiceConnection) connect(ctx context.Context, v *fluxer.VoiceServer) error {
	defer func() {
		c.m.mu.Lock()
		c.pending--
		c.m.mu.Unlock()
	}()
	if v.P2P {
		return c.connectDirect(v)
	}
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	var cr *crypt
	if v.E2EEKey != "" {
		var err error
		if cr, err = newCrypt(v.E2EEKey); err != nil {
			return err
		}
	}
	var room *lksdk.Room
	dead, die := context.WithCancel(context.Background())
	room = lksdk.NewRoom(&lksdk.RoomCallback{OnDisconnected: func() { // also: gave up reconnecting
		die()
		c.gone(room, true)
	}, OnReconnecting: func() {
		c.interrupted(room, true)
	}, OnReconnected: func() {
		c.interrupted(room, false)
		c.choose()
	}, OnLocalTrackSubscribed: func(p *lksdk.LocalTrackPublication, _ *lksdk.LocalParticipant) {
		c.m.mu.Lock()
		defer c.m.mu.Unlock()
		if c.watched == nil {
			c.watched = map[webrtc.TrackLocal]bool{}
		}
		c.watched[p.TrackLocal()] = true
	}, ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackPublished: func(*lksdk.RemoteTrackPublication, *lksdk.RemoteParticipant) { c.choose() },
		OnTrackSubscribed: func(t *webrtc.TrackRemote, p *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
			c.subscribed(room, cr, t, p, rp)
		},
	}})
	endpoint, hangUp := v.Endpoint, room.Disconnect
	var way *tunnel
	if own := ownHTTPClient(c.client); own != nil {
		var err error
		if way, err = openTunnel(own, v.Endpoint); err != nil {
			room.Disconnect()
			return fmt.Errorf("voice: voice server: %w", err)
		}
		endpoint, hangUp = way.address, func() { room.Disconnect(); way.close() }
	}
	if err := join(ctx, dead, room, hangUp, endpoint, v.Token); err != nil {
		if way != nil {
			way.close()
			err = way.explain(err)
		}
		return fmt.Errorf("voice: voice server: %w", err)
	}
	c.m.mu.Lock()
	if c.stay.Err() != nil { // ended in the meantime, nobody else would hang up
		c.m.mu.Unlock()
		hangUp()
		return context.Cause(c.stay)
	}
	old := c.hangUp
	c.room, c.mesh, c.hangUp, c.crypt, c.connID, c.channel = room, nil, hangUp, cr, v.ConnectionID, v.ChannelID
	c.watched, c.chosen, c.broken, c.mistaken, c.since = nil, nil, false, false, time.Now()
	c.round++
	close(c.arrived)
	c.arrived = make(chan struct{})
	c.m.mu.Unlock()
	if old != nil {
		old()
	}
	return nil
}

// The SDK ignores ctx once it waits for the server's first answer, so a silent server would block forever.
func join(ctx, dead context.Context, room *lksdk.Room, hangUp func(), endpoint, token string) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = room.JoinWithContextAndToken(ctx, endpoint, token, lksdk.WithAutoSubscribe(false))
	}()
	cause := ErrDisconnected // it hung up while we were still connecting
	select {
	case <-done:
		if err != nil {
			hangUp() // a room keeps running until then, even if it never got anywhere
		}
		return err
	case <-dead.Done():
	case <-ctx.Done():
		cause = ctx.Err()
	}
	go func() {
		select { // dialing ends with ctx; hanging up only works after that
		case <-done:
		case <-time.After(time.Second):
		}
		hangUp()
	}()
	return cause
}

// choose downloads what somebody listens to. The rest costs no bandwidth. The SDK calls us while it holds its lock, so it has to
// happen elsewhere.
func (c *VoiceConnection) choose() { c.tracks.do(c.pick) }

func (c *VoiceConnection) pick() {
	c.m.mu.Lock()
	room, m := c.room, c.mesh
	c.m.mu.Unlock()
	if m != nil {
		m.rethink()
	}
	if room == nil {
		return
	}
	for _, rp := range room.GetRemoteParticipants() {
		user := userID(rp.Identity())
		for _, t := range rp.TrackPublications() {
			p, ok := t.(*lksdk.RemoteTrackPublication)
			if !ok {
				continue
			}
			want := c.Receiver.wants(user, lineOf(p.Source()))
			c.m.mu.Lock()
			if c.chosen == nil {
				c.chosen = map[string]bool{}
			}
			changed := c.room == room && c.chosen[p.SID()] != want
			if changed {
				c.chosen[p.SID()] = want
			}
			c.m.mu.Unlock()
			if changed {
				_ = p.SetSubscribed(want)
			}
		}
	}
}

// Encrypted reports whether the channel is end-to-end encrypted. Direct calls always are.
func (c *VoiceConnection) Encrypted() bool {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.crypt != nil || c.mesh != nil
}

func (c *VoiceConnection) subscribed(room *lksdk.Room, cr *crypt, track *webrtc.TrackRemote, p *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
	var dec types.FrameDecryptor
	if cr != nil {
		if dec = cr.decryptor(track.Codec().MimeType, room.SifTrailer()); dec == nil {
			_ = p.SetSubscribed(false) // format not supported
			return
		}
	}
	user := userID(rp.Identity())
	switch track.Kind() {
	case webrtc.RTPCodecTypeAudio:
		go c.readAudio(track, dec, user, p.Source() == livekit.TrackSource_SCREEN_SHARE_AUDIO)
	case webrtc.RTPCodecTypeVideo:
		go c.readVideo(track, dec, user, p.Source() == livekit.TrackSource_SCREEN_SHARE, func() { rp.WritePLI(track.SSRC()) })
	}
}

func (c *VoiceConnection) readAudio(track *webrtc.TrackRemote, dec types.FrameDecryptor, user fluxer.Snowflake, screen bool) {
	e := &ear{}
	defer c.Receiver.forget(user, screen)
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		data := pkt.Payload
		if dec != nil && len(data) > 0 {
			if data, err = dec.DecryptFrame(data); err != nil {
				continue // for example right after a key change
			}
		}
		if len(data) > 0 {
			c.Receiver.hear(&AudioPacket{UserID: user, Payload: bytes.Clone(data), Sequence: pkt.SequenceNumber, Timestamp: pkt.Timestamp}, screen, e)
		}
	}
}

func depacketizer(mime string) (Codec, rtp.Depacketizer) {
	for c, p := range map[Codec]rtp.Depacketizer{
		H264: &codecs.H264Packet{}, H265: &h265Parts{}, VP8: &codecs.VP8Packet{}, VP9: &codecs.VP9Packet{}, AV1: &codecs.AV1Depacketizer{},
	} {
		if strings.EqualFold(string(c), mime) {
			return c, p
		}
	}
	return "", nil
}

// whole asks for a whole picture, one that needs none before it.
func (c *VoiceConnection) readVideo(track *webrtc.TrackRemote, dec types.FrameDecryptor, user fluxer.Snowflake, screen bool, whole func()) {
	mime := track.Codec().MimeType
	codec, parts := depacketizer(mime)
	if parts == nil {
		return
	}
	var asked time.Time
	lost := func() { // request a key frame, at most twice per second
		if time.Since(asked) > 500*time.Millisecond {
			asked = time.Now()
			whole()
		}
	}
	frames := samplebuilder.New(256, parts, track.Codec().ClockRate)
	deliver := func() {
		for s := frames.Pop(); s != nil; s = frames.Pop() {
			if s.PrevDroppedPackets > 0 {
				lost()
			}
			data, err := s.Data, error(nil)
			if dec != nil {
				if data, err = dec.DecryptFrame(data); err != nil {
					lost()
					continue
				}
			}
			if len(data) > 0 {
				if c.Receiver.see(&Picture{UserID: user, Codec: codec, Screen: screen, Data: data, Timestamp: s.PacketTimestamp, Duration: s.Duration}) {
					lost()
				}
			}
		}
	}
	lost()
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			frames.Flush() // otherwise the last picture waits for a successor
			deliver()
			return
		}
		if now := track.Codec().MimeType; now != mime { // in a direct call the next video comes on the same line
			frames.Flush()
			deliver()
			if codec, parts = depacketizer(now); parts == nil {
				return
			}
			mime, frames = now, samplebuilder.New(256, parts, track.Codec().ClockRate)
			lost()
		}
		frames.Push(pkt)
		deliver()
	}
}

func mayPublish(room *lksdk.Room, source livekit.TrackSource) bool {
	p := room.LocalParticipant.Permissions()
	return p == nil || p.CanPublish && (len(p.CanPublishSources) == 0 || slices.Contains(p.CanPublishSources, source))
}

// Otherwise pion takes the end of a fragmented unit for the end of the picture.
type h265Parts struct{ codecs.H265Depacketizer }

func (*h265Parts) IsPartitionTail(marker bool, _ []byte) bool { return marker }
