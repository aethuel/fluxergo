package fluxer

import (
	"context"
	"iter"
	"sync"
)

// Collect yields matching events in a for loop until ctx ends or the loop breaks
// (match nil: all of them). Inside a handler, run the loop in a goroutine.
func (c *Client) Collect[T any](ctx context.Context, ev Event[T], match func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		var mu sync.Mutex
		var queue []T
		wake := make(chan struct{}, 1)
		off := c.Watch(ev, func(v T) {
			if match != nil && !match(v) {
				return
			}
			mu.Lock()
			queue = append(queue, v)
			mu.Unlock()
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		defer off()
		for {
			select {
			case <-wake:
			case <-ctx.Done():
				return
			}
			mu.Lock()
			batch := queue
			queue = nil
			mu.Unlock()
			for _, v := range batch {
				if !yield(v) {
					return
				}
			}
		}
	}
}

// CollectReactions collects new reactions to this message, see Client.Collect.
// The bot's own reactions are skipped.
func (m *Message) CollectReactions(ctx context.Context) iter.Seq[*Reaction] {
	if m.client == nil {
		return func(func(*Reaction) bool) {}
	}
	return m.client.Collect(ctx, Events.MessageReactionAdd, func(r *Reaction) bool {
		me := m.client.User()
		return r.MessageID == m.ID && (me == nil || r.UserID != me.ID)
	})
}

// CollectMessages collects new messages in this channel, see Client.Collect.
// The bot's own messages are skipped.
func (ch *Channel) CollectMessages(ctx context.Context) iter.Seq[*Message] {
	if ch.client == nil {
		return func(func(*Message) bool) {}
	}
	return ch.client.Collect(ctx, Events.MessageCreate, func(m *Message) bool {
		me := ch.client.User()
		return m.ChannelID == ch.ID && (me == nil || m.Author.ID != me.ID)
	})
}
