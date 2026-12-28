Functions like `message.Reply` and `channel.Send` cover the common cases. **Everything else** is under `client.REST`: each of Fluxer's 491 operations as its own function, with all its types.

## Your first request

```go
stage, err := client.REST.CreateStageInstance(ctx, &rest.StageInstanceCreateRequest{
	ChannelID: channelID,
	Topic:     "Ask us anything",
})
if err != nil {
	log.Print(err)
	return
}
log.Println(stage.Topic)
```

In your editor, type `client.REST.` and keep going. The comment above every function says which route it uses and who may call it. The functions have the names from [Fluxer's documentation](https://docs.fluxer.com/http-api/), so you can look up an operation there and find it here.

## Filling in requests

In a request, some fields are required and others optional. You can tell by the type:

| Field | Meaning | How to write it |
| ----- | ------- | --------------- |
| `Name string` | required | `Name: "x"` |
| `Name *string` | optional | `Name: new("x")` |
| `Topic Nullable[string]` | optional, may be empty | `rest.Set("x")` or `rest.Null[string]()` |

What you leave out stays unchanged on the server.

## A reason for the audit log

```go
err := client.REST.DeleteChannel(rest.WithReason(ctx, "nobody uses it"), channelID, nil, nil)
```

## Without a client

To only send requests, you need no live connection. `rest` works on its own, for example in a script:

```go
api := rest.New("https://chat.example.org", rest.Bot(token))

me, err := api.GetCurrentUser(ctx)
if err != nil {
	log.Fatal(err)
}
log.Println("I am", me.Username)
```

Who sends the request is decided by the second argument:

```go
rest.New(instance, rest.Bot(token))
rest.New(instance, rest.Bearer(accessToken))        // on behalf of somebody who has agreed, see OAuth2
rest.New(instance, rest.User(sessionToken))         // a user account
rest.New(instance, rest.VoiceNode("key", "secret")) // your own voice server
rest.New(instance, rest.Anonymous())                // nobody
```

## Errors

They are the same as everywhere, see [Errors](Errors). Some carry more details in `Extra`:

```go
_, err := client.REST.GetChannel(ctx, channelID)

var apiErr *rest.Error
if errors.As(err, &apiErr) {
	log.Println(apiErr.Status, apiErr.Code, apiErr.Extra)
}
```

## Watching all requests

```go
client.REST.On(rest.Events.Response, func(request *rest.APIRequest, response *http.Response) {
	log.Println(request.Method, request.Path, response.Status)
})
```

## Public statistics

Some instances tell everybody how many users they have. No login is needed:

```go
public := rest.New("https://chat.example.org", rest.Anonymous())

now, err := public.UserCount(ctx)
if fluxer.IsNotFound(err) {
	log.Print("this instance does not tell")
	return
}
log.Println(now.Users, "users")

days, err := public.UserStats(ctx, rest.StatsPerDay, rest.UserStatsParams{Limit: 30})
```

**In Fluxer's documentation:** [the HTTP API](https://docs.fluxer.com/http-api/).

---

Next: [Sign in with Fluxer](Sign-in-with-Fluxer)
