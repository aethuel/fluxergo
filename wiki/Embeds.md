Embeds are the boxes with a coloured edge that you know from many bots. They can have a title, fields, pictures and a footer.

## A first embed

Build it step by step, then send it:

```go
embed := fluxer.NewEmbedBuilder().
	SetTitle("Hello!").
	SetDescription("This is my first embed.").
	SetColor(0x5865F2)

channel.Send(ctx, fluxer.MessageOptions{Embeds: []*fluxer.EmbedBuilder{embed}})
```

`Embeds` is a list, so one message can have up to 10 of them.

## Everything an embed can have

```go
embed := fluxer.NewEmbedBuilder().
	SetColor("#5865F2").
	SetTitle("Some title").
	SetURL("https://example.com/").
	SetAuthor(fluxer.EmbedAuthor{Name: "Some name", IconURL: "https://example.com/icon.png", URL: "https://example.com"}).
	SetDescription("Some description here").
	SetThumbnail("https://example.com/small.png").
	AddFields(
		fluxer.EmbedField{Name: "Regular field", Value: "Some value here"},
		fluxer.EmbedField{Name: "Inline field", Value: "Some value here", Inline: true},
		fluxer.EmbedField{Name: "Inline field", Value: "Some value here", Inline: true},
	).
	SetImage("https://example.com/large.png").
	SetTimestamp().
	SetFooter(fluxer.EmbedFooter{Text: "Some footer text here", IconURL: "https://example.com/icon.png"})

channel.Send(ctx, fluxer.MessageOptions{Embeds: []*fluxer.EmbedBuilder{embed}})
```

You can leave out any of it. `Inline: true` puts fields next to each other instead of below.

### Empty fields

Fluxer puts up to three inline fields into one row. To leave a gap in a row, add a field that only has the invisible character `\u200b`, as in discord.js:

```go
embed := fluxer.NewEmbedBuilder().
	SetTitle("Results").
	AddFields(
		fluxer.EmbedField{Name: "First", Value: "Some value here", Inline: true},
		fluxer.EmbedField{Name: "\u200b", Value: "\u200b", Inline: true}, // stays empty
		fluxer.EmbedField{Name: "Third", Value: "Some value here", Inline: true},
	)
```

```text
First              Third
Some value here    Some value here
```

Without `Inline`, it becomes an empty line between two fields:

```go
embed := fluxer.NewEmbedBuilder().AddFields(
	fluxer.EmbedField{Name: "Above", Value: "Some value here"},
	fluxer.EmbedField{Name: "\u200b", Value: "\u200b"},
	fluxer.EmbedField{Name: "Below", Value: "Some value here"},
)
```

> [!NOTE]
> Write `"\u200b"` in double quotes. In backquotes, Go would not turn it into the character. If only the name or only the value should be empty, use it just there.

### Colours

For the colour, all of these work: `0x5865F2`, `"#5865F2"`, `fluxer.Colors.Blue`, `"Random"`, or red, green and blue as `[3]int{88, 101, 242}`.

## Showing your own picture

A picture from your computer has to be attached to the message. In the embed, name it with `attachment://` in front:

```go
file := fluxer.NewAttachmentBuilder("pictures/cat.png")

embed := fluxer.NewEmbedBuilder().
	SetTitle("Cat of the day").
	SetImage("attachment://cat.png")

channel.Send(ctx, fluxer.MessageOptions{
	Embeds: []*fluxer.EmbedBuilder{embed},
	Files:  []*fluxer.AttachmentBuilder{file},
})
```

This works for `SetImage` and `SetThumbnail`. Without the folder: the name is only `cat.png`. It may only contain letters, digits and `. _ -`, and Fluxer turns spaces into `_`.

## Changing an embed

A received embed cannot be changed itself. Start with a copy of it and edit the message:

```go
if len(message.Embeds) > 0 {
	embed := fluxer.NewEmbedBuilder(message.Embeds[0]).
		SetTitle("New title").
		SetDescription("New description")

	message.Edit(ctx, fluxer.MessageOptions{Embeds: []*fluxer.EmbedBuilder{embed}})
}
```

An empty value removes something again, for example `embed.SetTitle("")`. `SetFields` replaces all fields, and `SpliceFields` some of them.

To hide the link previews that Fluxer adds to a message:

```go
message.SuppressEmbeds(ctx, true)
```

## Limits

| Part | At most |
| ---- | ------- |
| Embeds in a message | 10 |
| Title | 256 characters |
| Description | 4,096 characters |
| Fields | 25 |
| Name of a field | 256 characters |
| Value of a field | 1,024 characters |
| Footer | 2,048 characters |
| Name of the author | 256 characters |

If something is too long, `Send` returns an error that names the field, see [Errors](Errors#finding-out-what-was-wrong).

**In Fluxer's documentation:** [rich embeds](https://docs.fluxer.com/http-api/messages/#rich-embed-input-objects).

---

Next: [Files](Files)
