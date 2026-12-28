package main

import (
	"context"

	fluxer "github.com/aethuel/fluxergo"
)

// command is something people can ask the bot for.
type command struct {
	run func(ctx context.Context, message *fluxer.Message) error
}

// commands are all commands of the bot. To add one, write it into a file of its own, like ping.go, and list it here.
var commands = map[string]command{
	"ping": ping,
	"user": user,
}
