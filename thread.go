package fluxer

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Threads and forum posts are channels, see Channel.IsThread.

// Archived reports whether the thread is closed. Writing in it opens it again.
func (ch *Channel) Archived() bool { return ch.ThreadMetadata != nil && ch.ThreadMetadata.Archived }

// ArchivedAt is when the thread was closed or opened the last time.
func (ch *Channel) ArchivedAt() time.Time { return ch.meta().ArchiveTimestamp }

// AutoArchiveDuration is after how many quiet minutes the thread closes, see ThreadAutoArchiveDuration.
func (ch *Channel) AutoArchiveDuration() int { return ch.meta().AutoArchiveDuration }

// Locked reports whether only moderators can open the thread again and write in it.
func (ch *Channel) Locked() bool { return ch.meta().Locked }

// Invitable reports whether everybody in a private thread can add others.
func (ch *Channel) Invitable() bool { return ch.meta().Invitable }

func (ch *Channel) meta() threadMetadata {
	if ch.ThreadMetadata == nil {
		return threadMetadata{}
	}
	return *ch.ThreadMetadata
}

// GuildMembers are the members in the thread, as far as the client knows them.
func (ch *Channel) GuildMembers() Collection[*GuildMember] { return ch.Members.Values() }

// FetchOwner returns who started the thread, from the cache if possible.
func (ch *Channel) FetchOwner(ctx context.Context, options ...FetchOptions) (*GuildMember, error) {
	return ch.Guild().Members.Fetch(ctx, ch.OwnerID, options...)
}

// FetchStarterMessage fetches the message a thread was started on, or the first one of a forum post. IsNotFound means that
// there is none.
func (ch *Channel) FetchStarterMessage(ctx context.Context) (*Message, error) {
	if ch.owner() == nil {
		return nil, errNoClient
	}
	p, err := ch.client.Channels.Fetch(ctx, ch.ParentID)
	if err != nil {
		return nil, err
	}
	if p.IsThreadOnly() {
		return ch.Messages.Fetch(ctx, ch.ID)
	}
	return p.Messages.Fetch(ctx, ch.ID)
}

// Join makes the bot join the thread.
func (ch *Channel) Join(ctx context.Context) error {
	return ch.client.run(ctx, rest.Ops.JoinThread, nil, ch.ID)
}

// Leave makes the bot leave the thread.
func (ch *Channel) Leave(ctx context.Context) error {
	return ch.client.run(ctx, rest.Ops.LeaveThread, nil, ch.ID)
}

// SetArchived closes the thread or opens it again.
func (ch *Channel) SetArchived(ctx context.Context, archived bool, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{Archived: &archived, Reason: first(reason)})
}

// SetLocked decides whether only moderators can write in the thread.
func (ch *Channel) SetLocked(ctx context.Context, locked bool, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{Locked: &locked, Reason: first(reason)})
}

// SetInvitable decides whether everybody in a private thread can add others.
func (ch *Channel) SetInvitable(ctx context.Context, invitable bool, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{Invitable: &invitable, Reason: first(reason)})
}

// SetAutoArchiveDuration sets after how many quiet minutes the thread closes, see ThreadAutoArchiveDuration.
func (ch *Channel) SetAutoArchiveDuration(ctx context.Context, minutes int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{AutoArchiveDuration: &minutes, Reason: first(reason)})
}

// SetAppliedTags replaces the tags of a forum post.
func (ch *Channel) SetAppliedTags(ctx context.Context, tagIDs []Snowflake, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{AppliedTags: append([]Snowflake{}, tagIDs...), Reason: first(reason)})
}

const flagPinned = 1 << 1

// Pin shows a forum post above all others.
func (ch *Channel) Pin(ctx context.Context, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{Flags: new(ch.Flags | flagPinned), Reason: first(reason)})
}

// Unpin takes the forum post down from there.
func (ch *Channel) Unpin(ctx context.Context, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, ThreadEditOptions{Flags: new(ch.Flags &^ flagPinned), Reason: first(reason)})
}

// Pinned reports whether a forum post is shown above all others.
func (ch *Channel) Pinned() bool { return ch.Flags&flagPinned != 0 }

// --- channel.Threads ---

