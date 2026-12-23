## Sending

```go
// question, duration in hours, answers
poll := fluxer.NewPoll("Pizza?", 24, "yes", "no")
poll.AllowMultiselect = true // allow several answers
poll.Anonymous = true        // nobody sees who chose what

m, err := ch.SendMessage(ctx, fluxer.MessageSend{Poll: poll})
m.EndPoll(ctx) // end early
```

## Receiving

The poll is part of the message, votes are separate events:

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	if m.Poll != nil {
		log.Println("Poll:", m.Poll.Question.Text)
	}
})

client.On(fluxer.Events.MessagePollVoteAdd, func(v *fluxer.PollVote) {
	log.Println(v.UserID, "chose answer", v.AnswerID)
})
```

There is also `MessagePollVoteRemove`. Answer IDs start at 1. For anonymous polls the server does not reveal the voter.

## Reading the result

```go
msg, err := client.Message(ctx, channelID, messageID)
if err == nil && msg.Poll != nil && msg.Poll.Results != nil {
	for _, a := range msg.Poll.Results.AnswerCounts {
		log.Println("Answer", a.ID, "has", a.Count, "votes")
	}
}
```

Answers without votes are missing from the list. **Bots are not allowed to vote.**

---

Next: [Voice](Voice-and-Video)
