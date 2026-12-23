package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"time"

	fluxer "github.com/aethuel/fluxergo"
)

func main() {
	var opts []fluxer.Option
	if instance := os.Getenv("FLUXER_INSTANCE"); instance != "" {
		opts = append(opts, fluxer.WithInstance(instance))
	}
	client := fluxer.New(os.Getenv("FLUXER_BOT_TOKEN"), opts...)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client.On(fluxer.Events.Ready, func(r *fluxer.Ready) {
		log.Printf("logged in as %s on %d servers", r.User.Username, len(r.Guilds))
		if err := client.SetStatus(ctx, fluxer.StatusOnline, "!ping | !info"); err != nil {
			log.Print(err)
		}
	})
	client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
		if m.Author.Bot {
			return
		}
		if err := handle(ctx, client, m); err != nil {
			log.Print(err)
		}
	})
	client.On(fluxer.Events.GuildMemberAdd, func(mem *fluxer.Member) {
		log.Printf("new member: %s", mem.DisplayName())
	})
	client.On(fluxer.Events.Error, func(err error) { log.Print(err) })

	if err := client.Login(ctx); err != nil {
		log.Fatal(err)
	}
}

func handle(ctx context.Context, client *fluxer.Client, m *fluxer.Message) (err error) {
	switch m.Content {
	case "!ping":
		_, err = m.Reply(ctx, fmt.Sprintf("Pong! (%v)", client.Latency()))
	case "!info":
		embed := fluxer.Embed{Title: "Direct message", Color: 0x5865F2, Fields: []fluxer.EmbedField{{Name: "You", Value: m.Author.Mention(), Inline: true}}}
		if g := m.Guild(); g != nil {
			embed.Title = g.Name
		}
		_, err = m.ReplyEmbed(ctx, embed)
	case "!name":
		go askName(ctx, client, m) // waits for an answer, so run it in the background
	case "!poll":
		_, err = m.ReplyMessage(ctx, fluxer.MessageSend{Poll: fluxer.NewPoll("Pizza?", 1, "yes", "no")})
	case "!thread":
		var thread *fluxer.Channel
		if thread, err = m.StartThread(ctx, "Discussion"); err == nil {
			_, err = thread.Send(ctx, "Let's go!")
		}
	case "!file":
		_, err = m.ReplyMessage(ctx, fluxer.MessageSend{Files: []fluxer.File{{Name: "hello.txt", Reader: strings.NewReader("Hello!")}}})
	}
	return err
}

func askName(ctx context.Context, client *fluxer.Client, m *fluxer.Message) {
	if _, err := m.Reply(ctx, "What's your name?"); err != nil {
		log.Print(err)
		return
	}
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	answer, err := client.WaitFor(wait, fluxer.Events.MessageCreate, func(r *fluxer.Message) bool {
		return r.ChannelID == m.ChannelID && r.Author.ID == m.Author.ID
	})
	if err != nil {
		return // no answer
	}
	if _, err := answer.Reply(ctx, "Hello "+answer.Content+"!"); err != nil {
		log.Print(err)
	}
}