// ThreadManager is channel.Threads. In a forum, the threads are its posts.
type ThreadManager struct {
	// Cache are the threads of the channel the client knows, usually all that are open.
	Cache   Cache[*Channel]
	channel *Channel
}

type threadsOfChannel struct{ ch *Channel }

func (v threadsOfChannel) get(id Snowflake) *Channel { return childrenOfChannel(v).get(id) }
func (v threadsOfChannel) values() []*Channel {
	return slices.DeleteFunc(childrenOfChannel(v).values(), func(x *Channel) bool { return !x.IsThread() })
}
func (v threadsOfChannel) size() int { return len(v.values()) }

// GuildTextThreadCreateOptions describe a new thread.
type GuildTextThreadCreateOptions struct {
	Name                string           `json:"name"`
	Type                rest.ChannelType `json:"type,omitzero"` // without it a public thread
	StartMessage        Snowflake        `json:"-"`             // the message the thread is about
	AutoArchiveDuration int              `json:"auto_archive_duration,omitzero"`
	RateLimitPerUser    int              `json:"rate_limit_per_user,omitzero"` // seconds
	Invitable           *bool            `json:"invitable,omitzero"`           // private threads: everybody in it can add others
	Reason              string           `json:"-"`

	// Forums: the first message, and tags of the forum.
	Message     *MessageOptions `json:"-"`
	AppliedTags []Snowflake     `json:"applied_tags,omitzero"`
}

// GuildForumThreadCreateOptions describe a new forum post. They are the same, but need Message.
type GuildForumThreadCreateOptions = GuildTextThreadCreateOptions

// StartThreadOptions describe a thread about a message.
type StartThreadOptions struct {
	Name                string `json:"name"`
	AutoArchiveDuration int    `json:"auto_archive_duration,omitzero"`
	RateLimitPerUser    int    `json:"rate_limit_per_user,omitzero"` // seconds
	Reason              string `json:"-"`
}

// Create starts a thread, or a post in a forum.
func (m ThreadManager) Create(ctx context.Context, options GuildTextThreadCreateOptions) (*Channel, error) {
	c, ctx := m.channel.owner(), because(ctx, options.Reason)
	if options.StartMessage != "" {
		return c.startThread(ctx, m.channel.ID, options.StartMessage, StartThreadOptions{options.Name, options.AutoArchiveDuration, options.RateLimitPerUser, ""})
	}
	r := &rest.Request{Op: rest.Ops.StartThread, Args: []string{string(m.channel.id())}, Body: options}
	if options.Message != nil {
		files, done, err := openFiles(ctx, c, options.Message.Files)
		if err != nil {
			return nil, err
		}
		defer done()
		early, err := c.ahead(ctx, m.channel.ID, files)
		if err != nil {
			return nil, err
		}
		if early != nil {
			files = nil
		}
		r.Files, r.Body = files, struct {
			GuildTextThreadCreateOptions
			Message any `json:"message"`
		}{options, options.Message.body(c, early...)}
	} else if options.Type == 0 {
		options.Type = ChannelType.PublicThread
		r.Body = options
	}
	return c.started(c.ask[Channel](ctx, r))
}

func (c *Client) startThread(ctx context.Context, channel, message Snowflake, options StartThreadOptions) (*Channel, error) {
	return c.started(c.call[Channel](because(ctx, options.Reason), rest.Ops.StartThreadFromMessage, options, channel, message))
}

func (c *Client) started(ch *Channel, err error) (*Channel, error) {
	if err != nil {
		return nil, err
	}
	c.cache.addChannel(ch)
	return ch, nil
}

// Fetch returns a thread of this channel, from the cache if possible.
func (m ThreadManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*Channel, error) {
	if m.channel.owner() == nil {
		return nil, errNoClient
	}
	thread, err := m.channel.client.Channels.Fetch(ctx, id, options...)
	if err == nil && thread.ParentID != m.channel.ID {
		return nil, fmt.Errorf("fluxer: %s is no thread of channel %s", id, m.channel.ID)
	}
	return thread, err
}

// FetchActive fetches the threads of this channel that are open.
func (m ThreadManager) FetchActive(ctx context.Context) (*FetchedThreads, error) {
	if m.channel.owner() == nil {
		return nil, errNoClient
	}
	all, err := m.channel.Guild().Channels.FetchActiveThreads(ctx)
	if err != nil {
		return nil, err
	}
	out := &FetchedThreads{Threads: all.Threads.Filter(func(t *Channel) bool { return t.ParentID == m.channel.ID })}
	out.Members = all.Members.Filter(func(x *ThreadMember) bool { return out.Threads.Has(x.ThreadID) })
	return out, nil
}

