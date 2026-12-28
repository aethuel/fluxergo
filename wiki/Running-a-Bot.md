What matters when your bot runs all day: many things at once, limits, broken connections and memory.

## Several things at the same time

Handlers begin in the order of the events. One that waits, for example for an answer, does not hold up the others. So several of them can run at the same time.

If they share a variable, protect it with a `sync.Mutex`. This counts messages:

```go
var (
	mu     sync.Mutex
	counts = map[fluxer.Snowflake]int{}
)

client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	mu.Lock()
	defer mu.Unlock()
	counts[message.Author.ID]++
})
```

> [!WARNING]
> **Unlike in JavaScript, two handlers can really run at the same moment.** Without the mutex, Go stops the program when both write to the map.

### When the order matters

If your bot copies messages into a database, for example, one event should be done before the next one begins. `Sequential` does that for each server on its own:

```go
client := fluxer.NewClient(fluxer.ClientOptions{Sequential: true})
```

`Workers: 1` goes further: everything strictly one after another, on all servers together. `Workers: 10` allows ten handlers at the same time.

Messages to the same channel always go out in the order of the calls, whatever you choose.

## Rate limits

Fluxer allows only so many requests. fluxergo counts along and waits **before** it hits a limit, so you do not have to do anything. A call can therefore take a while, for example up to a minute when creating many channels in a row.

- All in all there are 50 requests per second for each bot.
- Every channel, server and webhook has its own limit on top of that. So a busy channel does not slow down the others.
- Some limits concern only one message, such as editing a published announcement: 3 times, then once every 20 minutes. Only this call waits then.

If you want to know when the bot has to wait:

```go
client.REST.On(rest.Events.RateLimited, func(info *rest.RateLimitData) {
	log.Println("has to wait", info.RetryAfter)
})
```

If you do not want to wait that long, pass a `ctx` with a limit, see [Errors](Errors#a-limit-for-waiting). If the time would not be enough, the error comes immediately.

## When the connection breaks

You do not have to do anything here, either. The bot is usually back within a few tenths of a second and receives what it has missed.

If Fluxer cannot be reached when the bot starts, it keeps trying: at once, then after 1, 2, 4 seconds and so on, at most a minute apart.

> [!TIP]
> **The bot does not come online?** Look at the log. If it says `instance not reachable`, the address may simply be mistyped, which looks just like a server that is down.

## How is it doing?

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content != "!status" {
		return
	}
	message.Reply(ctx, fmt.Sprintf("Ping: %v\nOnline for: %v\nServers: %d",
		client.Ping(), client.Uptime().Round(time.Second), client.Guilds.Cache.Size()))
})
```

`client.IsReady()` and `client.Status()` say whether it is connected right now.

## Ending the bot

`Login` returns when its `ctx` ends, or when somebody calls `client.Destroy()`. It waits until the handlers that are still running are done:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content == "!stop" && message.Author.ID == userID {
		message.Reply(ctx, "Goodbye!")
		client.Destroy()
	}
})
```

## Running it as a service

On a Linux server, systemd starts the bot when the computer starts, and again if it crashes. Build it with `go build -o my-bot` and create `/etc/systemd/system/my-bot.service`:

```ini
[Unit]
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/opt/my-bot/my-bot
WorkingDirectory=/opt/my-bot
EnvironmentFile=/opt/my-bot/.env
Restart=always
DynamicUser=yes

[Install]
WantedBy=multi-user.target
```

Then turn it on with `systemctl enable --now my-bot`. `journalctl -u my-bot -f` shows the log.

## Memory

| What the bot keeps | Memory for 1000 servers (30 channels, 20 roles each) |
| ------------------ | ---------------------------------------------------- |
| nothing (`fluxer.CacheNothing`) | 0.3 MB |
| everything it has seen, the default | 22 MB, plus members and messages as they come |

Events nobody listens to cost almost nothing: fluxergo does not even decode them. So only register what you need. [Client options](Client-Options#what-the-bot-remembers) say how to keep less.

### How fast is it?

Measured on a desktop computer (Ryzen 9800X3D) with Fluxer on the same machine, and with fluxer.com over a normal internet connection:

| | Own instance | fluxer.com |
| --- | --- | --- |
| Logging in until ready | 0.1 s | 0.25 s |
| Sending a message | 13 ms | 72 ms |
| From sending until the event arrives | 12 ms | 58 ms |
| Joining a voice channel | up to 1 s | up to 1.1 s |

fluxergo itself handles about 250,000 messages per second on one core, from the raw data to your handler. So what limits a bot is almost always the network and the [rate limits](#rate-limits).

**In Fluxer's documentation:** [rate limits](https://docs.fluxer.com/topics/rate-limits/).

---

Next: [Large bots](Large-Bots)
