Things go wrong: a permission is missing, somebody has deleted the message, the network is down. This page shows how to find out what has happened.

## Checking errors

Every function that asks the server returns an error. If it is not `nil`, it did not work:

```go
if _, err := message.Reply(ctx, "Pong!"); err != nil {
	log.Print(err)
}
```

> [!WARNING]
> **Look at every error**, at least by writing it to the log. Otherwise your bot simply does nothing, and you do not know why.

## Reacting to certain errors

For the most common ones, there are short questions:

```go
member, err := guild.Members.Fetch(ctx, userID)
switch {
case fluxer.IsNotFound(err):
	message.Reply(ctx, "This person is not here.")
	return
case fluxer.IsForbidden(err):
	message.Reply(ctx, "I am not allowed to do that.")
	return
case err != nil:
	log.Print(err)
	return
}
log.Println(member.DisplayName())
```

Fluxer gives every error a code. `IsCode` checks for certain ones. Type `rest.Code` in your editor to see all of them:

```go
_, err := channel.Messages.Fetch(ctx, messageID)
if fluxer.IsCode(err, rest.CodeUnknownMessage, rest.CodeUnknownChannel) {
	log.Println("it was deleted")
}
```

> [!NOTE]
> An ID that is missing or cannot be one is an error before anything is sent, for example `fluxer: remove_guild_member_role: user_id: "Peter" is no ID`. An ID consists only of digits. In no path may `.` or `..` stand alone between two slashes, because servers resolve them. Text from a chat you can check yourself first: `fluxer.Snowflake(text).Valid()`.

## Finding out what was wrong

`errors.As` gives you everything Fluxer has said:

```go
_, err := channel.Send(ctx, "")

var apiErr *fluxer.APIError
if errors.As(err, &apiErr) {
	log.Println(apiErr.Status)  // 400
	log.Println(apiErr.Code)    // CANNOT_SEND_EMPTY_MESSAGE
	log.Println(apiErr.Message) // as a sentence
	for _, field := range apiErr.Fields {
		log.Println(field) // which value was wrong, and why
	}
}
```

## Common codes

| Code | Meaning |
| ---- | ------- |
| `MISSING_PERMISSIONS` | the bot is not allowed to, or its role is below that of the member |
| `UNKNOWN_CHANNEL`, `UNKNOWN_MESSAGE`, … | does not exist (any more), or the bot cannot see it |
| `INVALID_FORM_BODY` | a value is wrong, `apiErr.Fields` says which one |
| `FILE_SIZE_TOO_LARGE` | the file is too large |
| `SLOWMODE_RATE_LIMITED` | slow mode is on in this channel |
| `RATE_LIMITED` | too many requests. Usually fluxergo waits by itself, see [Running a bot](Running-a-Bot#rate-limits) |
| `UNAUTHORIZED` | the token is wrong |
| `CAPTCHA_REQUIRED` | the instance wants a captcha, and fluxergo did not solve it, see [Client Options](Client-Options#captchas) |

## When the instance is older than fluxergo

fluxer.com gets new features first, self-hosted instances some time later. fluxergo often already knows a feature that an instance does not have yet, or that its administrators have turned off. Everything else keeps working. Only the call for the new feature returns an error:

```go
_, err := guild.SoundboardSounds.FetchAll(ctx)
if errors.Is(err, fluxer.ErrNoSoundboard) {
	message.Reply(ctx, "This server has no soundboard yet.")
	return
}
```

You can also ask before, for example to leave a command out of your help:

```go
about, err := client.REST.GetWellKnownFluxer(ctx)
if err == nil && !about.Features.Soundboard {
	log.Println("no soundboard here")
}
```

If you use [`client.REST`](REST-API) directly, a function the instance does not know gives you `fluxer.IsNotFound(err)`. Events of new features simply never arrive.

> [!WARNING]
> An old instance ignores permissions it does not know. A role created with `UseSoundboard` is then created without it, and there is no error. The same goes for an instance whose soundboard is off: there, a role keeps `UseSoundboard` and `UseExternalSounds` as they were, whatever you send.

## Errors from the network

If Fluxer cannot be reached, `err` is no `APIError`. fluxergo repeats most requests by itself. It does **not** repeat what could then happen twice, such as sending a message. If you allow it to, Fluxer makes sure that a message only arrives once:

```go
client := fluxer.NewClient(fluxer.ClientOptions{EnforceNonce: true})
```

## A limit for waiting

If the server stands still for 30 seconds, the call ends with `rest.ErrTimeout`, also in the middle of a file. See `Timeout` in the [client options](Client-Options#requests).

A call can take a while, for example because of a rate limit. If you do not want to wait that long, say so:

```go
short, cancel := context.WithTimeout(ctx, 10*time.Second)
defer cancel()

if _, err := channel.Send(short, "Hello"); errors.Is(err, context.DeadlineExceeded) {
	log.Println("it took too long")
}
```

## Errors in the background

Some errors do not belong to any call. They arrive as an event:

```go
client.On(fluxer.Events.Error, func(err error) {
	log.Print(err)
})
```

`Events.Invalidated` means that the token does not work any more, for example because somebody has created a new one.

**In Fluxer's documentation:** [errors](https://docs.fluxer.com/http-api/errors/) with all codes.

---

Next: [Client options](Client-Options)
