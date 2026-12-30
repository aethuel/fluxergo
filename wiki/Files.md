A message can have up to 10 files: pictures, sounds, documents, anything.

## Sending a file

Create an attachment and put it into `Files`:

```go
file := fluxer.NewAttachmentBuilder("pictures/cat.png")

channel.Send(ctx, fluxer.MessageOptions{
	Content: "Look!",
	Files:   []*fluxer.AttachmentBuilder{file},
})
```

An address on the web works, too. The bot then downloads the file and sends it on:

```go
file := fluxer.NewAttachmentBuilder("https://example.com/cat.png")
```

> [!CAUTION]
> **Only use addresses and paths you trust.** The bot opens whatever they name, so never take them from a message.

If the file only exists in memory, pass its bytes and give it a name:

```go
file := fluxer.NewAttachmentBuilder([]byte("Hello"), fluxer.AttachmentData{Filename: "notes.txt"})
```

And if you have something to read from, such as a download that is still running, use `SetFileData`:

```go
file := fluxer.NewAttachmentBuilder("notes.txt").SetFileData(reader)
```

A file is opened when you send it, not loaded into memory, and closed afterwards. Large files are uploaded in advance, in parts. You do not have to do anything for that.

## Name, description, spoiler

```go
file := fluxer.NewAttachmentBuilder("IMG_1234.png").
	SetFilename("cat.png").
	SetTitle("Mimi").
	SetDescription("A sleeping cat").
	SetSpoiler(true)
```

`SetTitle` is shown instead of the file name. `SetDescription` is for people who cannot see the picture. With `SetSpoiler(true)` it stays hidden until somebody clicks on it.

To show a picture inside an embed, see [Embeds](Embeds#showing-your-own-picture).

## Receiving files

Received files are in `message.Attachments`. `client.Download` saves one:

```go
for _, attachment := range message.Attachments {
	log.Println(attachment.Name, attachment.Size, "bytes")

	out, err := os.Create(string(attachment.ID))
	if err != nil {
		return
	}
	client.Download(ctx, attachment.URL, out)
	out.Close()
}
```

`Download` also works on instances where only signed-in people can open files, and it renews addresses that have expired.

> [!CAUTION]
> **Do not use `attachment.Name` as a path without checking it.** Other people have chosen it, and it could lead out of your folder.

## Files of a message you edit

New files replace the old ones. To keep the old ones, pass them along:

```go
more := fluxer.NewAttachmentBuilder("pictures/dog.png")

message.Edit(ctx, fluxer.MessageOptions{
	Files:       []*fluxer.AttachmentBuilder{more},
	Attachments: message.Attachments,
})
```

This removes all files:

```go
message.RemoveAttachments(ctx)
```

If the message has nothing else, you get the error `CANNOT_SEND_EMPTY_MESSAGE`. Delete the message instead.

Since version 2026.1230, Fluxer deletes files at once when you replace or remove them. If you still need one, download it first.

## How large can a file be?

That is up to the instance. On a self-hosted one, a bot can send up to 50 MB by default, on the official one 25 MB. If a file is too large, you get the error `FILE_SIZE_TOO_LARGE`:

```go
_, err := channel.Send(ctx, fluxer.MessageOptions{Files: []*fluxer.AttachmentBuilder{fluxer.NewAttachmentBuilder("movie.mp4")}})
if fluxer.IsCode(err, rest.CodeFileSizeTooLarge) {
	channel.Send(ctx, "Sorry, this file is too large.")
}
```

**In Fluxer's documentation:** [uploads](https://docs.fluxer.com/topics/uploads/) and [attachments](https://docs.fluxer.com/http-api/messages/#message-attachment-object).

---

Next: [Reactions](Reactions)
