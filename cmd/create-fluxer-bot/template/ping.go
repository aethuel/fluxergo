package main

import (
	"context"

	fluxer "github.com/aethuel/fluxergo"
)

var ping = command{
	run: func(ctx context.Context, message *fluxer.Message) error {
		_, err := message.Reply(ctx, "Pong!")
		return err
	},
}
