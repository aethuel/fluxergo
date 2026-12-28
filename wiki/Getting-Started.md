On this page you build a small bot that answers `!ping` with `Pong!`.

## What you need

- **Go 1.27 or newer**, from [go.dev/dl](https://go.dev/dl/). `go version` shows which one you have.
- **A bot token.** In Fluxer, open Settings → Applications, create an application and copy the bot token. On the same page you find the link to invite the bot to your server.

> [!CAUTION]
> **The token is like a password.** Anyone who has it controls your bot. Never write it into your code and never publish it.

## The quick way

This creates a folder with a small bot that already works:

```sh
go run github.com/aethuel/fluxergo/cmd/create-fluxer-bot@latest my-bot
cd my-bot
```

Put your token into the file `.env` and start the bot with `go run .`. Then write `!ping` in a channel the bot can see.

## Step by step

Create a folder for your bot and add fluxergo to it:

```sh
mkdir my-bot && cd my-bot
go mod init my-bot
go get github.com/aethuel/fluxergo
```

Then create a file called `main.go`:

```go
package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	fluxer "github.com/aethuel/fluxergo"
)

func main() {
	// Create a new client
	client := fluxer.NewClient()

	// The bot runs until you press Ctrl+C
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// When the client is ready, run this code (only once)
	client.Once(fluxer.Events.ClientReady, func(client *fluxer.Client) {
		log.Printf("Ready! Logged in as %s", client.User().Tag())
	})

	// Run this code for every new message
	client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
		if message.Author.Bot { // otherwise two bots could answer each other forever
			return
		}
		if message.Content == "!ping" {
			if _, err := message.Reply(ctx, "Pong!"); err != nil {
				log.Print(err)
			}
		}
	})

	// Log in to Fluxer with your client's token
	if err := client.Login(ctx, os.Getenv("FLUXER_TOKEN")); err != nil {
		log.Fatal(err)
	}
}
```

Start it:

```sh
export FLUXER_TOKEN="your-token"
go run .
```

After a moment you see `Ready! Logged in as …`, and the bot is online.

## What the code does

`fluxer.NewClient` creates the bot, but it does not connect yet. `client.On` remembers which function to call when something happens. What can happen is on the page about [events](Events).

`client.Login` connects and then **waits** until the bot ends. That is why it is the last line: nothing below it runs while the bot is online. If Fluxer is down, now or later, the bot keeps trying until it is back. `Login` only returns an error if trying again would not help, for example because the token is wrong.

`ctx` is short for context and means "stop when this ends". Every function that asks the server takes it as its first argument. Here it ends when you press Ctrl+C.

Go has no exceptions. A function that can fail returns an error, and you check it:

```go
sent, err := channel.Send(ctx, "Hello")
if err != nil {
	log.Print(err)
	return
}
log.Println("sent", sent.ID)
```

> [!NOTE]
> Short examples in this guide sometimes leave out the check. In your own bot, better look at every error. The page about [errors](Errors) shows how.

## A self-hosted instance

Without anything else, the bot connects to the official Fluxer. Tell it the address of another instance like this:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	Instance: "https://chat.example.org",
})
```

The other settings are on the page about [client options](Client-Options). You can leave out all of them.

## Several bots in one program

Every client is independent, so you can create as many as you like. `go` starts one in the background:

```go
a, b := fluxer.NewClient(), fluxer.NewClient()

go a.Login(ctx, tokenA)
b.Login(ctx, tokenB)
```

---

Next: [Events](Events)
