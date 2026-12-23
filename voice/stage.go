package voice

import (
	"context"
	"time"

	"github.com/livekit/protocol/livekit"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/rest"
)

// BecomeSpeaker makes the bot a speaker on a stage and waits until it may send.
// It needs moderator permissions in the channel or an invitation.
func (c *Connection) BecomeSpeaker(ctx context.Context) error {
	err := c.client.REST.UpdateCurrentUserVoiceState(ctx, c.guild, &rest.VoiceStateUpdateSelfRequest{
		ChannelID: c.ChannelID(), Suppress: new(false), RequestToSpeakTimestamp: fluxer.Null[time.Time](),
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for !c.maySpeak() { // the voice server receives the new permissions slightly later
		select {
		case <-tick.C:
		case <-ctx.Done():
			return ErrTimeout
		case <-c.done:
			return c.Err()
		}
	}
	return nil
}

// RaiseHand raises the hand on a stage; a moderator sees it and can make the bot
// a speaker.
func (c *Connection) RaiseHand(ctx context.Context) error {
	return c.client.REST.UpdateCurrentUserVoiceState(ctx, c.guild, &rest.VoiceStateUpdateSelfRequest{
		ChannelID: c.ChannelID(), RequestToSpeakTimestamp: fluxer.Set(time.Now().UTC().Truncate(time.Millisecond)),
	})
}

func (c *Connection) maySpeak() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.room != nil && mayPublish(c.room, livekit.TrackSource_MICROPHONE)
}
