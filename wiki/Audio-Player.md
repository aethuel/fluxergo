An audio player plays [audio resources](Audio-Resources). Every [voice connection](Voice-and-Video) that has subscribed to it hears them.

## Creating a player

```go
player := voice.CreateAudioPlayer()
connection.Subscribe(player)
```

## Playing

```go
resource, err := voice.CreateAudioResource("music.mp3")
if err != nil {
	log.Print(err)
	return
}
player.Play(resource)
```

`Play` returns at once. The music goes on in the background, and in Fluxer the bot is shown as speaking while there is something to hear.

> [!IMPORTANT]
> **A player only plays one resource at a time.** If you play another one, it replaces the first.

## Pausing and stopping

```go
player.Pause()
player.Unpause() // goes on where it was
player.Stop()
```

After `Stop`, the resource is over. To hear it again, create a new one.

## One player, several channels

Let several connections subscribe to the same player, for example for a radio. Then everybody hears the same at the same time, and the song is only converted once:

```go
player := voice.CreateAudioPlayer()
for _, connection := range voice.GetVoiceConnections() {
	connection.Subscribe(player)
}
```

For **different** music in each channel, create a player for each of them. A bot can be in one channel per server, and on as many servers as you like.

This stops a channel from listening, without stopping the player:

```go
subscription := connection.Subscribe(player)
subscription.Unsubscribe()
```

## Life cycle

| `voice.AudioPlayerStatus.` | Meaning |
| -------------------------- | ------- |
| `Idle` | nothing to play |
| `Buffering` | waits for the first sound of a resource |
| `Playing` | it plays |
| `Paused` | you have paused it |
| `AutoPaused` | there is no connection to play to. It goes on by itself as soon as there is one |

```go
player.On(voice.AudioPlayerStatus.Playing, func(old, now voice.AudioPlayerState) {
	log.Println("now playing:", now.Resource.Metadata)
})
```

## A list of songs

When a song is over, the player becomes `Idle`. That is the moment to play the next one:

```go
queue := []string{"one.mp3", "two.mp3", "three.mp3"}

playNext := func() {
	if len(queue) == 0 {
		return
	}
	song := queue[0]
	queue = queue[1:]
	resource, err := voice.CreateAudioResource(song, voice.CreateAudioResourceOptions{Metadata: song})
	if err != nil {
		log.Print(err)
		return
	}
	player.Play(resource)
}

player.On(voice.AudioPlayerStatus.Idle, func(old, now voice.AudioPlayerState) { playNext() })
playNext()
```

To skip a song, `player.Stop()` is enough: the player becomes `Idle`, and the next one begins.

> [!NOTE]
> If commands can change `queue` as well, protect it with a `sync.Mutex`, see [Running a bot](Running-a-Bot#several-things-at-the-same-time).

## Handling errors

A file can be broken, or an address can be wrong. `OnError` tells you which resource it was:

```go
player.OnError(func(err *voice.AudioPlayerError) {
	log.Println("cannot play", err.Resource.Metadata, err)
})
```

Afterwards, the player is `Idle`. So the list of songs above simply goes on with the next one.

> [!IMPORTANT]
> **`Idle` always tells you that something is over, `OnError` does not.** When a radio station goes off the air, it often looks like a song that has ended, and then there is no error.

## Radio stations

You play a radio station like a song. But it has no end, and it can be gone for a while.

If nothing arrives for a tenth of a second, the player stops. Give a radio station more time. Meanwhile there is silence, and as soon as something arrives, it goes on:

```go
player := voice.CreateAudioPlayer(voice.CreateAudioPlayerOptions{
	MaxMissedFrames: 500, // 10 seconds, because each one lasts 20 milliseconds
})
```

If you play an address, it also uses this time to connect again. That helps if the station is back after a few seconds. If it takes longer, the player becomes `Idle`, and you have to start again yourself:

```go
for ctx.Err() == nil {
	resource, err := voice.CreateAudioResource("https://example.com/radio.mp3")
	if err != nil {
		log.Print(err)
		return
	}
	player.Play(resource)
	if err := voice.EntersState(ctx, player, voice.AudioPlayerStatus.Idle); err != nil {
		break // ctx has ended
	}
	time.Sleep(5 * time.Second) // do not ask the station all the time
}
player.Stop()
```

This plays until `ctx` ends. Start it with `go`, so that your bot can do something else meanwhile, and use the player only for the radio.

> [!NOTE]
> After a pause, the player goes on where it was. So from then on, you hear the radio later than everybody else. To hear it live again, play it anew.

## Without listeners

If no connection is there, the player pauses. You can also let it play on or stop:

```go
player := voice.CreateAudioPlayer(voice.CreateAudioPlayerOptions{
	NoSubscriber: voice.NoSubscriberBehavior.Play,
})
```

---

Next: [Audio resources](Audio-Resources)
