## API errors

```go
_, err := client.Send(ctx, channelID, "Hello")
var apiErr *fluxer.APIError
if errors.As(err, &apiErr) {
	log.Println(apiErr.Status, apiErr.Code) // e.g. 403 MISSING_PERMISSIONS
}
```

If a value is wrong, `apiErr.Fields` names the field and the reason.

## Handlers run in parallel

Events of the **same** server arrive one after another in the right order. **Different** servers run at the same time. If handlers share a variable, protect it:

```go
var (
	mu     sync.Mutex
	counts = map[fluxer.Snowflake]int{}
)
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	mu.Lock()
	defer mu.Unlock()
	counts[m.Author.ID]++
})
```

Simpler but slower: `fluxer.New(token, fluxer.WithWorkers(1))` runs everything one after another.

If a handler takes long, start the work with `go` so that other events of the same server don't have to wait. This matters most for `ShardDisconnect` and `Error`: the connection may wait until these handlers are done.

## Connection and rate limits

- If Fluxer cannot be reached when the bot starts, it keeps trying: at once, then after 1, 2, 4 seconds and so on, at most a minute apart. The log says `instance not reachable`. `Login` only returns an error when trying again would not help, such as a wrong token. A mistyped address can look just like a server that is down, so check the log if the bot does not come online.
- If the connection drops, the bot is usually back within a few tenths of a second and receives what it missed.
- The client waits before it hits a rate limit. A call can therefore take a while, for example up to a minute when creating many channels in a row. Limit this with `context.WithTimeout`; if the time is not enough, the error comes immediately.
- Every channel, server and webhook has its own limit, so a busy channel does not slow down the others. On top of that there are 50 requests per second in total. If your server allows more: `fluxer.WithGlobalRateLimit(1200)`, or `-1` for no limit at all.
- Some limits only concern one message, one channel or a certain content, for example editing a published message (3 times, then once every 20 minutes) or mentioning everyone in a large server. Only the refused call waits then, everything else goes on. Such waits can take hours, so set a deadline here; the error also contains the server's answer (`apiErr.Code`, `apiErr.RetryAfter`).
- If you restart the bot very often in a row, the server makes it wait briefly.

## Your own HTTP client

Do you need a proxy or your own certificate? Pass an `http.Client`, fluxergo uses it for API calls, for the live connection and for the connection to the voice server:

```go
proxy, _ := url.Parse("http://proxy.example.org:3128")
fluxer.New(token, fluxer.WithHTTPClient(&http.Client{
	Transport: &http.Transport{Proxy: http.ProxyURL(proxy)},
}))
```

If your `Transport` is your own type, for example for logging, it must not wrap `res.Body` when `res.StatusCode` is 101 (`http.StatusSwitchingProtocols`). Otherwise the live connection never comes up and the log says `response body is not a io.ReadWriteCloser`.

Sound and video themselves are sent directly to the voice server (WebRTC, usually UDP). No HTTP client can carry them, so a firewall has to let them through.

## Saving memory

By default, servers, channels and roles are cached. You can always use less:

```go
fluxer.New(token, fluxer.WithCache(fluxer.CacheNone))
```

| Cache | Memory for 1000 servers (30 channels, 20 roles each) |
| ----- | ---------------------------------------------------- |
| `CacheNone` | 0.3 MB |
| `CacheGuilds` | 1.1 MB |
| `DefaultCache` | 22 MB |

Add members and voice states with `fluxer.CacheMembers` and `fluxer.CacheVoiceStates`. Without a cache, `Guilds.Get`, `m.Guild()` and `PermissionsIn` return nothing, `Fetch` still works.

Events nobody listens to cost almost nothing: fluxergo does not even decode them. So only register what you need.

## A lot of servers (sharding)

From about 2500 servers, Fluxer requires several connections. fluxergo then splits up **on its own**. If you spread the bot across several machines, set the split yourself:

```go
fluxer.New(token, fluxer.WithShards(4, 0, 1)) // 4 in total, this process takes 0 and 1
```

## Measured

On the development machine (8 threads), one connection: about 500,000 events per second up to the handler.

## What fluxergo cannot do

Direct calls without a voice server (the building blocks are there, see [Voice](Voice-and-Video#also-useful)) and compression of the gateway connection (zstd; it would save bandwidth but cost CPU time and memory).
