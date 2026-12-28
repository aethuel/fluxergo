package fluxer

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// Calls in direct messages and groups. Only user accounts can take part in them. To hear and speak, use the voice package.

// callBook knows the running calls. They are replaced and never modified, like everything in the cache.
type callBook struct {
	mu     sync.RWMutex
	calls  map[Snowflake]*Call
	people map[Snowflake][]*VoiceState // who is in a call may be known before the call itself
}

// Call returns the call that is running in a direct message or group, nil if there is none.
func (c *Client) Call(channelID Snowflake) *Call {
	c.calls.mu.RLock()
	defer c.calls.mu.RUnlock()
	return c.calls.calls[channelID]
}

// Calls returns all running calls the account could take part in.
func (c *Client) Calls() []*Call {
	c.calls.mu.RLock()
	defer c.calls.mu.RUnlock()
	return slices.Collect(maps.Values(c.calls.calls))
}

// A new call does not name everybody who is already in it, the next update does.
func callCreated(c *Client, call *Call) {
	b := &c.calls
	b.mu.RLock()
	for _, v := range b.people[call.ChannelID] {
		if !slices.ContainsFunc(call.VoiceStates, v.sameDevice) {
			call.VoiceStates = append(call.VoiceStates, v)
		}
	}
	b.mu.RUnlock()
	callChanged(c, call)
}

func callChanged(c *Client, call *Call) {
	if !c.cache.has(kindChannels) {
		return
	}
	b := &c.calls
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prepare()
	b.calls[call.ChannelID], b.people[call.ChannelID] = call, call.VoiceStates
}

func callEnded(c *Client, d *CallDelete) {
	c.calls.mu.Lock()
	defer c.calls.mu.Unlock()
	delete(c.calls.calls, d.ChannelID)
	delete(c.calls.people, d.ChannelID)
}

// reset forgets everything. After signing in again, the gateway tells which calls are running.
func (b *callBook) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls, b.people = nil, nil
}

func (b *callBook) prepare() {
	if b.calls == nil {
		b.calls, b.people = make(map[Snowflake]*Call), make(map[Snowflake][]*VoiceState)
	}
}

// follow keeps up with who joins and leaves.
func (b *callBook) follow(v *VoiceState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prepare()
	change := func(channel Snowflake, list []*VoiceState) {
		if b.people[channel] = list; len(list) == 0 {
			delete(b.people, channel)
		}
		if call := b.calls[channel]; call != nil {
			n := *call
			n.VoiceStates = list
			b.calls[channel] = &n
		}
	}
	for id, list := range b.people {
		if id != v.ChannelID && slices.ContainsFunc(list, v.sameDevice) {
			change(id, slices.DeleteFunc(slices.Clone(list), v.sameDevice))
		}
	}
	if v.ChannelID == "" {
		return
	}
	list := slices.Clone(b.people[v.ChannelID])
	if i := slices.IndexFunc(list, v.sameDevice); i >= 0 {
		list[i] = v
	} else {
		list = append(list, v)
	}
	change(v.ChannelID, list)
}

func (l *Call) bind(c *Client) {
	l.client = c
	for _, v := range l.VoiceStates {
		v.bind(c)
	}
}

// RingsFor reports whether the call is still ringing for this user.
func (l *Call) RingsFor(userID Snowflake) bool { return slices.Contains(l.Ringing, userID) }

// Decline stops the ringing for the own account. The others can go on talking.
func (l *Call) Decline(ctx context.Context) error {
	if l.client == nil {
		return errNoClient
	}
	me := l.client.User()
	if me == nil {
		return ErrNotConnected
	}
	return l.client.channel(l.ChannelID, "").StopRinging(ctx, me.ID)
}

// Ring rings people in a direct message or group, without any IDs everybody in it. It starts the call if there is none.
func (ch *Channel) Ring(ctx context.Context, userIDs ...Snowflake) error {
	return ch.client.run(ctx, rest.Ops.RingCallRecipients, &rest.CallRingBody{Recipients: userIDs}, ch.ID)
}

// StopRinging ends the ringing for these people, without any IDs for everybody.
func (ch *Channel) StopRinging(ctx context.Context, userIDs ...Snowflake) error {
	return ch.client.run(ctx, rest.Ops.StopRingingCallRecipients, &rest.CallRingBody{Recipients: userIDs}, ch.ID)
}

// CanRing reports whether the people in a direct message accept calls from this account.
func (ch *Channel) CanRing(ctx context.Context) (bool, error) {
	if ch.client == nil {
		return false, errNoClient
	}
	e, err := ch.client.REST.GetCallEligibility(ctx, ch.ID)
	if err != nil {
		return false, err
	}
	return e.Ringable, nil
}