// FetchArchivedThreadOptions choose which closed threads to fetch.
type FetchArchivedThreadOptions struct {
	Type     string    // "public" (default) or "private"
	FetchAll bool      // private ones: also those the bot is not in, which needs permission to manage threads
	Before   time.Time // only those that were closed before
	Limit    int       // at most this many, for FetchArchived from 2 to 100

	last Snowflake
}

// FetchArchived fetches one page of closed threads, the latest first. AllArchived goes through all pages.
func (m ThreadManager) FetchArchived(ctx context.Context, options ...FetchArchivedThreadOptions) (*FetchedThreads, error) {
	o := first(options)
	op, before := rest.Ops.ListPublicArchivedThreads, ""
	if !o.Before.IsZero() {
		before = o.Before.Format(time.RFC3339Nano)
	}
	switch {
	case o.Type == "private" && o.FetchAll:
		op = rest.Ops.ListPrivateArchivedThreads
	case o.Type == "private": // this route goes by the age of the threads
		op = rest.Ops.ListJoinedPrivateArchivedThreads
		if before = string(o.last); before == "" && !o.Before.IsZero() {
			before = string(SnowflakeAt(o.Before))
		}
	}
	return m.channel.owner().ask[FetchedThreads](ctx, &rest.Request{Op: op, Args: []string{string(m.channel.id())}, Query: params("before", before, "limit", amount(o.Limit))})
}

// AllArchived goes through all closed threads in a for loop, the latest first. It ends after the first error.
func (m ThreadManager) AllArchived(ctx context.Context, options ...FetchArchivedThreadOptions) iter.Seq2[*Channel, error] {
	return func(yield func(*Channel, error) bool) {
		o := first(options)
		left := o.Limit
		for {
			if o.Limit = messagePage; left > 0 {
				o.Limit = max(min(left, messagePage), 2) // the server allows no less
			}
			page, err := m.FetchArchived(ctx, o)
			if err != nil {
				yield(nil, err)
				return
			}
			for _, t := range page.Threads {
				if !yield(t, nil) {
					return
				}
				if left--; left == 0 {
					return
				}
			}
			if !page.HasMore || len(page.Threads) == 0 {
				return
			}
			o.Before, o.last = page.Threads.Last().ArchivedAt(), page.Threads.Last().ID
		}
	}
}

// SearchThreadsOptions choose which threads Search finds.
type SearchThreadsOptions struct {
	Name string      // part of the name
	Tags []Snowflake // only posts with one of these tags
}

// Search goes through the threads or posts of the channel whose name fits, closed ones too, the most recently used first.
// It ends after the first error.
func (m ThreadManager) Search(ctx context.Context, options SearchThreadsOptions) iter.Seq2[*Channel, error] {
	return func(yield func(*Channel, error) bool) {
		q := params("name", options.Name, "limit", amount(searchPage))
		for _, t := range options.Tags {
			q.Add("tag", string(t))
		}
		for offset := 0; ; {
			q.Set("offset", amount(offset))
			if offset == 0 {
				q.Del("offset")
			}
			page, err := m.channel.owner().ask[FetchedThreads](ctx, &rest.Request{Op: rest.Ops.SearchThreads, Args: []string{string(m.channel.id())}, Query: q})
			if err != nil {
				yield(nil, err)
				return
			}
			for _, t := range page.Threads {
				if !yield(t, nil) {
					return
				}
			}
			if offset += len(page.Threads); !page.HasMore || len(page.Threads) == 0 {
				return
			}
		}
	}
}

// --- channel.Members ---

// ThreadMember is somebody in a thread.
type ThreadMember struct {
	ID         Snowflake                            `json:"user_id,omitzero"` // of the user
	ThreadID   Snowflake                            `json:"id,omitzero"`
	GuildID    Snowflake                            `json:"guild_id,omitzero"`
	JoinedAt   time.Time                            `json:"join_timestamp,omitzero"`
	Flags      int                                  `json:"flags,omitzero"`
	Member     *GuildMember                         `json:"member,omitzero"` // see GuildMember
	Muted      bool                                 `json:"muted,omitzero"`
	MuteConfig *rest.ThreadMemberResponseMuteConfig `json:"mute_config,omitzero"`
	Presence   *Presence                            `json:"presence,omitzero"`

	thread *Channel
	client *Client
}

