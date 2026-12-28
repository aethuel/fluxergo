This page is about calls in direct messages and groups.

> [!IMPORTANT]
> **Only user accounts can call and be called.** Fluxer does not let bots do that, they use [voice channels](Voice-and-Video) instead. How to sign in with an account is on the page about [user accounts](User-Accounts).

## Calling somebody

Open the direct message, ring, and wait until somebody answers:

```go
dm, err := client.Users.CreateDM(ctx, userID)
if err != nil {
	log.Fatal(err)
}
connection, err := voice.Call(ctx, client, voice.JoinVoiceChannelOptions{ChannelID: dm.ID})
if err != nil {
	log.Fatal(err)
}
defer connection.Destroy()

err = connection.WaitForOthers(ctx)
if errors.Is(err, voice.ErrNoAnswer) {
	log.Print("nobody answered")
	return
}
log.Println("talking to", connection.Users())
```

It rings for 30 seconds. By default, only friends can ring each other. You can ask before:

```go
if ok, err := dm.CanRing(ctx); err == nil && !ok {
	log.Println("they do not want to be called")
}
```

From here on, everything works like in a voice channel. This plays a greeting and hangs up:

```go
player := voice.CreateAudioPlayer()
connection.Subscribe(player)

resource, err := voice.CreateAudioResource("hello.ogg")
if err != nil {
	return
}
player.Play(resource)
voice.EntersState(ctx, player, voice.AudioPlayerStatus.Idle) // wait until it is over
connection.Destroy()
```

## Being called

`CallCreate` comes when somebody calls. `RingsFor` says whether they mean you:

```go
client.On(fluxer.Events.CallCreate, func(call *fluxer.Call) {
	if !call.RingsFor(client.User().ID) {
		return
	}
	connection, err := voice.JoinVoiceChannel(ctx, client, voice.JoinVoiceChannelOptions{ChannelID: call.ChannelID})
	if err != nil {
		log.Print(err)
		return
	}
	log.Println("talking to", connection.Users())
})
```

If you do not want to answer, use `call.Decline(ctx)`.

## During a call

```go
for _, call := range client.Calls() {
	log.Println(len(call.VoiceStates), "are in it, still ringing for", call.Ringing)
}

dm.Ring(ctx, userID)        // once more
dm.StopRinging(ctx, userID)
```

`Events.CallUpdate` tells you when it stops ringing, `Events.VoiceStateUpdate` when somebody comes or goes, and `Events.CallDelete` when the call is over.

## Directly from person to person

Normally, sound and video go through the voice server of the instance. Fluxer can also connect people directly, which is faster:

```go
connection, err := voice.Call(ctx, client, voice.JoinVoiceChannelOptions{
	ChannelID:  dm.ID,
	PeerToPeer: true,
})
if err != nil {
	log.Fatal(err)
}
log.Print("direct: ", connection.Direct())
```

> [!CAUTION]
> **Everybody in the call then learns the IP address of the others.** That is why it only happens if everybody agrees, with this option or with a click in Fluxer.

What you should know about it:

- The administrators of the instance have to allow it. Otherwise the call goes through the voice server, and `connection.Direct()` is false.
- At most four people fit into a direct call.
- The instance needs its voice server all the same. Where voice is turned off, `voice.Call` fails with `voice.ErrTimeout` after 15 seconds.
- If two people cannot reach each other, fluxergo moves the call to the voice server. You can also do that yourself with `connection.UseServer(ctx)`. It applies to everybody.
- Without this option, joining a direct call fails with `voice.ErrPeerToPeer`. Bots always get this error.
- It works the same in voice channels: `voice.JoinVoiceChannel` with `PeerToPeer: true`.

At home or in the same network, it just works. Across the internet, people often need a STUN server to find each other. If the instance does not name one, add it. `webrtc` is `github.com/pion/webrtc/v4`:

```go
voice.Call(ctx, client, voice.JoinVoiceChannelOptions{
	ChannelID:  dm.ID,
	PeerToPeer: true,
	ICEServers: []webrtc.ICEServer{{URLs: []string{"stun:stun.example.org:3478"}}},
})
```

**In Fluxer's documentation:** [calls](https://docs.fluxer.com/http-api/calls/).

---

Next: [Errors](Errors)
