package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/voice"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: player <file.ogg>")
	}
	opts := []fluxer.Option{fluxer.WithCache(fluxer.DefaultCache | fluxer.CacheVoiceStates)}
	if instance := os.Getenv("FLUXER_INSTANCE"); instance != "" {
		opts = append(opts, fluxer.WithInstance(instance))
	}
	client := fluxer.New(os.Getenv("FLUXER_BOT_TOKEN"), opts...)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
		if m.Content == "!play" {
			go play(ctx, client, m, os.Args[1])
		}
	})
	if err := client.Login(ctx); err != nil {
		log.Fatal(err)
	}
}

func play(ctx context.Context, client *fluxer.Client, m *fluxer.Message, file string) {
	state, ok := client.VoiceState(m.GuildID, m.Author.ID)
	if !ok {
		_, _ = m.Reply(ctx, "Join a voice channel first.")
		return
	}
	conn, err := voice.Join(ctx, client, m.GuildID, state.ChannelID)
	if err != nil {
		log.Print(err)
		return
	}
	defer conn.Leave()
	if err := conn.PlayFile(ctx, file); err != nil {
		log.Print(err)
	}
}
