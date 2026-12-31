package voice

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/pion/webrtc/v4"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/rest"
)

// Direct reports whether the call runs directly between the participants at the moment.
func (c *VoiceConnection) Direct() bool { return c.current() != nil }

func (c *VoiceConnection) current() *mesh {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return c.mesh
}

func (c *VoiceConnection) connectDirect(v *fluxer.VoiceServer) error {
	c.m.mu.Lock()
	muted, extra := c.config.SelfMute, c.config.ICEServers
	c.m.mu.Unlock()
	m, err := newMesh(v.ConnectionID, v.ChannelID, append(iceServers(v.ICEServers), extra...), muted)
	if err != nil {
		return fmt.Errorf("voice: direct connection: %w", err)
	}
	m.send = func(to string, data fluxer.RawJSON) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return c.client.SendVoiceSignal(ctx, c.guild, m.channel, to, data)
	}
	m.failed = c.panicked
	m.hears = c.Receiver.wants
	m.arrives = func(p *peer, l line, t *webrtc.TrackRemote, whole func()) {
		if l.isVideo() {
			c.readVideo(t, nil, p.user, l == lineScreen, whole)
		} else {
			c.readAudio(t, nil, p.user, l == lineScreenSound)
		}
	}
	m.lost = func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
			defer cancel()
			_ = c.UseServer(ctx)
		}()
	}

	c.m.mu.Lock()
	if c.stay.Err() != nil { // ended in the meantime
		c.m.mu.Unlock()
		m.close()
		return context.Cause(c.stay)
	}
	old, signals := c.hangUp, c.waiting
	c.mesh, c.room, c.crypt, c.waiting = m, nil, nil, nil
	c.hangUp, c.connID, c.channel = m.close, v.ConnectionID, v.ChannelID
	c.watched, c.chosen, c.broken, c.mistaken, c.since = nil, nil, false, false, time.Now()
	c.round++
	close(c.arrived)
	c.arrived = make(chan struct{})
	c.m.mu.Unlock()
	if old != nil {
		old()
	}
	for _, s := range signals { // before start, so that nobody makes an offer twice
		if s.ChannelID == m.channel {
			m.hear(s)
		}
	}
	for _, s := range c.present(m.channel) {
		m.see(s)
	}
	return nil
}

// present are the people in the channel as far as the cache knows. The others make themselves heard.
func (c *VoiceConnection) present(channel fluxer.Snowflake) (out []*fluxer.VoiceState) {
	if c.guild == "" {
		if call := c.client.Call(channel); call != nil {
			return call.VoiceStates
		}
		return nil
	}
	if g := c.client.Guilds.Cache.Get(c.guild); g != nil {
		out = g.VoiceStates.Cache.Filter(func(v *fluxer.VoiceState) bool { return v.ChannelID == channel })
	}
	return out
}

// inCall gets to know those who were in the call before us.
func (c *VoiceConnection) inCall(call *fluxer.Call) {
	if m := c.current(); m != nil && c.guild == "" && call.ChannelID == m.channel {
		for _, v := range call.VoiceStates {
			m.see(v)
		}
	}
}

func (c *VoiceConnection) signaled(v *fluxer.VoiceSignal) {
	if v.GuildID != c.guild {
		return
	}
	c.m.mu.Lock()
	m := c.mesh
	if m == nil || m.channel != v.ChannelID { // quicker than our own permission to join
		if m = nil; c.room == nil && len(c.waiting) < maxWaiting { // on the server they are leftovers
			c.waiting = append(c.waiting, v)
		}
	}
	c.m.mu.Unlock()
	if m != nil {
		m.hear(v)
	}
}

// settle waits until somebody who is already in a direct call can be heard.
func (c *VoiceConnection) settle(ctx context.Context, m *mesh) error {
	for {
		up, open, out, changed := m.status()
		if up > 0 || open+out == 0 {
			return nil
		}
		c.m.mu.Lock()
		arrived, same := c.arrived, c.mesh == m
		c.m.mu.Unlock()
		if !same { // goes through the voice server by now
			return nil
		}
		var late <-chan time.Time
		if open == 0 { // now only the voice server can help
			t := time.NewTimer(joinTimeout)
			defer t.Stop()
			late = t.C
		}
		select {
		case <-changed:
		case <-arrived:
			return nil
		case <-late:
			return ErrUnreachable
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// UseServer leads a direct call through the voice server instead, for everybody in it.
func (c *VoiceConnection) UseServer(ctx context.Context) error {
	ctx, stop := c.whileThere(ctx)
	defer stop()
	c.m.mu.Lock()
	m, up, channel := c.mesh, c.up, c.channel
	c.m.mu.Unlock()
	if m == nil {
		return nil
	}
	err := c.client.WS.Send(ctx, c.shardID(), opVoiceState, struct {
		fluxer.VoiceUpdate
		P2P bool `json:"p2p"` // the one inside cannot say no
	}{c.update(rest.Set(channel)), false})
	if err != nil {
		return err
	}
	t := time.NewTimer(joinTimeout)
	defer t.Stop()
	select {
	case <-up:
		return nil
	case <-t.C:
		return ErrTimeout
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

const (
	opVoiceState = 4
	maxWaiting   = 64
)

// iceServers translates what Fluxer hands out.
func iceServers(list []fluxer.ICEServer) (out []webrtc.ICEServer) {
	for _, s := range list {
		var urls []string
		if json.Unmarshal(s.URLs, &urls) != nil {
			var one string
			if json.Unmarshal(s.URLs, &one) != nil {
				continue
			}
			urls = []string{one}
		}
		o := webrtc.ICEServer{URLs: urls, Username: s.Username}
		if s.Credential != "" {
			o.Credential = s.Credential
		}
		out = append(out, o)
	}
	return out
}
