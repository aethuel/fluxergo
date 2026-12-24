package voice

import (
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

func (c *Connection) connect(ctx context.Context, v *fluxer.VoiceServer) error {
	defer func() {
		c.mu.Lock()
		c.pending--
		c.mu.Unlock()
	}()
	if v.P2P {
		return ErrPeerToPeer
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
	room = lksdk.NewRoom(&lksdk.RoomCallback{OnDisconnected: func() { // also: gave up reconnecting
		c.gone(room, true)
	}, ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackPublished: func(p *lksdk.RemoteTrackPublication, _ *lksdk.RemoteParticipant) { c.choose(p) },
		OnTrackSubscribed: func(t *webrtc.TrackRemote, p *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
			c.subscribed(room, cr, t, p, rp)
		},
	}})
	endpoint, hangUp := v.Endpoint, room.Disconnect
	var way *tunnel
	if own := ownHTTPClient(c.client); own != nil {
		var err error
		if way, err = openTunnel(own, v.Endpoint); err != nil {
			return fmt.Errorf("voice: voice server: %w", err)
		}
		endpoint, hangUp = way.address, func() { room.Disconnect(); way.close() }
	}
	if err := join(ctx, room, hangUp, endpoint, v.Token); err != nil {
		if way != nil {
			way.close()
			err = way.explain(err)
		}
		return fmt.Errorf("voice: voice server: %w", err)
	}
	c.mu.Lock()
	if c.err != nil { // ended in the meantime, nobody else would hang up
		c.mu.Unlock()
		hangUp()
		return ErrClosed
	}
	old := c.hangUp
	c.room, c.hangUp, c.crypt, c.connID, c.channel = room, hangUp, cr, v.ConnectionID, v.ChannelID
	close(c.arrived)
	c.arrived = make(chan struct{})
	c.mu.Unlock()
	if old != nil {
		old()
	}
	for _, rp := range room.GetRemoteParticipants() { // who was already there
		for _, p := range rp.TrackPublications() {
			if remote, ok := p.(*lksdk.RemoteTrackPublication); ok {
				c.choose(remote)
			}
		}
	}
	return nil
}

// The SDK ignores ctx once it waits for the server's first answer, so a silent server would block forever.
func join(ctx context.Context, room *lksdk.Room, hangUp func(), endpoint, token string) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = room.JoinWithContextAndToken(ctx, endpoint, token, lksdk.WithAutoSubscribe(false))
	}()
	select {
	case <-done:
		return err
	case <-ctx.Done():
	}
	go func() {
		select { // dialing ends with ctx; hanging up only works after that
		case <-done:
		case <-time.After(time.Second):
		}
		hangUp()
	}()
	return ctx.Err()
}

// Only subscribe to what has a receiver, the rest costs no bandwidth.
func (c *Connection) choose(p *lksdk.RemoteTrackPublication) {
	if p.Kind() == lksdk.TrackKindAudio && c.receive != nil || p.Kind() == lksdk.TrackKindVideo && c.watch != nil {
		_ = p.SetSubscribed(true)
	}
}

// Encrypted reports whether the channel is end-to-end encrypted.
func (c *Connection) Encrypted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.crypt != nil
}

func (c *Connection) subscribed(room *lksdk.Room, cr *crypt, track *webrtc.TrackRemote, p *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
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
		if c.receive != nil {
			go c.readAudio(track, dec, user)
		}
	case webrtc.RTPCodecTypeVideo:
		if c.watch != nil {
			go c.readVideo(track, dec, user, p.Source() == livekit.TrackSource_SCREEN_SHARE, rp)
		}
	}
}

func (c *Connection) readAudio(track *webrtc.TrackRemote, dec types.FrameDecryptor, user fluxer.Snowflake) {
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
			c.receive(&Packet{UserID: user, Opus: data, Sequence: pkt.SequenceNumber, Timestamp: pkt.Timestamp})
		}
	}
}

func (c *Connection) readVideo(track *webrtc.TrackRemote, dec types.FrameDecryptor, user fluxer.Snowflake, screen bool, rp *lksdk.RemoteParticipant) {
	var parts rtp.Depacketizer
	codec := Codec("")
	for c, p := range map[Codec]rtp.Depacketizer{
		H264: &codecs.H264Packet{}, H265: &h265Parts{}, VP8: &codecs.VP8Packet{}, VP9: &codecs.VP9Packet{}, AV1: &codecs.AV1Depacketizer{},
	} {
		if strings.EqualFold(string(c), track.Codec().MimeType) {
			codec, parts = c, p
		}
	}
	if parts == nil {
		return
	}
	var asked time.Time
	lost := func() { // request a key frame, at most twice per second
		if time.Since(asked) > 500*time.Millisecond {
			asked = time.Now()
			rp.WritePLI(track.SSRC())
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
				c.watch(&Picture{UserID: user, Codec: codec, Screen: screen, Data: data, Timestamp: s.PacketTimestamp, Duration: s.Duration})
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
		frames.Push(pkt)
		deliver()
	}
}

func mayPublish(room *lksdk.Room, source livekit.TrackSource) bool {
	p := room.LocalParticipant.Permissions()
	return p == nil || p.CanPublish && (len(p.CanPublishSources) == 0 || slices.Contains(p.CanPublishSources, source))
}

func (c *Connection) others() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.room != nil && len(c.room.GetRemoteParticipants()) > 0
}

// Otherwise pion takes the end of a fragmented unit for the end of the picture.
type h265Parts struct{ codecs.H265Depacketizer }

func (*h265Parts) IsPartitionTail(marker bool, _ []byte) bool { return marker }
