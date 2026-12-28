People can sign in to your website or program with their Fluxer account. They never tell you their password: Fluxer asks them, and you get to know who they are. This is called OAuth2.

The package `auth` does this. It only needs `rest` and nothing of the bot.

## Before you start

In Fluxer, open Settings → Applications and create an application. Enter the address people come back to afterwards, for example `https://example.org/callback`. On the same page you find the client ID and the client secret.

> [!CAUTION]
> **The client secret is like a password.** It belongs on your server, never into a website or an app that others can open.

## How it works

1. Somebody clicks on "Sign in". Your website sends them to Fluxer.
2. Fluxer asks whether they agree, and sends them back with a code.
3. Your website exchanges the code for a token and asks who it is.

First describe your application:

```go
login := &auth.OAuth{
	Instance:     "https://chat.example.org", // leave it out for the official instance
	ClientID:     id,
	ClientSecret: os.Getenv("CLIENT_SECRET"),
	RedirectURL:  "https://example.org/callback",
}
```

`Begin` gives you the address to send people to, and `Finish` checks what comes back. Both take care of the parts that are easy to get wrong (the secret `state` and PKCE).

## A complete website

```go
login := &auth.OAuth{
	Instance:     "https://chat.example.org",
	ClientID:     id,
	ClientSecret: os.Getenv("CLIENT_SECRET"),
	RedirectURL:  "https://example.org/callback",
}

var waiting sync.Map // better: a store that forgets old entries

http.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
	l, err := login.Begin(r.Context(), "identify")
	if err != nil {
		http.Error(w, "Fluxer cannot be reached", http.StatusBadGateway)
		return
	}
	waiting.Store(l.State, l)
	http.SetCookie(w, &http.Cookie{Name: "login", Value: l.State, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, l.URL, http.StatusFound)
})

http.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("login")
	if err != nil {
		http.Error(w, "Please start again", http.StatusBadRequest)
		return
	}
	l, ok := waiting.LoadAndDelete(cookie.Value)
	if !ok {
		http.Error(w, "Please start again", http.StatusBadRequest)
		return
	}
	token, err := login.Finish(r.Context(), l.(*auth.OAuthLogin), r.URL.Query())
	if err != nil { // they declined, or something is fishy
		http.Error(w, "That did not work", http.StatusForbidden)
		return
	}
	user, err := login.FetchUser(r.Context(), token.AccessToken)
	if err != nil {
		http.Error(w, "That did not work", http.StatusBadGateway)
		return
	}
	fmt.Fprintf(w, "Hello %s", user.Username)
})

http.ListenAndServe("127.0.0.1:8000", nil)
```

> [!WARNING]
> **Keep the cookie.** It makes sure that the person who comes back is the one who has started.

To recognise people again, store `user.ID`. Names can change.

## What you get to know

You ask for it in `Begin`, and people see it before they agree:

| Scope | Meaning |
| ----- | ------- |
| `identify` | ID, name, avatar |
| `email` | the e-mail address too, in `user.Email` |
| `guilds` | which servers they are in |

With the token, you can ask for more of what they have agreed to:

```go
login := &auth.OAuth{ClientID: id}

guilds, err := login.REST(accessToken).ListGuilds(ctx, nil)
if err == nil {
	log.Println("on", len(guilds), "servers")
}
```

## Staying signed in

A token expires. `token.Expires` says when. Then get a new one and store it:

```go
login := &auth.OAuth{ClientID: id, ClientSecret: os.Getenv("CLIENT_SECRET")}

renewed, err := login.Refresh(ctx, "the refresh token")
if err != nil {
	return // they have to sign in again
}
log.Println("valid until", renewed.Expires)
```

When somebody signs out, `login.Revoke(ctx, refreshToken)` ends everything that belongs to it.

**In Fluxer's documentation:** [OAuth2](https://docs.fluxer.com/http-api/oauth2/).

---

Next: [User accounts](User-Accounts)