func (m *ThreadMember) key() Snowflake { return m.ID }

func (m *ThreadMember) bind(c *Client) {
	m.client = c
	if m.Member != nil {
		m.Member.GuildID = m.GuildID
		m.Member.bind(c)
		if m.ID == "" {
			m.ID = m.Member.ID
		}
	}
	if m.Presence != nil {
		m.Presence.GuildID = m.GuildID
		m.Presence.bind(c)
	}
}

func (m *ThreadMember) in(thread *Channel) *ThreadMember {
	m.thread, m.ThreadID, m.GuildID = thread, thread.ID, thread.GuildID
	if m.ID == "" && thread.client != nil { // the server leaves out the own ID
		m.ID = thread.client.cache.myID()
	}
	m.bind(thread.client)
	return m
}

// Thread is the thread.
func (m *ThreadMember) Thread() *Channel {
	if ch := m.client.channel(m.ThreadID, m.GuildID); !ch.partial || m.thread == nil {
		return ch
	}
	return m.thread
}

// GuildMember is the same person as a member of the guild, nil if the client does not know them.
func (m *ThreadMember) GuildMember() *GuildMember {
	if m.Member != nil {
		return m.Member
	}
	return m.Thread().Guild().Members.Cache.Get(m.ID)
}

// User is the user, nil if the client does not know them.
func (m *ThreadMember) User() *User {
	if x := m.GuildMember(); x != nil {
		return x.User
	}
	if m.client == nil {
		return nil
	}
	return m.client.Users.Cache.Get(m.ID)
}

// Manageable reports whether the bot may remove them from the thread.
func (m *ThreadMember) Manageable() bool {
	t := m.Thread()
	return !t.Archived() && t.Editable()
}

// Remove removes them from the thread.
func (m *ThreadMember) Remove(ctx context.Context) error { return m.Thread().Members.Remove(ctx, m.ID) }

// ChannelMemberManager is channel.Members. In voice channels and stages it is a list of who is there: channel.Members.Size().
// In other channels it is who can see them, as far as the client knows the members. In threads it also manages who takes part.
type ChannelMemberManager struct {
	// Cache is who is in the thread, as far as the client knows.
	Cache   Cache[*ThreadMember]
	channel *Channel
}

type membersOfThread struct{ ch *Channel }

func (v membersOfThread) values() []*ThreadMember {
	if v.ch.client == nil || !v.ch.IsThread() {
		return nil
	}
	list := v.ch.client.cache.threadMembers(v.ch.GuildID, v.ch.ID)
	if me := v.ch.OwnMember; me != nil && !Collection[*ThreadMember](list).Has(me.ID) {
		list = append(list, me)
	}
	return list
}

func (v membersOfThread) get(id Snowflake) *ThreadMember {
	return Collection[*ThreadMember](v.values()).Get(id)
}
func (v membersOfThread) size() int { return len(v.values()) }

// Values returns the members.
func (m ChannelMemberManager) Values() Collection[*GuildMember] {
	ch := m.channel
	if ch.owner() == nil || ch.GuildID == "" {
		return nil
	}
	all := ch.Guild().Members
	if ch.IsThread() {
		var out Collection[*GuildMember]
		for _, x := range m.Cache.Values() {
			if g := x.GuildMember(); g != nil {
				out = append(out, g)
			}
		}
		return out
	}
	if !ch.IsVoiceBased() {
		return all.Cache.Filter(func(x *GuildMember) bool { return ch.PermissionsFor(x)&rest.PermissionViewChannel != 0 })
	}
	var out Collection[*GuildMember]
	for _, v := range ch.client.cache.voiceStates(ch.GuildID) {
		if v.ChannelID == ch.ID && !out.Has(v.ID) { // somebody can be there with several devices
			if x := v.Member(); x != nil {
				out = append(out, x)
			}
		}
	}
	return out
}

