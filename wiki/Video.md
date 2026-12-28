Unlike in Discord, bots can show videos in Fluxer: as a screen share or as a camera. The bot needs the permission `Stream` and has to be in a [voice channel](Voice-and-Video).

## Showing a video

```go
err := connection.PlayVideoFile(ctx, "movie.mp4", 30, voice.VideoOptions{Screen: true})
if err != nil {
	log.Print(err)
}
```

`30` is the number of pictures per second. With `Screen: true` it is a screen share, without it a camera. Both can run at the same time.

`PlayVideoFile` returns when the video is over. So start it in the background if the bot should do something else meanwhile. To stop it, end its `ctx`:

```go
playing, stop := context.WithCancel(ctx)

go func() {
	if err := connection.PlayVideoFile(playing, "movie.mp4", 30, voice.VideoOptions{Screen: true}); err != nil {
		log.Print(err)
	}
}()

time.Sleep(time.Minute)
stop() // enough
```

It works with every file [ffmpeg](https://ffmpeg.org) knows, and with addresses on the web.

> [!CAUTION]
> **Only use addresses and paths you trust.** ffmpeg opens whatever they name, so never take them from a message.

## Size

The video and its sound are converted while they play, up to 1280×720. For more, set the size. It keeps its shape and is never enlarged:

```go
connection.PlayVideoFile(ctx, "movie.mp4", 30, voice.VideoOptions{
	Screen: true,
	Width:  1920,
	Height: 1080,
})
```

A larger picture needs more computing power and a faster connection.

## Preparing a video

If you show a video often, convert it once beforehand. Then the bot only has to send it. Picture and sound become separate files:

```sh
ffmpeg -i movie.mp4 -an -r 30 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -bf 0 -g 60 -f h264 movie.h264
ffmpeg -i movie.mp4 -vn -c:a libopus movie.ogg
```

```go
audio, err := os.Open("movie.ogg")
if err != nil {
	return
}
defer audio.Close()

connection.PlayVideoFile(ctx, "movie.h264", 30, voice.VideoOptions{
	Screen: true,
	Width:  1280,
	Height: 720,
	Audio:  audio,
})
```

> [!NOTE]
> For `.h264` and `.h265`, the number of pictures per second has to be the same as in the file. Otherwise the video runs too fast or too slowly.

These formats can be sent without converting:

| Format | File | ffmpeg instead of `-c:v libx264 …` |
| ------ | ---- | ------ |
| **H.264**, if in doubt use this | `.h264` | see above |
| VP8 | `.ivf` | `-c:v libvpx -g 60 -f ivf` |
| VP9 | `.ivf` | `-c:v libvpx-vp9 -lag-in-frames 0 -g 60 -f ivf` |
| AV1, smallest files | `.ivf` | `-c:v libaom-av1 -usage realtime -cpu-used 8 -lag-in-frames 0 -g 60 -f ivf` |
| H.265 | `.h265` | `-c:v libx265 -x265-params keyint=60:bframes=0 -f hevc` |

Whether viewers can play AV1 or H.265 depends on their device.

## Several videos in a row

Play them one after another. If the next one begins within a second, viewers see no gap:

```go
for _, file := range []string{"one.mp4", "two.mp4"} {
	if err := connection.PlayVideoFile(ctx, file, 30, voice.VideoOptions{Screen: true}); err != nil {
		log.Print(err)
		return
	}
}
```

## Your own pictures

For a real camera or something your program draws, `connection.PlayVideo(ctx, source, options)` takes anything with these two functions:

```go
type camera interface {
	Codec() voice.Codec                          // for example voice.H264
	NextPicture() ([]byte, time.Duration, error) // the encoded picture, and how long it is shown
}
```

If your source also has a function `KeyFrame()`, fluxergo calls it when somebody starts to watch and needs a complete picture.

## Watching others

```go
stream := connection.Receiver.SubscribeVideo(userID, voice.VideoReceiveStreamOptions{Screen: true})
for picture := range stream.Pictures() {
	log.Println(picture.Codec, len(picture.Data), "bytes")
}
```

Without `Screen: true`, you get the camera. The pictures are still encoded, so to see them you need a decoder such as ffmpeg.

---

Next: [Calls](Calls)
