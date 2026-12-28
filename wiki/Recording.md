A bot can hear everybody in the voice channel, each person separately.

> [!CAUTION]
> **Ask people before you record them.** In many countries it is illegal otherwise.

## Joining to listen

As in discord.js, bots are deaf when they join. To hear something, turn that off:

```go
connection, err := voice.JoinVoiceChannel(ctx, client, voice.JoinVoiceChannelOptions{
	ChannelID: channel.ID,
	GuildID:   guild.ID,
	SelfDeaf:  new(false),
})
```

## Who is speaking?

```go
connection.Receiver.Speaking.OnStart(func(userID fluxer.Snowflake) {
	log.Println(userID, "begins")
})
connection.Receiver.Speaking.OnEnd(func(userID fluxer.Snowflake) {
	log.Println(userID, "stops")
})
```

`OnStart` comes with the first sound, at the same moment as the green ring in Fluxer's app.

## Recording somebody

`Subscribe` gives you what one person says. The result is a stream you can read from, in the format Ogg Opus. Every audio player can play it, so just save it to a file:

```go
stream := connection.Receiver.Subscribe(userID, voice.AudioReceiveStreamOptions{
	End: voice.EndBehavior{Behavior: voice.EndBehaviorType.AfterSilence, Duration: time.Second},
})

file, err := os.Create("recording.ogg")
if err != nil {
	return
}
defer file.Close()
io.Copy(file, stream) // ends when they have been silent for a second
```

When does a stream end?

| `voice.EndBehaviorType.` | Ends |
| ------------------------ | ---- |
| `Manual` | only with `stream.Close()`. This is the default |
| `AfterSilence` | when they have stopped speaking for this long |
| `AfterInactivity` | when nothing at all has arrived for this long, for example because they are muted |

## Recording everybody

Begin a file whenever somebody starts to speak:

```go
receiver := connection.Receiver

receiver.Speaking.OnStart(func(userID fluxer.Snowflake) {
	if receiver.Subscriptions()[userID] != nil {
		return // they have only taken a breath, the recording is still running
	}
	stream := receiver.Subscribe(userID, voice.AudioReceiveStreamOptions{
		End: voice.EndBehavior{Behavior: voice.EndBehaviorType.AfterSilence, Duration: time.Second},
	})
	file, err := os.Create(fmt.Sprintf("%s-%d.ogg", userID, time.Now().Unix()))
	if err != nil {
		log.Print(err)
		return
	}
	defer file.Close()
	io.Copy(file, stream)
})
```

Nothing is missing at the beginning, even though you only subscribe when they already speak.

## Repeating what somebody says

A stream is also something you can play:

```go
stream := connection.Receiver.Subscribe(userID, voice.AudioReceiveStreamOptions{
	End: voice.EndBehavior{Behavior: voice.EndBehaviorType.AfterSilence, Duration: time.Second},
})
resource, err := voice.CreateAudioResource(stream)
if err != nil {
	return
}
player.Play(resource)
```

## Packet by packet

For your own processing, go through the single packets. Each one is Opus, usually with 20 milliseconds of sound:

```go
stream := connection.Receiver.Subscribe(userID)
for packet := range stream.Packets() {
	log.Println(packet.UserID, len(packet.Payload), "bytes")
}
```

> [!NOTE]
> The bot only downloads what somebody listens to, and nothing at all while it is deaf.

---

Next: [Video](Video)
