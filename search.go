package fluxer

import (
	"context"
	"iter"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// GuildSearchMessagesOptions say which messages to look for. They have to fit everything that is set; of several values, one is
// enough.
type GuildSearchMessagesOptions struct {
	Content              string      // words that occur in the text
	AuthorIDs            []Snowflake // written by them
	AuthorTypes          []rest.MessageAuthorType
	ChannelIDs           []Snowflake
	Mentions             []Snowflake // mentions these users
	MentionEveryone      *bool
	Pinned               *bool
	Has                  []rest.MessageContentType // for example a picture
	EmbedTypes           []rest.MessageEmbedType
	EmbedProviders       []string // for example "YouTube"
	LinkHostnames        []string // links to these sites, for example "example.org"
	AttachmentFilenames  []string
	AttachmentExtensions []string  // for example "pdf"
	MinID                Snowflake // only newer ones, see SnowflakeAt for a point in time
	MaxID                Snowflake // only older ones
	IncludeNSFW          bool      // also in channels for adults
	SortBy               rest.MessageSortField
	SortOrder            rest.MessageSortOrder // without it the latest first
	Limit                int                   // at most this many at once, up to 25
	Offset               int                   // skips this many, a multiple of Limit

	// What only Fluxer has.
	ExactPhrases                []string // exactly these words in this order
	ExcludeAuthorIDs            []Snowflake
	ExcludeAuthorTypes          []rest.MessageAuthorType
	ExcludeChannelIDs           []Snowflake
	ExcludeMentions             []Snowflake
	ExcludeHas                  []rest.MessageContentType
	ExcludeEmbedTypes           []rest.MessageEmbedType
	ExcludeEmbedProviders       []string
	ExcludeLinkHostnames        []string
	ExcludeAttachmentFilenames  []string
	ExcludeAttachmentExtensions []string
	Scope                       rest.MessageSearchScope // where to look, only for user accounts: bots search one guild
}

// GuildSearchMessagesResult is one page of messages that were found.
type GuildSearchMessagesResult struct {
	Messages      Collection[*Message]
	TotalResults  int
	Threads       Collection[*Channel]      // the messages in threads are in these
	ThreadMembers Collection[*ThreadMember] // the memberships of the bot in them
}

const searchPage = 25 // the server gives no more at once

func (o GuildSearchMessagesOptions) request(guild, channel Snowflake) *rest.GlobalSearchMessagesRequest {
	r := &rest.GlobalSearchMessagesRequest{
		AuthorID: o.AuthorIDs, AuthorType: o.AuthorTypes, ChannelID: o.ChannelIDs, Mentions: o.Mentions, MentionEveryone: o.MentionEveryone, Pinned: o.Pinned, Has: o.Has,
		EmbedType: o.EmbedTypes, EmbedProvider: o.EmbedProviders, LinkHostname: o.LinkHostnames, AttachmentFilename: o.AttachmentFilenames, AttachmentExtension: o.AttachmentExtensions,
		ExactPhrases: o.ExactPhrases, ExcludeAuthorID: o.ExcludeAuthorIDs, ExcludeAuthorType: o.ExcludeAuthorTypes, ExcludeChannelID: o.ExcludeChannelIDs,
		ExcludeMentions: o.ExcludeMentions, ExcludeHas: o.ExcludeHas, ExcludeEmbedType: o.ExcludeEmbedTypes, ExcludeEmbedProvider: o.ExcludeEmbedProviders,
		ExcludeLinkHostname: o.ExcludeLinkHostnames, ExcludeAttachmentFilename: o.ExcludeAttachmentFilenames, ExcludeAttachmentExtension: o.ExcludeAttachmentExtensions,
	}
	if o.Content != "" {
		r.Content = &o.Content
	}
	if o.IncludeNSFW {
		r.IncludeNSFW = &o.IncludeNSFW
	}
	if o.MaxID != "" { // the server only counts whole seconds, so ask for one more and look again in fits
		r.MaxID = new(SnowflakeAt(o.MaxID.Time().Add(time.Second)))
	}
	if o.MinID != "" {
		r.MinID = new(SnowflakeAt(o.MinID.Time().Add(-time.Second)))
	}
	if o.Scope == "" {
		o.Scope = rest.MessageSearchScopeCurrent
	}
	if o.SortBy == "" {
		o.SortBy = rest.MessageSortFieldTimestamp
	}
	if o.SortOrder == "" {
		o.SortOrder = rest.MessageSortOrderDesc
	}
	r.Scope, r.SortBy, r.SortOrder = &o.Scope, &o.SortBy, &o.SortOrder
	if guild != "" {
		r.ContextGuildID = &guild
	} else if channel != "" {
		r.ContextChannelID = &channel
	}
	limit := o.Limit
	if limit <= 0 || limit > searchPage {
		limit = searchPage
	}
	r.HitsPerPage, r.Page = &limit, new(o.Offset/limit+1)
	return r
}

func (o GuildSearchMessagesOptions) fits(m *Message) bool {
	return (o.MaxID == "" || compareIDs(m.ID, o.MaxID) < 0) && (o.MinID == "" || compareIDs(m.ID, o.MinID) > 0)
}

type searchAnswer struct {
	Messages Collection[*Message]      `json:"messages"`
	Channels []*Channel                `json:"channels"`
	Threads  Collection[*Channel]      `json:"threads"`
	Members  Collection[*ThreadMember] `json:"members"`
	Cursor   []string                  `json:"cursor"`
	Total    int                       `json:"total"`
	Indexing bool                      `json:"indexing"`
}

func (a *searchAnswer) bind(c *Client) {
	for _, list := range [][]*Channel{a.Channels, a.Threads} {
		for _, ch := range list {
			ch.bind(c)
		}
	}
	for _, m := range a.Messages {
		m.bind(c)
	}
	for _, x := range a.Members {
		x.bind(c)
	}
}

// search asks for one page. The first search in a guild takes longer, because the server has to prepare it.
func (c *Client) search(ctx context.Context, r *rest.GlobalSearchMessagesRequest, guild Snowflake) (*searchAnswer, error) {
	for wait := 250 * time.Millisecond; ; wait = min(2*wait, 5*time.Second) {
		a, err := c.ask[searchAnswer](ctx, &rest.Request{Op: rest.Ops.SearchMessages, Body: r, Repeatable: true})
		if err != nil {
			return nil, err
		}
		if a.Indexing {
			if !pause(ctx, wait) {
				return nil, ctx.Err()
			}
			continue
		}
		places := map[Snowflake]Snowflake{}
		for _, list := range [][]*Channel{a.Channels, a.Threads} {
			for _, ch := range list {
				places[ch.ID] = ch.GuildID
			}
		}
		for _, m := range a.Messages {
			if guild != "" {
				m.in(guild)
			} else {
				m.in(places[m.ChannelID])
			}
		}
		return a, nil
	}
}

// SearchMessages fetches one page of the messages in the guild that fit. SearchAllMessages goes through all pages.
func (g *Guild) SearchMessages(ctx context.Context, options ...GuildSearchMessagesOptions) (*GuildSearchMessagesResult, error) {
	o := first(options)
	a, err := g.owner().search(ctx, o.request(g.ID, ""), g.ID)
	if err != nil {
		return nil, err
	}
	return &GuildSearchMessagesResult{a.Messages.Filter(o.fits), a.Total, a.Threads, a.Members}, nil
}

// SearchAllMessages goes through all messages in the guild that fit: for message, err := range guild.SearchAllMessages(ctx, …). It
// ends after the first error.
func (g *Guild) SearchAllMessages(ctx context.Context, options ...GuildSearchMessagesOptions) iter.Seq2[*Message, error] {
	return g.owner().searchAll(ctx, first(options), g.ID, "")
}

// Search goes through all messages in this channel that fit, see Guild.SearchAllMessages. It also works in direct messages.
func (m MessageManager) Search(ctx context.Context, options ...GuildSearchMessagesOptions) iter.Seq2[*Message, error] {
	o := first(options)
	o.ChannelIDs = []Snowflake{m.channel.id()}
	return m.channel.owner().searchAll(ctx, o, m.guildID(), m.channel.id())
}

// SearchMessages goes through all messages a user account can see and that fit, or those in Scope, see Guild.SearchAllMessages.
func (c *Client) SearchMessages(ctx context.Context, options ...GuildSearchMessagesOptions) iter.Seq2[*Message, error] {
	o := first(options)
	if o.Scope == "" {
		o.Scope = rest.MessageSearchScopeAll
	}
	return c.searchAll(ctx, o, "", "")
}

func (c *Client) searchAll(ctx context.Context, o GuildSearchMessagesOptions, guild, channel Snowflake) iter.Seq2[*Message, error] {
	return func(yield func(*Message, error) bool) {
		left := o.Limit
		o.Limit = 0
		r := o.request(guild, channel)
		seen := map[Snowflake]bool{} // new messages move the pages
		for {
			a, err := c.search(ctx, r, guild)
			if err != nil {
				yield(nil, err)
				return
			}
			for _, m := range a.Messages {
				if seen[m.ID] || !o.fits(m) {
					continue
				}
				seen[m.ID] = true
				if !yield(m, nil) {
					return
				}
				if left--; left == 0 {
					return
				}
			}
			if len(a.Messages) == 0 || a.Total > 0 && a.Total <= *r.Page*searchPage {
				return
			}
			if r.Cursor = a.Cursor; len(a.Cursor) == 0 {
				*r.Page++
			}
		}
	}
}
