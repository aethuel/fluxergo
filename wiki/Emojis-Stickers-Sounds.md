Every server can have its own emojis, stickers and sounds. The bot needs the permission `CreateExpressions` to add some, and `ManageExpressions` to change those of others.

## Emojis

Create one from a file or an address and use it in a message:

```go
emoji, err := guild.Emojis.Create(ctx, fluxer.GuildEmojiCreateOptions{
	Name:       "party",
	Attachment: "party.png",
})
if err != nil {
	log.Print(err)
	return
}
message.Reply(ctx, "New: "+emoji.String())
```

By default, the picture can be up to 512 KB. Fluxer takes PNG, JPEG, WebP, GIF and some more, also moving ones.

Find, rename and delete one:

```go
party := guild.Emojis.Cache.Find(func(emoji *fluxer.GuildEmoji) bool { return emoji.Name == "party" })
if party != nil {
	party.SetName(ctx, "celebrate")
	party.Delete(ctx, "nobody uses it")
}
```

If you only have the ID and do not know the server, this looks through all servers of the bot:

```go
emoji := fluxer.ResolveGuildEmoji(client, id)
```

The address of the picture. It moves if the emoji does:

```go
if emoji := fluxer.ResolveGuildEmoji(client, id); emoji != nil {
	log.Println(emoji.ImageURL())
	log.Println(emoji.ImageURL(fluxer.ImageURLOptions{Extension: "png"})) // always still
}
```

## Stickers

They work the same way:

```go
sticker, err := guild.Stickers.Create(ctx, fluxer.GuildStickerCreateOptions{
	Name: "Hello",
	File: "hello.png",
})
if err != nil {
	return
}
channel.Send(ctx, fluxer.MessageOptions{Stickers: []fluxer.Snowflake{sticker.ID}})
```

## Copying from another server

If the other server allows it (features `CLONE_EMOJI_ENABLED` and `CLONE_STICKER_ENABLED`), you do not have to upload anything:

```go
guild.Emojis.Clone(ctx, id)
guild.Stickers.Clone(ctx, id)
```

## The soundboard

The soundboard has short sounds for voice channels. A sound can be up to 5.2 seconds and 512 KB, as MP3 or OGG:

```go
sound, err := guild.SoundboardSounds.Create(ctx, fluxer.GuildSoundboardSoundCreateOptions{
	Name:      "quack",
	File:      "quack.mp3",
	EmojiName: "🦆",
})
if errors.Is(err, fluxer.ErrNoSoundboard) {
	log.Print("this instance has no soundboard")
	return
}
```

### Playing a sound

The bot has to be in the voice channel, and it must **not be deaf**. Bots are deaf by default, so turn that off when you [join](Voice-and-Video):

```go
_, err := voice.JoinVoiceChannel(ctx, client, voice.JoinVoiceChannelOptions{
	ChannelID: channel.ID,
	GuildID:   guild.ID,
	SelfDeaf:  new(false), // otherwise: MISSING_PERMISSIONS
})
if err != nil {
	return
}

sounds, err := client.FetchDefaultSoundboardSounds(ctx) // "Quack", "Ta-da" and others, on every server
if err != nil {
	return
}
quack := sounds.Find(func(sound *fluxer.SoundboardSound) bool { return sound.Name == "Quack" })
if quack != nil {
	channel.SendSoundboardSound(ctx, quack)
}
```

The server's own sounds are in `guild.SoundboardSounds.FetchAll(ctx)`. The bot needs the permissions `Speak` and `UseSoundboard`, and it can play one sound every 1.75 seconds.

If somebody else plays a sound in this channel, you get an event:

```go
client.On(fluxer.Events.VoiceChannelEffectSend, func(effect *fluxer.VoiceChannelEffect) {
	log.Println(effect.UserID, "has played", effect.SoundID)
})
```

> [!NOTE]
> At the end of 2026, the soundboard was still off on fluxer.com. On your own instance, it depends on the setting `soundboard_enabled`. Everybody in the channel hears the sounds then, but Fluxer's app only shows people a button for it together with the [new voice server](Voice-and-Video#fluxers-new-voice-server).

## Events

| Event | When |
| ----- | ---- |
| `GuildEmojiCreate`, `GuildEmojiUpdate`, `GuildEmojiDelete` | an emoji was created, changed, deleted |
| `GuildStickerCreate`, `GuildStickerUpdate`, `GuildStickerDelete` | the same with stickers |
| `GuildSoundboardSoundCreate`, `GuildSoundboardSoundUpdate`, `GuildSoundboardSoundDelete` | the same with sounds |
| `VoiceChannelEffectSend` | somebody has played a sound in the voice channel the bot is in |

```go
client.On(fluxer.Events.GuildEmojiCreate, func(emoji *fluxer.GuildEmoji) {
	log.Println("a new emoji:", emoji.Name)
})
```

**Who** it was is in the [audit log](Audit-Log).

**In Fluxer's documentation:** [emojis](https://docs.fluxer.com/http-api/guild-emojis/), [stickers](https://docs.fluxer.com/http-api/guild-stickers/) and [the soundboard](https://docs.fluxer.com/http-api/soundboard/).

---

Next: [Voice connections](Voice-and-Video)
