Voice is a **separate module** (`github.com/aethuel/fluxergo/voice`). It brings many dependencies that a normal bot does not need:

```sh
go get github.com/aethuel/fluxergo/voice
```

## Playing music

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	if m.Content != "!play" {
		return
	}
	go func() { // in the background, so the bot keeps responding
		conn, err := voice.Join(ctx, client, m.GuildID, voiceChannelID)
		if err != nil {
			log.Print(err)
			return
		}
		defer conn.Leave()
		if err := conn.PlayFile(ctx, "music.ogg"); err != nil {
			log.Print(err)
		}
	}()
})
```

fluxergo plays **Ogg files with Opus audio**. Convert everything else:

```sh
ffmpeg -i music.mp3 -c:a libopus music.ogg
```

Or directly while playing, without a temporary file:

```go
cmd := exec.CommandContext(ctx, "ffmpeg", "-i", "music.mp3", "-c:a", "libopus", "-f", "ogg", "pipe:1")
out, _ := cmd.StdoutPipe()
cmd.Start()
conn.PlayOgg(ctx, out)
cmd.Wait()
```

**Stopping:** give `PlayFile` its own context and cancel it (`ctx, stop := context.WithCancel(ctx)`, later `stop()`).

## Which channel is someone in?

```go
client := fluxer.New(token, fluxer.WithCache(fluxer.DefaultCache|fluxer.CacheVoiceStates))

if v, ok := client.VoiceState(m.GuildID, m.Author.ID); ok {
	conn, err := voice.Join(ctx, client, m.GuildID, v.ChannelID)
}
```

## Showing video

You need audio and video as separate files:

```sh
ffmpeg -i movie.mp4 -an -c:v libx264 -profile:v baseline -bf 0 -g 60 -f h264 movie.h264
ffmpeg -i movie.mp4 -vn -c:a libopus movie.ogg
```

```go
audio, err := os.Open("movie.ogg")
if err != nil {
	return
}
defer audio.Close()

conn.PlayVideoFile(ctx, "movie.h264", 30, voice.VideoOptions{ // 30 pictures per second
	Screen: true, // as a screen share; without it: as a camera
	Width:  1280,
	Height: 720,
	Audio:  audio,
})
```

fluxergo does not encode, ffmpeg does that. The bot needs the "Video" permission. All of Fluxer's formats work:

| Format | File | ffmpeg instead of `-c:v libx264 …` |
| ------ | ---- | ------ |
| **H.264**, if in doubt use this | `.h264` | see above |
| VP8 | `.ivf` | `-c:v libvpx -g 60 -f ivf` |
| VP9 | `.ivf` | `-c:v libvpx-vp9 -lag-in-frames 0 -g 60 -f ivf` |
| AV1, smallest files | `.ivf` | `-c:v libaom-av1 -usage realtime -cpu-used 8 -lag-in-frames 0 -g 60 -f ivf` |
| H.265 | `.h265` | `-c:v libx265 -x265-params keyint=60:bframes=0 -f hevc` |

Whether viewers can play AV1 or H.265 depends on their device. fluxergo takes care of the lead-in, timing and encryption.

## Receiving

```go
file, _ := os.Create("recording.ogg")
rec, _ := voice.NewRecorder(file)
conn, err := voice.Join(ctx, client, guildID, channelID,
	voice.WithReceiver(func(p *voice.Packet) {
		if p.UserID == userID { // one recording per person
			rec.Write(p)
		}
	}),
	voice.WithVideoReceiver(func(p *voice.Picture) {
		log.Println(p.UserID, p.Codec, len(p.Data), "bytes")
	}),
)
```

Without these options the bot downloads nothing. **Ask people before you record them**, in many countries it is illegal otherwise.

## Encrypted channels

If a server has turned on end-to-end encryption, **everything works the same**. fluxergo encrypts and decrypts on its own, `conn.Encrypted()` tells you whether it is on.

Good to know: the Fluxer instance hands out the key. So the voice server cannot listen in, but the operator of the instance could.

## Stages

On a stage the bot starts as a listener, and `Play` returns `voice.ErrListener`.

```go
if err := conn.BecomeSpeaker(ctx); err != nil { // needs moderator permissions or an invitation
	conn.RaiseHand(ctx) // otherwise: raise your hand and wait for a moderator
}
```

## Also useful

| Action | Call |
| ------ | ---- |
| Switch channels | `conn.Move(ctx, channelID)`, whatever is playing continues there |
| Mute | `conn.SetMute(ctx, true)` |
| Notice when it is over | `<-conn.Done()`, the reason is in `conn.Err()` |

With fluxergo, calls always go through the voice server. If you want to build a direct connection between two users yourself, use `VoiceUpdate.P2P`, `client.SendVoiceSignal` and `Events.VoiceSignal`.

---

Next: [The full API](REST-API)
