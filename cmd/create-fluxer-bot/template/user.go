package main

import (
	"context"

	fluxer "github.com/aethuel/fluxergo"
)

var user = command{
	run: func(ctx context.Context, message *fluxer.Message) error {
		_, err := message.Reply(ctx, "This command was run by "+message.Author.DisplayName()+".")
		return err
	},
}
