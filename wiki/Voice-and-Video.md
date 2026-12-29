Your bot can join voice channels, play music, listen, record and show videos. This page is about the connection to a voice channel. What you do with it has pages of its own:

- [Audio player](Audio-Player): play, pause, a list of songs
- [Audio resources](Audio-Resources): what can be played, and how loud
- [Recording](Recording): hear what others say
- [Video](Video): show a film or the screen

## Installing

Voice is a **separate module**, because it brings many dependencies that a normal bot does not need:

```sh
go get github.com/aethuel/fluxergo/voice
```

For everything that is not Opus yet, such as MP3 or MP4, you also need [ffmpeg](https://ffmpeg.org) on the computer the bot runs on.

## How it works

It works like `@discordjs/voice`. There are three parts:

| Part | What it is |
| ---- | ---------- |
| **Connection** | in which channel the bot is |
| **Player** | plays, pauses, stops |
| **Resource** | one song |

The connection listens to a player, and the player plays a resource. Because they are separate, one player can play in several channels at once.

This plays a song when somebody writes `!play`:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content != "!play" || message.Member == nil {
		return
	}
	if message.Member.Voice().ChannelID == "" {
		message.Reply(ctx, "Join a voice channel first.")
		return
	}

	connection, err := voice.JoinVoiceChannel(ctx, client, voice.JoinVoiceChannelOptions{
		ChannelID: message.Member.Voice().ChannelID,
		GuildID:   message.GuildID,
	})
	if err != nil {
		log.Print(err)
		return
	}

	resource, err := voice.CreateAudioResource("music.mp3")
	if err != nil {
		log.Print(err)
		return
	}

	player := voice.CreateAudioPlayer()
	connection.Subscribe(player)
	player.On(voice.AudioPlayerStatus.Idle, func(old, now voice.AudioPlayerState) {
		connection.Destroy() // the song is over
	})
	player.Play(resource)
})
```

## Joining and leaving

`JoinVoiceChannel` waits until the connection is up. If the bot is already in a channel of this server, it moves.

You do not have to keep the connection yourself. For each server there is one, and you can get it at any time:

```go
if connection := voice.GetVoiceConnection(guild.ID); connection != nil {
	connection.Destroy() // leaves the channel
}
```

You can ask beforehand whether it is going to work:

```go
switch {
case channel.Full():
	log.Println("no room left")
case !channel.Joinable():
	log.Println("I am not allowed to join")
case !channel.Speakable():
	log.Println("I may join, but not speak")
}
```

`connection.Disconnect()` leaves as well, but keeps the connection. `connection.Rejoin(ctx)` then comes back.

## Moving, muting

`Rejoin` also changes the settings. What is playing goes on in the new channel:

```go
config := connection.JoinConfig()
config.ChannelID = channelID
config.SelfMute = true
connection.Rejoin(ctx, config)
```

## Life cycle

A connection is always in one of these states:

| `voice.VoiceConnectionStatus.` | Meaning |
| ------------------------------ | ------- |
| `Signalling` | asks Fluxer for a place in the channel |
| `Connecting` | connects to the voice server |
| `Ready` | it is there |
| `Disconnected` | it has lost its place, until `Rejoin` |
| `Destroyed` | it is over |

React to a change with `On`:

```go
connection.On(voice.VoiceConnectionStatus.Disconnected, func(old, now voice.VoiceConnectionState) {
	log.Println("out of the channel:", now.Reason)
	connection.Destroy()
})
```

> [!NOTE]
> If the voice server fails, the connection comes back by itself, and it follows when somebody moves the bot. So `Disconnected` really means that it is over: somebody has removed the bot, or the channel is gone.

`EntersState` waits for a state instead. It works with connections and players, and gives up when `ctx` ends:

```go
short, cancel := context.WithTimeout(ctx, 10*time.Second)
defer cancel()

if err := voice.EntersState(short, connection, voice.VoiceConnectionStatus.Ready); err != nil {
	log.Println("it is not back after 10 seconds")
}
```

## On a stage

On a [stage](Channels#stages), the bot begins as a listener. The player waits until it may speak. As a moderator, or with an invitation, it can do that at once. Otherwise it raises its hand:

```go
me := guild.Members.Me().Voice()
if err := me.SetSuppressed(ctx, false); err != nil {
	me.SetRequestToSpeak(ctx, true)
}
```

## Encrypted channels

If a server has turned on end-to-end encryption, you do not have to do anything. fluxergo encrypts and decrypts by itself:

```go
if connection.Encrypted() {
	log.Println("this conversation is encrypted")
}
```

Good to know: the Fluxer instance hands out the key. So the voice server cannot listen in, but the operator of the instance could.

## Fluxer's new voice server

Today, Fluxer uses LiveKit for voice almost everywhere, and so does this module. Fluxer is testing a voice server of its own, which will replace it.

> [!IMPORTANT]
> **This module cannot join calls on the new voice server yet**, neither for bots nor for user accounts. `JoinVoiceChannel` then returns a `*fluxer.GatewayError` with the code `VOICE_E2EE_REQUIRED` and `FluxerVoice` set to true. On self-hosted instances, LiveKit is still the default.

Fluxer lets bots in since version 2026.1229 (older versions refuse every bot), but the new server speaks another protocol: QUIC instead of WebRTC, and everything is end-to-end encrypted. Support for it is planned.

**In Fluxer's documentation:** [voice](https://docs.fluxer.com/voice/).

---

Next: [Audio player](Audio-Player)
