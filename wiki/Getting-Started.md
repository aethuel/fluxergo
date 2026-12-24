## What you need

- **Go 1.27 or newer.** With Nix, `nix develop` in the project folder is enough.
- **A bot token.** In Fluxer: Settings → Applications → new application → copy the bot token. Then invite the bot to your server with the OAuth2 link.

The token is like a password. **Never** put it in your code and never publish it.

## Your first bot

File `main.go`:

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
	client := fluxer.New(os.Getenv("FLUXER_BOT_TOKEN"))

	// Runs until you press Ctrl+C.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client.On(fluxer.Events.Ready, func(r *fluxer.Ready) {
		log.Printf("Logged in as %s", r.User.Username)
	})

	client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
		if m.Author.Bot { // don't answer bots, or they keep answering each other forever
			return
		}
		if m.Content == "!ping" {
			if _, err := m.Reply(ctx, "Pong!"); err != nil {
				log.Print(err)
			}
		}
	})

	if err := client.Login(ctx); err != nil {
		log.Fatal(err)
	}
}
```

Run it:

```sh
export FLUXER_BOT_TOKEN="your-token"
go run .
```

> No project yet? Run `go mod init mybot`, then `go get github.com/aethuel/fluxergo`.

## What happens here?

- `fluxer.New` creates the bot but does not connect yet.
- `client.On(event, function)` remembers what to do when something happens.
- `client.Login(ctx)` connects and **waits** until `ctx` ends. That is why it comes last. If Fluxer is down, now or later, the bot keeps trying until it is back. An error only comes back when trying again would not help, for example with a wrong token.
- `ctx` (context) means "stop when this ends". Every action receives it.
- Go has no exceptions. Functions return an error `err`, and you check `if err != nil`.

## Self-hosted instance

```go
client := fluxer.New(token, fluxer.WithInstance("https://chat.example.org"))
```

## Several bots in one program

Every `fluxer.New` is independent:

```go
a := fluxer.New(tokenA)
b := fluxer.New(tokenB)
go a.Login(ctx) // "go" means: in the background
b.Login(ctx)
```

---

Next: [Events](Events)
