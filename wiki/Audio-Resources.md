An audio resource is one thing to play: a file, a radio station, a recording. A [player](Audio-Player) plays it.

## Creating a resource

From a file:

```go
resource, err := voice.CreateAudioResource("music.mp3")
```

From the web, for example a radio station:

```go
resource, err := voice.CreateAudioResource("https://example.com/radio.mp3")
```

What to do when the station is gone for a while: [Radio stations](Audio-Player#radio-stations).

Or from anything you can read from, such as an answer to a request:

```go
response, err := http.Get("https://example.com/speech.ogg")
if err != nil {
	return
}
resource, err := voice.CreateAudioResource(response.Body) // closed at the end
```

> [!CAUTION]
> **Only use addresses and paths you trust.** ffmpeg opens whatever they name, so never take them from a message.

A resource can only be played **once**. To play the same song again, create a new one.

## Which formats work?

| Format | What happens |
| ------ | ------------ |
| Opus in Ogg or WebM (`.ogg`, `.opus`, `.webm`) | sent as it is, without ffmpeg |
| MP3, AAC, FLAC, WAV, MP4 and everything else [ffmpeg](https://ffmpeg.org) knows | converted while it plays |

Without ffmpeg, only the first line works. For the rest, you then get `voice.ErrNoFFmpeg`:

```go
_, err := voice.CreateAudioResource("music.mp3")
if errors.Is(err, voice.ErrNoFFmpeg) {
	log.Print("please install ffmpeg")
}
```

If ffmpeg is not in the usual place, set `voice.FFmpegPath`.

### Saving computing power

Converting music costs little, but Opus costs next to nothing. If a song is played often, convert it once beforehand:

```sh
ffmpeg -i music.mp3 -c:a libopus -b:a 128k music.ogg
```

## Volume

You can change it at any time, also while it plays. `1` is the normal volume:

```go
resource.Volume.SetVolume(0.5)
```

People do not hear half the numbers as half as loud. For a slider, this one suits better:

```go
resource.Volume.SetVolumeLogarithmic(0.5) // sounds half as loud
```

> [!TIP]
> Set the volume before you play the resource. Then it is only converted once.

## Knowing what is playing

`Metadata` is for whatever you want to remember about the resource:

```go
type song struct{ Title, Artist string }

resource, err := voice.CreateAudioResource("music.mp3", voice.CreateAudioResourceOptions{
	Metadata: song{"A good song", "Somebody"},
})
if err != nil {
	return
}
player.Play(resource)

if now := player.State().Resource; now != nil {
	log.Println(now.Metadata.(song).Title, "for", now.PlaybackDuration())
}
```

## Quality

What has to be converted gets 128,000 bits per second. For speech, much less is enough:

```go
resource, err := voice.CreateAudioResource("speech.wav", voice.CreateAudioResourceOptions{Bitrate: 48000})
```

## Your own sound

If your program makes the sound itself, pass the raw numbers as `voice.StreamType.Raw`: 48,000 times per second one for the left and one for the right, with 16 bits each.

```go
resource, err := voice.CreateAudioResource(reader, voice.CreateAudioResourceOptions{
	InputType: voice.StreamType.Raw,
})
```

---

Next: [Recording](Recording)
