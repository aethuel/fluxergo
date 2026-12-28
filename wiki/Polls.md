A poll is part of a message: a question with up to 10 answers.

## Creating a poll

```go
channel.Send(ctx, fluxer.MessageOptions{Poll: &fluxer.PollData{
	Question: fluxer.PollQuestionMedia{Text: "Pizza?"},
	Answers: []fluxer.PollAnswerData{
		{Text: "yes", Emoji: "🍕"},
		{Text: "no"},
	},
	Duration: 24, // hours
}})
```

It runs for 24 hours if you say nothing, and for 768 hours (32 days) at most. Two more settings:

```go
poll := &fluxer.PollData{
	Question:         fluxer.PollQuestionMedia{Text: "Which toppings?"},
	Answers:          []fluxer.PollAnswerData{{Text: "cheese"}, {Text: "mushrooms"}},
	AllowMultiselect: true, // several answers
	Anonymous:        true, // members do not see who chose what
}
channel.Send(ctx, fluxer.MessageOptions{Poll: poll})
```

## Following the votes

```go
client.On(fluxer.Events.MessagePollVoteAdd, func(answer *fluxer.PollAnswer, userID fluxer.Snowflake) {
	log.Println(userID, "chose", answer.Text)
})
```

If somebody takes back their vote, you get `MessagePollVoteRemove`. In anonymous polls, `userID` is empty. If the bot does not know the message, `answer.Partial()` is true and only `answer.ID` is there.

## Reading the result

```go
poll, err := message.Poll.Fetch(ctx)
if err != nil {
	return
}
for _, answer := range poll.Answers {
	log.Println(answer.Text, "has", answer.VoteCount, "votes")
}
if poll.ResultsFinalized {
	log.Println("it is over, all votes are counted")
}
```

For polls the bot has seen, it counts along. `message.Poll.Answers` is then right without a request.

Who has voted for an answer:

```go
for _, answer := range message.Poll.Answers {
	voters, err := answer.Voters.Fetch(ctx) // up to 100, with All(ctx) everybody in a loop
	if err != nil {
		return
	}
	for _, voter := range voters {
		log.Println(voter.DisplayName(), "chose", answer.Text)
	}
}
```

## Ending a poll early

```go
message.Poll.End(ctx)
```

This only works with the bot's own polls.

> [!IMPORTANT]
> **Bots are not allowed to vote.** Fluxer refuses it with the error `BOTS_CANNOT_VOTE`.

**In Fluxer's documentation:** [polls](https://docs.fluxer.com/http-api/polls/).

---

Next: [Webhooks](Webhooks)
