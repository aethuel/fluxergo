# [NAME]

A bot for [Fluxer](https://fluxer.app), made with [fluxergo](https://github.com/aethuel/fluxergo).

1. Put the token of your bot into the file `.env`.
2. Start it: `go run .`
3. Write `!ping` in a channel the bot can see.

| File | What it is for |
| ---- | -------------- |
| `main.go` | starts the bot |
| `events.go` | what happens when, for example when somebody writes |
| `commands.go` | the list of commands |
| `ping.go`, `user.go` | two commands, copy one for your own |
| `.env` | the token, it stays on your computer |