// All goes through the members: for id, member := range channel.Members.All().
func (m ChannelMemberManager) All() iter.Seq2[Snowflake, *GuildMember] {
	return func(yield func(Snowflake, *GuildMember) bool) {
		for _, x := range m.Values() {
			if !yield(x.ID, x) {
				return
			}
		}
	}
}

// Size is how many members there are.
func (m ChannelMemberManager) Size() int { return len(m.Values()) }

// Get returns a member who is there, otherwise nil.
func (m ChannelMemberManager) Get(id Snowflake) *GuildMember { return m.Values().Get(id) }

// Has reports whether somebody is there.
func (m ChannelMemberManager) Has(id Snowflake) bool { return m.Values().Has(id) }

// First returns one of them, nil if nobody is there.
func (m ChannelMemberManager) First() *GuildMember { return m.Values().First() }

// Filter returns those for which fn returns true.
func (m ChannelMemberManager) Filter(fn func(*GuildMember) bool) Collection[*GuildMember] {
	return m.Values().Filter(fn)
}

// Find returns the first one for which fn returns true, otherwise nil.
func (m ChannelMemberManager) Find(fn func(*GuildMember) bool) *GuildMember {
	return m.Values().Find(fn)
}

// Map turns each member into something else, see Collection.Map.
func (m ChannelMemberManager) Map[U any](fn func(*GuildMember) U) []U { return m.Values().Map(fn) }

// Some reports whether fn returns true for at least one.
func (m ChannelMemberManager) Some(fn func(*GuildMember) bool) bool { return m.Values().Some(fn) }

// Every reports whether fn returns true for all of them.
func (m ChannelMemberManager) Every(fn func(*GuildMember) bool) bool { return m.Values().Every(fn) }

// Me is the bot itself in the thread, nil if it has not joined.
func (m ChannelMemberManager) Me() *ThreadMember {
	if m.channel == nil {
		return nil
	}
	return m.channel.OwnMember
}

// Add adds somebody to the thread.
func (m ChannelMemberManager) Add[U UserResolvable](ctx context.Context, user U) error {
	return m.channel.owner().run(ctx, rest.Ops.AddThreadMember, nil, m.channel.id(), idOf(user))
}

// Remove removes somebody from the thread.
func (m ChannelMemberManager) Remove[U UserResolvable](ctx context.Context, user U) error {
	return m.channel.owner().run(ctx, rest.Ops.RemoveThreadMember, nil, m.channel.id(), idOf(user))
}

// Fetch fetches somebody in the thread. IsNotFound means that they are not in it.
func (m ChannelMemberManager) Fetch[U UserResolvable](ctx context.Context, user U) (*ThreadMember, error) {
	out, err := m.channel.owner().ask[ThreadMember](ctx, &rest.Request{Op: rest.Ops.GetThreadMember, Args: []string{string(m.channel.id()), string(idOf(user))}, Query: params("with_member", "true")})
	if err != nil {
		return nil, err
	}
	return out.in(m.channel), nil
}

// FetchMe fetches the bot itself in the thread.
func (m ChannelMemberManager) FetchMe(ctx context.Context) (*ThreadMember, error) {
	if m.channel.owner() == nil {
		return nil, errNoClient
	}
	return m.Fetch(ctx, m.channel.client.cache.myID())
}

// FetchThreadMembersOptions choose a page of FetchAll. Without any it is everybody.
type FetchThreadMembersOptions struct {
	After Snowflake
	Limit int // up to 100
}

// FetchAll fetches who is in the thread.
func (m ChannelMemberManager) FetchAll(ctx context.Context, options ...FetchThreadMembersOptions) (Collection[*ThreadMember], error) {
	o, c := first(options), m.channel.owner()
	var out Collection[*ThreadMember]
	for {
		size := o.Limit
		if size == 0 {
			size = messagePage
		}
		page, err := c.list[ThreadMember](ctx, rest.Ops.ListThreadMembers, params("with_member", "true", "after", string(o.After), "limit", amount(size)), m.channel.id())
		if err != nil {
			return out, err
		}
		for _, x := range page {
			out = append(out, x.in(m.channel))
		}
		if len(page) < size || o.Limit > 0 {
			break
		}
		o.After = page.Last().ID
	}
	c.cache.putThreadMembers(m.channel.GuildID, m.channel.ID, out...)
	return out, nil
}
