For people who run their own instance: manage accounts, servers, reports and settings from Go.

## Installing

It is a **separate module** with its own license:

```sh
go get github.com/aethuel/fluxergo/admin
```

> [!IMPORTANT]
> **License:** `admin` is under AGPL-3.0-or-later, everything else in fluxergo is MIT. If you share a program that uses `admin`, or let others use it over a network, you generally have to offer them its source code. Bots without `admin` are not affected.

## The first request

You need an admin API key, or the session of an administrator with `rest.User(sessionToken)`:

```go
a := admin.New("https://chat.example.org", rest.Admin(apiKey))

for user, err := range a.AllUsers(ctx, "max") { // everybody who matches
	if err != nil {
		log.Fatal(err)
	}
	log.Println(user.ID, user.Username)
}
```

`a.AllGuilds(ctx, search)` does the same with servers. An empty search finds everything.

### Service accounts

Since version 2026.1231, whoever runs the instance can give a program a key of its own that is only allowed to do certain things. It begins with `fas_`. Fluxer only accepts it on a separate port for the admin API, which usually cannot be reached from other computers. So run your program on the same computer, and name that address yourself:

```go
a := &admin.Client{Client: rest.NewAt("http://127.0.0.1:9000", rest.Admin(apiKey))}
```

For this, the instance needs the settings `FLUXER_API_ADMIN_PORT` and `FLUXER_API_ADMIN_SERVICE_ACCOUNTS_FILE`. In a normal installation, both names begin with `FLUXER_NATIVE_API__` in addition. With `FLUXER_API_ADMIN_KEYS_ENABLED=false`, all other admin keys stop working, and you get the error `401` with them.

## Creating an account

The person chooses their password themselves, with a link you give them:

```go
a := admin.New("https://chat.example.org", rest.Admin(apiKey))

account, err := a.CreateAccount(ctx, "max", "")
if err != nil {
	log.Fatal(err)
}
log.Println("Choose a password here:", account.PasswordURL)
```

The last argument is the e-mail address, if there is one.

## Bots that last

A bot belongs to an account. If that account is deleted, its bots are deleted, too, and while it is locked they cannot connect. So for important bots, use an account that is not a person. This moves a bot there:

```go
a := admin.New("https://chat.example.org", rest.Admin(apiKey))

a.TransferApplication(ctx, id, userID)
```

## Everything else

There are 243 functions, with the names from Fluxer's documentation: `a.BanAdminUser`, `a.ListAdminReports`, `a.GetAdminInstanceConfig` and so on. Requests are filled in as described in [the full API](REST-API#filling-in-requests).

```go
a := admin.New("https://chat.example.org", rest.Admin(apiKey))

config, err := a.GetAdminInstanceConfig(ctx)
if fluxer.IsCode(err, "MISSING_ACL") {
	log.Fatal("the key is not allowed to do that")
}
log.Println(config)
```

A reason for the audit log works as everywhere: `rest.WithReason(ctx, "asked for it")`.

> [!NOTE]
> These functions can change with every update of Fluxer.

**In Fluxer's documentation:** [the admin API](https://docs.fluxer.com/admin-api/), and [running an instance](https://docs.fluxer.com/operator/).

---

Next: [Event reference](Event-Reference)
