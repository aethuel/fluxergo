You can ignore this page until your bot is on hundreds of servers.

## Several connections (sharding)

One connection can have at most 2,500 servers. Then a bot needs several, which is called sharding. fluxergo does this **by itself**. You can also choose the number:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	WS: fluxer.WebSocketOptions{ShardCount: 4},
})
```

Every server belongs to one connection. Your code does not notice any of it, but you can look:

```go
log.Println(guild.Name, "is on connection", guild.ShardID())

for shardID, ping := range client.Pings() {
	log.Println("connection", shardID, "answers after", ping)
}
```

## Several programs

If one program is not enough, a second small program starts the bot several times, each with a part of the servers. It also starts them again if they crash:

```go
manager := fluxer.NewShardingManager("./bot", fluxer.ShardingManagerOptions{Token: token})

manager.OnShardCreate(func(shard *fluxer.Shard) {
	log.Println("started", shard.ID)
	shard.OnDeath(func(err error) { log.Println(shard.ID, "has ended:", err) })
})
if err := manager.Spawn(ctx); err != nil {
	log.Fatal(err)
}
manager.Wait()
```

`"./bot"` is your bot as a finished program, built with `go build`. The bot itself needs no changes: it calls `client.Login(ctx, os.Getenv("FLUXER_TOKEN"))` as always.

With an empty path, the program starts itself. `client.Shard == nil` then tells that it is the first one.

If this computer should only run some of the shards, use `ShardList: []int{0, 1}`, or `manager.CreateShard(3).Spawn(ctx)` for a single one.

### Talking to each other

Each program only knows its own servers. This asks all of them and adds up the answers:

```go
if client.Shard != nil {
	sizes, err := client.Shard.FetchClientValues[int](ctx, "guilds.cache.size")
	if err != nil {
		return
	}
	total := 0
	for _, size := range sizes {
		total += size
	}
	log.Println("on", total, "servers")
}
```

For more than a simple value, write a function. It has to be a global variable, because it runs in the other programs:

```go
package main

import (
	"context"
	"log"

	fluxer "github.com/aethuel/fluxergo"
)

var countBots = fluxer.NewShardEval("countBots", func(client *fluxer.Client, minimum int) (int, error) {
	bots := client.Users.Cache.Filter(func(user *fluxer.User) bool { return user.Bot })
	return max(bots.Size(), minimum), nil
})

func report(ctx context.Context, client *fluxer.Client) {
	numbers, err := client.Shard.BroadcastEval(ctx, countBots, fluxer.BroadcastEvalOptions[int]{Context: 1})
	if err != nil {
		log.Print(err)
		return
	}
	log.Println(numbers)
}

func main() {}
```

### Updating without a break

`RespawnAll` starts one program after another, so the bot is never offline everywhere:

```go
client.Shard.RespawnAll() // or manager.RespawnAll(ctx)
```

## Restarting without missing anything

Fluxer keeps a session for 60 seconds. If the bot remembers where it was, it goes on there after a restart and gets everything that has happened in between. You decide where to store it, here in a file:

```go
client := fluxer.NewClient(fluxer.ClientOptions{WS: fluxer.WebSocketOptions{
	UpdateSessionInfo: func(shardID int, info *fluxer.SessionInfo) {
		data, _ := json.Marshal(info) // nil: there is nothing to go on with
		os.WriteFile(fmt.Sprint("session-", shardID, ".json"), data, 0o600)
	},
	RetrieveSessionInfo: func(shardID int) (*fluxer.SessionInfo, error) {
		data, err := os.ReadFile(fmt.Sprint("session-", shardID, ".json"))
		if err != nil {
			return nil, nil // the first start
		}
		var info *fluxer.SessionInfo
		return info, json.Unmarshal(data, &info)
	},
}})
```

## One limit for all programs

Each program counts its requests itself, but Fluxer counts all of them together. This program passes them on and waits for everybody:

```sh
go run github.com/aethuel/fluxergo/cmd/fluxer-proxy@latest -instance https://chat.example.org -listen 127.0.0.1:8080
```

The bots then send everything there:

```go
client := fluxer.NewClient(fluxer.ClientOptions{REST: rest.Options{
	API:                     "http://127.0.0.1:8080",
	GlobalRequestsPerSecond: -1, // the proxy counts
}})
```

> [!CAUTION]
> **Only your own programs may reach the proxy**, because they send the token along.

To build it into a program of your own, use `rest.Proxy`.

## One program receives, others work

The module `brokers` passes messages through [Redis](https://redis.io). It is separate, like `voice`:

```sh
go get github.com/aethuel/fluxergo/brokers
```

The program that receives keeps nothing in memory and only passes on:

```go
broker := brokers.NewPubSubRedisBroker(redis.NewClient(&redis.Options{Addr: "localhost:6379"}))
client := fluxer.NewClient(fluxer.ClientOptions{MakeCache: fluxer.CacheNothing})

client.WS.On(fluxer.WebSocketShardEvents.Dispatch, func(packet *fluxer.RawPacket, shardID int) {
	broker.Publish(ctx, "events", packet)
})
client.Login(ctx, token)
```

The others share the work. Each event goes to only one of them, because they are in the same group:

```go
broker := brokers.NewPubSubRedisBroker(
	redis.NewClient(&redis.Options{Addr: "localhost:6379"}),
	brokers.RedisBrokerOptions{Group: "workers"},
)
client := fluxer.NewClient(fluxer.ClientOptions{MakeCache: fluxer.CacheNothing})
client.REST.SetAuth(rest.Bot(token)) // instead of Login

client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content == "!ping" {
		message.Reply(ctx, "Pong!")
	}
})

broker.On("events", func(event *brokers.Message[*fluxer.RawPacket]) {
	client.WS.HandlePacket(ctx, event.Data, 0)
	event.Ack(ctx) // handed over, the handlers may still be running
})
broker.Subscribe(ctx, "events")
```

`brokers.NewRPCRedisBroker` also waits for an answer: `broker.Call[string](ctx, "question", data)` on one side, `message.Reply(ctx, answer)` on the other.

**In Fluxer's documentation:** [sharding](https://docs.fluxer.com/gateway/overview/#sharding) and [limits of the gateway](https://docs.fluxer.com/gateway/limits-and-rate-limits/).

---

Next: [Questions and answers](FAQ)
