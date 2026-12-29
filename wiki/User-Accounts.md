fluxergo can also sign in with a normal account instead of a bot: for your own app, a command-line client or a bridge to another chat.

> [!CAUTION]
> **Check the rules of the instance first.** Automating a user account can get it banned. On your own instance, you decide yourself.

## Signing in with the browser

This is the best way. The person signs in on Fluxer's own page, with whatever they use there: password, **passkey**, authenticator app. Your app never sees the password.

```go
where := auth.Options{Instance: "https://chat.example.org"}

session, err := auth.SignInWithBrowser(ctx, func(login *auth.BrowserLogin) {
	fmt.Println("Open", login.URL, "and enter", login.Code)
}, where)
if err != nil {
	log.Fatal(err)
}

app := fluxer.NewClient(fluxer.ClientOptions{Instance: where.Instance, UserAccount: true})
app.Login(ctx, session)
```

> [!CAUTION]
> **The code is only for the person in front of the screen.** Whoever enters it signs your app in to their account.

From here on, everything from the other pages works the same: events, messages, channels, servers.

## Signing in with a password

This suits a command-line client:

```go
session, err := auth.SignIn(ctx, auth.Credentials{
	Login:    "max@example.org", // or the username
	Password: os.Getenv("PASSWORD"),
	Code: func(ctx context.Context) (string, error) { // only asked if the account has a second factor
		fmt.Print("Code from your authenticator app, or a backup code: ")
		var code string
		_, err := fmt.Scanln(&code)
		return code, err
	},
}, auth.Options{Instance: "https://chat.example.org"})
if errors.Is(err, auth.ErrBrowserNeeded) {
	log.Print("this account needs a passkey")
}
```

If the instance wants a captcha, `SignIn` solves it by itself. Fluxer's captcha is no picture puzzle but a sum for the computer, usually done in less than a second. This applies to every request, for example when you open a group conversation. How to turn it off is on the page about [client options](Client-Options#captchas).

If nobody is there to type the code, for example on a server, your program can work it out itself. The secret is the text Fluxer shows next to the QR code when you set up the authenticator app:

```go
who := auth.Credentials{
	Login:    "max",
	Password: os.Getenv("PASSWORD"),
	Code:     auth.TOTP(os.Getenv("TOTP_SECRET")),
}
```

Each code works only once. If the program signs in again right away, it waits for the next code, up to 30 seconds.

> [!WARNING]
> The second factor then protects less, because the program has both. Better do that only with an account made for it.

After several wrong attempts, Fluxer locks the account for a while. The error tells you for how long:

```go
session, err := auth.SignIn(ctx, auth.Credentials{Login: "max", Password: os.Getenv("PASSWORD")})
if limit, ok := errors.AsType[*rest.RateLimitError](err); ok {
	log.Println("try again in", limit.RetryAfter)
}
```

What works with which account:

| The account has | `SignIn` | `SignInWithBrowser` |
| --------------- | -------- | ------------------- |
| only a password | yes | yes |
| an authenticator app | yes, asks for the code | yes |
| only passkeys as the second factor | with a backup code | yes |
| no password, only a passkey | no | yes |

A passkey belongs to the address of the website it was made for, so only a browser can use it.

## Keeping the session

Store `session` like a password and use it again next time, instead of signing in anew. The server counts every sign-in and locks an account for some minutes if there are too many.

This ends it:

```go
auth.SignOut(ctx, sessionToken, auth.Options{Instance: "https://chat.example.org"})
```

If people should sign in to **your website**, use [Sign in with Fluxer](Sign-in-with-Fluxer) instead. Never ask for somebody's Fluxer password there.

## What an app needs at the start

Fluxer tells a user account everything at once when it signs in, so your app can show it without asking:

```go
client.On(fluxer.Events.AccountReady, func(account *fluxer.AccountState) {
	log.Println(len(account.Friends), "friends and requests")
	for _, state := range account.ReadStates {
		if state.MentionCount > 0 {
			log.Println(state.MentionCount, "new mentions in", state.ID)
		}
	}
})
```

| In `account` | What it is | Events that change it |
| ------------ | ---------- | --------------------- |
| `Friends` | friends, requests, blocked users | `RelationshipAdd`, `RelationshipUpdate`, `RelationshipRemove` |
| `Presences` | which friends are online | `PresenceUpdate` |
| `ReadStates` | up to where you have read each channel | `MessageAck` |
| `Settings`, `GuildSettings` | language, theme, what is muted … | `UserSettingsUpdate`, `UserGuildSettingsUpdate` |
| `Notes` | your notes about others | `UserNoteUpdate` |
| `PinnedDMs`, `Sessions` | conversations at the top, where else you are online | `UserPinnedDMsUpdate`, `SessionsReplace` |

After a long break in the connection, it all comes once more.

## Friends

This accepts everybody who wants to be your friend:

```go
friends, err := client.Friends.FetchAll(ctx)
if err != nil {
	log.Fatal(err)
}
for _, friend := range friends {
	if friend.Type == fluxer.RelationshipType.IncomingRequest {
		client.Friends.Accept(ctx, friend.ID)
	}
}
```

`friend.Type` is `Friend`, `IncomingRequest`, `OutgoingRequest` or `Blocked`.

```go
client.Friends.AddByName(ctx, "max")
client.Friends.Block(ctx, userID)
client.Friends.Remove(ctx, userID) // also declines requests and unblocks
```

## Conversations

```go
dms, err := client.Channels.FetchDMs(ctx) // direct messages and groups
if err != nil {
	return
}
for _, dm := range dms {
	log.Println(dm.Name, dm.Recipient())
}

group, err := client.Channels.CreateGroup(ctx, id1, id2)
if err != nil {
	return
}
group.Send(ctx, "Hello you two!")
group.AddRecipient(ctx, userID)
```

Mark what you have read, and search in all conversations and servers:

```go
message.MarkRead(ctx)

for message, err := range client.SearchMessages(ctx, fluxer.GuildSearchMessagesOptions{Content: "invoice"}) {
	if err != nil {
		break
	}
	log.Println(message.Author.DisplayName(), message.Content)
}
```

For calls, there is [a page of its own](Calls).

## Servers, notes, your profile

```go
client.Guilds.Create(ctx, fluxer.GuildCreateOptions{Name: "My server"})
client.Guilds.Join(ctx, "invite-code")

client.Users.SetNote(ctx, userID, "likes tea")
note, err := client.Users.FetchNote(ctx, userID)

client.User().SetAvatar(ctx, "me.png")
```

`AccountReady`, `MessageAck`, `RelationshipAdd`, `CallCreate`, `UserSettingsUpdate` and [some more](Event-Reference) only arrive with a user account. Everything there is no function for is in [the full API](REST-API).

**In Fluxer's documentation:** [authentication](https://docs.fluxer.com/http-api/authentication/), [relationships](https://docs.fluxer.com/http-api/users/relationships/) and [user settings](https://docs.fluxer.com/http-api/users/settings/).

---

Next: [Admin API](Admin-API)
