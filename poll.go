package fluxer

import (
	"context"
	"iter"
	"slices"
	"strconv"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// PollData describes a new poll.
type PollData struct {
	Question         PollQuestionMedia
	Answers          []PollAnswerData
	Duration         int // hours, without it a day
	AllowMultiselect bool

	LayoutType int // there is only one so far

	Anonymous         bool // nobody sees who voted for what
	ResultsVisibility int  // rest.PollResultsVisibility
}

// PollQuestionMedia is the question.
type PollQuestionMedia struct {
	Text string `json:"text"`
}

// PollAnswerData is a possible answer.
type PollAnswerData struct {
	Text  string
	Emoji string // optional: "👍", or what one of a guild looks like in a message
}

type pollBody struct {
	Question         PollQuestionMedia `json:"question"`
	Answers          []answerBody      `json:"answers"`
	Duration         int               `json:"duration,omitzero"`
	AllowMultiselect bool              `json:"allow_multiselect,omitzero"`
	Anonymous        bool              `json:"anonymous_voting,omitzero"`
	Visibility       int               `json:"results_visibility,omitzero"`
	LayoutType       int               `json:"layout_type,omitzero"`
}

type answerBody struct {
	Media struct {
		Text  string `json:"text"`
		Emoji *Emoji `json:"emoji,omitzero"`
	} `json:"poll_media"`
}

func (p *PollData) body(c *Client) *pollBody {
	if p == nil {
		return nil
	}
	b := &pollBody{Question: p.Question, Answers: make([]answerBody, len(p.Answers)), Duration: p.Duration, AllowMultiselect: p.AllowMultiselect, Anonymous: p.Anonymous, Visibility: p.ResultsVisibility, LayoutType: p.LayoutType}
	for i, a := range p.Answers {
		b.Answers[i].Media.Text = a.Text
		b.Answers[i].Media.Emoji = c.emoji(a.Emoji)
	}
	return b
}

// Poll is a poll in a message.
type Poll struct {
	Question         PollQuestionMedia
	Answers          Collection[*PollAnswer]
	ExpiresAt        time.Time
	AllowMultiselect bool
	LayoutType       int
	ResultsFinalized bool // it is over and all votes are counted

	Anonymous          bool // nobody sees who voted for what
	ModeratorsSeeVotes bool
	ResultsVisibility  rest.PollResultsVisibility
	TotalVotes         int

	Message *Message
}

// PollAnswer is one of the answers.
type PollAnswer struct {
	ID        int
	Text      string
	Emoji     *Emoji // nil without one
	VoteCount int
	Me        bool // the own account voted for it
	Voters    PollAnswerVoterManager
	Poll      *Poll

	partial bool
	seen    []*User // who voted while the bot was watching
}

func (a *PollAnswer) key() Snowflake { return Snowflake(strconv.Itoa(a.ID)) }

// Partial reports whether only the ID is known, because the client has not seen the message.
func (a *PollAnswer) Partial() bool { return a.partial }

func newPoll(m *Message, d *rest.MessagePollResponse) *Poll {
	p := &Poll{Question: PollQuestionMedia{d.Question.Text}, ExpiresAt: d.Expiry, AllowMultiselect: d.AllowMultiselect, LayoutType: d.LayoutType,
		Anonymous: d.AnonymousVoting, ModeratorsSeeVotes: d.ModeratorsSeeVotes, ResultsVisibility: d.ResultsVisibility, Message: m}
	for _, a := range d.Answers {
		x := &PollAnswer{ID: a.AnswerID, Text: a.PollMedia.Text, Poll: p}
		if e := a.PollMedia.Emoji; e != nil {
			x.Emoji = &Emoji{ID: e.ID, Name: e.Name, Animated: e.Animated, client: m.client}
		}
		x.seen = m.voters[a.AnswerID]
		x.Voters = PollAnswerVoterManager{Cache[*User]{votersOfAnswer{x}}, x}
		p.Answers = append(p.Answers, x)
	}
	if r := d.Results; r != nil {
		p.ResultsFinalized, p.TotalVotes = r.IsFinalized, r.TotalVotes
		for _, n := range r.AnswerCounts {
			if x := p.answer(n.ID); x != nil {
				x.VoteCount, x.Me = n.Count, n.MeVoted || slices.Contains(r.MeAnswerIDs, n.ID)
			}
		}
	}
	return p
}

func (p *Poll) answer(id int) *PollAnswer {
	return p.Answers.Find(func(a *PollAnswer) bool { return a.ID == id })
}

// answer returns the answer somebody voted for, even if the client does not know the message.
func (m *Message) answer(id int) *PollAnswer {
	p := m.Poll
	if p == nil {
		p = &Poll{Message: m}
	}
	if a := p.answer(id); a != nil {
		return a
	}
	a := &PollAnswer{ID: id, Poll: p, partial: true}
	a.Voters = PollAnswerVoterManager{Cache[*User]{votersOfAnswer{a}}, a}
	return a
}

// Channel is the channel of the poll.
func (p *Poll) Channel() *Channel { return p.Message.Channel() }

// Fetch asks the server for the current state.
func (p *Poll) Fetch(ctx context.Context) (*Poll, error) {
	m, err := p.Message.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return m.Poll, nil
}

// End ends the poll early. It returns the message.
func (p *Poll) End(ctx context.Context) (*Message, error) {
	return p.Channel().Messages.EndPoll(ctx, p.Message.ID)
}

// PollAnswerVoterManager is answer.Voters.
type PollAnswerVoterManager struct {
	// Cache is who voted while the bot was watching. Fetch and All know everybody.
	Cache  Cache[*User]
	answer *PollAnswer
}

type votersOfAnswer struct{ a *PollAnswer }

func (v votersOfAnswer) get(id Snowflake) *User { return Collection[*User](v.a.seen).Get(id) }
func (v votersOfAnswer) values() []*User        { return slices.Clone(v.a.seen) }
func (v votersOfAnswer) size() int              { return len(v.a.seen) }

// Fetch fetches who chose the answer, up to 100 at once.
func (v PollAnswerVoterManager) Fetch(ctx context.Context, options ...FetchReactionUsersOptions) (Collection[*User], error) {
	o := first(options)
	if o.Limit == 0 {
		o.Limit = messagePage
	}
	if v.answer == nil {
		return nil, errNoClient
	}
	m := v.answer.Poll.Message
	return m.Channel().Messages.FetchPollAnswerVoters(ctx, FetchPollAnswerVotersOptions{m.ID, v.answer.ID, o.After, o.Limit})
}

// All goes through everybody who chose the answer, however many there are. It ends after the first error.
func (v PollAnswerVoterManager) All(ctx context.Context) iter.Seq2[*User, error] {
	return pages(func(after Snowflake) ([]*User, Snowflake, error) {
		list, err := v.Fetch(ctx, FetchReactionUsersOptions{After: after})
		if err != nil || len(list) < messagePage {
			return list, "", err
		}
		return list, list.Last().ID, nil
	})
}
