package main

import (
	"context"
	"log"
	"strings"

	fluxer "github.com/aethuel/fluxergo"
)

// registerEvents says which function runs when something happens.
func registerEvents(ctx context.Context, client *fluxer.Client) {
	client.Once(fluxer.Events.ClientReady, ready)
	client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) { messageCreate(ctx, message) })
	client.On(fluxer.Events.Error, func(err error) { log.Print(err) })
}

func ready(client *fluxer.Client) {
	log.Printf("Ready! Logged in as %s", client.User().Tag())
}

// messageCreate runs the command somebody has written, such as !ping.
func messageCreate(ctx context.Context, message *fluxer.Message) {
	name, isCommand := strings.CutPrefix(message.Content, "!")
	if !isCommand || message.Author.Bot {
		return
	}
	command, exists := commands[name]
	if !exists {
		return
	}
	if err := command.run(ctx, message); err != nil {
		log.Printf("!%s: %v", name, err)
	}
}
