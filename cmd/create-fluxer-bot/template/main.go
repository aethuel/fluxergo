package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	fluxer "github.com/aethuel/fluxergo"
)

func main() {
	loadEnv(".env")

	// Ctrl+C ends the bot.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client := fluxer.NewClient(fluxer.ClientOptions{
		Instance: os.Getenv("FLUXER_INSTANCE"), // empty: fluxer.app
	})
	registerEvents(ctx, client)

	if err := client.Login(ctx, os.Getenv("FLUXER_TOKEN")); err != nil {
		log.Fatal(err)
	}
}
