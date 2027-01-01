package fluxer

import (
	"cmp"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Channel is a channel of any kind, see Type and ChannelType. Threads, forum posts and direct messages are channels too.
// In a text it becomes a link.
type Channel struct {
	ID       Snowflake        `json:"id"`
	Type     rest.ChannelType `json:"type"`
	GuildID  Snowflake        `json:"guild_id,omitzero"` // empty in direct messages
	Name     string           `json:"name,omitzero"`
	ParentID Snowflake        `json:"parent_id,omitzero"` // the category, or the channel of a thread
	Position int              `json:"position,omitzero"`
	Topic    string           `json:"topic,omitzero"`
	NSFW     bool             `json:"nsfw,omitzero"`
	Flags    int              `json:"flags,omitzero"`

	RateLimitPerUser              int       `json:"rate_limit_per_user,omitzero"` // seconds between two messages of somebody
	LastPinAt                     time.Time `json:"last_pin_timestamp,omitzero"`
	DefaultAutoArchiveDuration    int       `json:"default_auto_archive_duration,omitzero"` // for new threads, see ThreadAutoArchiveDuration
	DefaultThreadRateLimitPerUser int       `json:"default_thread_rate_limit_per_user,omitzero"`

	// Voice channels and stages
	Bitrate   int    `json:"bitrate,omitzero"`
	UserLimit int    `json:"user_limit,omitzero"` // 0: any number
	RTCRegion string `json:"rtc_region,omitzero"`

	// Forums
	AvailableTags        []ForumTag            `json:"available_tags,omitzero"`
	DefaultReactionEmoji *DefaultReactionEmoji `json:"default_reaction_emoji,omitzero"`
	DefaultSortOrder     int                   `json:"default_sort_order,omitzero"`   // SortOrderType
	DefaultForumLayout   int                   `json:"default_forum_layout,omitzero"` // ForumLayoutType

	// Threads and forum posts
	OwnerID          Snowflake   `json:"owner_id,omitzero"`     // who started it, or the owner of a group
	AppliedTags      []Snowflake `json:"applied_tags,omitzero"` // of a forum post
	MemberCount      int         `json:"member_count,omitzero"`
	MessageCount     int         `json:"message_count,omitzero"`
	TotalMessageSent int         `json:"total_message_sent,omitzero"` // also counts deleted ones

	// Direct messages and groups
	Recipients Collection[*User] `json:"recipients,omitzero"`
	Icon       string            `json:"icon,omitzero"` // of a group, see IconURL
	Nicks      map[string]string `json:"nicks,omitzero"`

	Messages             MessageManager             `json:"-"`
	Threads              ThreadManager              `json:"-"`
	Members              ChannelMemberManager       `json:"-"` // who is in the voice channel or thread, or can see the channel
	PermissionOverwrites PermissionOverwriteManager `json:"-"`
	Children             CategoryChildManager       `json:"-"` // of a category

	// What only Fluxer has.

	LinkURL                     string `json:"url,omitzero"` // where a link channel leads
	ContentWarningLevel         int    `json:"content_warning_level,omitzero"`
	ContentWarningText          string `json:"content_warning_text,omitzero"`
	NSFWOverride                *bool  `json:"nsfw_override,omitzero"`
	VoiceConnectionLimit        int    `json:"voice_connection_limit,omitzero"` // devices per person
	RTCP2P                      bool   `json:"rtc_p2p,omitzero"`
	DefaultTagSetting           string `json:"default_tag_setting,omitzero"`
	ModeratorsSeeAnonymousVotes bool   `json:"moderators_see_anonymous_votes,omitzero"`

	channelData
	partial bool
	client  *Client
}

// channelData are fields of the API that the methods and managers of a channel present in a better way.
type channelData struct {
	Overwrites       []*PermissionOverwrites `json:"permission_overwrites,omitzero"`
	ThreadMetadata   *threadMetadata         `json:"thread_metadata,omitzero"`
	OwnMember        *ThreadMember           `json:"member,omitzero"` // set if the bot is in the thread
	MemberIDsPreview []Snowflake             `json:"member_ids_preview,omitzero"`
	NewlyCreated     bool                    `json:"newly_created,omitzero"`
	NewestMessage    Snowflake               `json:"last_message_id,omitzero"` // when the channel was loaded, see LastMessageID
}

type threadMetadata struct {
	Archived            bool      `json:"archived"`
	ArchiveTimestamp    time.Time `json:"archive_timestamp"`
	AutoArchiveDuration int       `json:"auto_archive_duration"`
	CreateTimestamp     time.Time `json:"create_timestamp"`
	Invitable           bool      `json:"invitable,omitzero"`
	Locked              bool      `json:"locked"`
}

// ForumTag is a tag posts of a forum can have.
type ForumTag struct {
	ID        Snowflake `json:"id,omitzero"`
	Name      string    `json:"name"`
	EmojiID   Snowflake `json:"emoji_id,omitzero"`
	EmojiName string    `json:"emoji_name,omitzero"`
	Moderated bool      `json:"moderated,omitzero"` // only moderators can use it
}

// DefaultReactionEmoji is the emoji shown on every post of a forum.
type DefaultReactionEmoji struct {
	ID   Snowflake `json:"emoji_id,omitzero"`
	Name string    `json:"emoji_name,omitzero"`
}

func (ch *Channel) key() Snowflake { return ch.ID }

func (ch *Channel) bind(c *Client) {
	ch.client = c
	ch.Recipients = c.known(ch.Recipients)
	ch.wire()
	if ch.OwnMember != nil {
		ch.OwnMember.in(ch)
	}
}

// wire connects the channel with its managers, also when it was copied.
func (ch *Channel) wire() {
	ch.Messages = MessageManager{Cache[*Message]{messagesOfChannel{ch}}, ch}
	ch.Threads = ThreadManager{Cache[*Channel]{threadsOfChannel{ch}}, ch}
	ch.Members = ChannelMemberManager{Cache[*ThreadMember]{membersOfThread{ch}}, ch}
	ch.PermissionOverwrites = PermissionOverwriteManager{Cache[*PermissionOverwrites]{overwritesOfChannel{ch}}, ch}
	ch.Children = CategoryChildManager{Cache[*Channel]{childrenOfChannel{ch}}, ch}
	for _, o := range ch.Overwrites {
		o.channel = ch
	}
}

func (ch *Channel) owner() *Client {
	if ch == nil {
		return nil
	}
	return ch.client
}

func (ch *Channel) id() Snowflake {
	if ch == nil {
		return ""
	}
	return ch.ID
}

// channel returns a channel, even if the client knows nothing but its ID.
func (c *Client) channel(id, guild Snowflake) *Channel {
	if c != nil {
		if ch := c.cache.channel(id); ch != nil {
			return ch
		}
	}
	ch := &Channel{ID: id, GuildID: guild, partial: true}
	ch.bind(c)
	return ch
}

// String is the text that links the channel.
func (ch *Channel) String() string { return ChannelMention(ch.ID) }

// Partial reports whether only the ID is known. Fetch gets the rest.
func (ch *Channel) Partial() bool { return ch.partial }

// CreatedAt is when the channel was made.
func (ch *Channel) CreatedAt() time.Time {
	if ch.ThreadMetadata != nil && !ch.ThreadMetadata.CreateTimestamp.IsZero() {
		return ch.ThreadMetadata.CreateTimestamp
	}
	return ch.ID.Time()
}

// URL is the address that opens the channel in Fluxer.
func (ch *Channel) URL() string { return ch.client.ChannelLink(ch.ID, ch.GuildID) }

// IconURL is the address of the icon of a group, "" without one.
func (ch *Channel) IconURL(options ...ImageURLOptions) string {
	return ch.client.picture(ch.Icon, options, "icons", string(ch.ID))
}

// Guild is the guild of the channel, nil in direct messages. If the client does not know it, only its ID is set.
func (ch *Channel) Guild() *Guild { return ch.client.guild(ch.GuildID) }

// Parent is the category of a channel, or the channel of a thread. It is nil if there is none or the client does not know it.
func (ch *Channel) Parent() *Channel {
	if ch.client == nil || ch.ParentID == "" {
		return nil
	}
	return ch.client.cache.channel(ch.ParentID)
}

// Recipient is the other person in direct messages, otherwise nil.
func (ch *Channel) Recipient() *User {
	if ch.Type != ChannelType.DM {
		return nil
	}
	return ch.Recipients.First()
}

// IsThread reports whether the channel is a thread or a forum post.
func (ch *Channel) IsThread() bool {
	return ch.Type == ChannelType.PublicThread || ch.Type == ChannelType.PrivateThread || ch.Type == ChannelType.AnnouncementThread
}

// IsThreadOnly reports whether the channel is a forum, where every message starts a post.
func (ch *Channel) IsThreadOnly() bool {
	return ch.Type == ChannelType.GuildForum || ch.Type == ChannelType.GuildMedia
}

// IsVoiceBased reports whether people can talk in the channel.
func (ch *Channel) IsVoiceBased() bool {
	return ch.Type == ChannelType.GuildVoice || ch.Type == ChannelType.GuildStageVoice
}

// IsDMBased reports whether these are direct messages or a group.
func (ch *Channel) IsDMBased() bool {
	return ch.Type == ChannelType.DM || ch.Type == ChannelType.GroupDM || ch.Type == ChannelType.DMPersonalNotes
}

// IsTextBased reports whether the channel has messages.
func (ch *Channel) IsTextBased() bool {
	return !ch.IsThreadOnly() && ch.Type != ChannelType.GuildCategory && ch.Type != ChannelType.GuildLink
}

// IsSendable is the same as IsTextBased. Whether the bot may write is what Sendable says.
func (ch *Channel) IsSendable() bool { return ch.IsTextBased() }

// LastMessage is the latest message, nil if the client does not know it.
func (ch *Channel) LastMessage() *Message { return ch.Messages.Cache.Get(ch.LastMessageID()) }

// LastMessageID is the ID of the latest message. It may have been deleted since.
func (ch *Channel) LastMessageID() Snowflake {
	if m := ch.Messages.Cache.Last(); m != nil && compareIDs(m.ID, ch.NewestMessage) > 0 {
		return m.ID
	}
	return ch.NewestMessage
}

// PermissionsFor is what a member or a role may do in the channel. It is 0 if the client does not know enough.
func (ch *Channel) PermissionsFor[M MemberOrRole](memberOrRole M) Permissions {
	if ch.client == nil {
		return 0
	}
	if r, ok := any(memberOrRole).(*Role); ok {
		p, _ := ch.client.permissionsOfRole(ch, r)
		return p
	}
	p, _ := ch.client.permissionsIn(ch, any(memberOrRole).(*GuildMember))
	return p
}

// Fetch asks the server for the current state.
func (ch *Channel) Fetch(ctx context.Context) (*Channel, error) {
	if ch.owner() == nil {
		return nil, errNoClient
	}
	return ch.client.Channels.Fetch(ctx, ch.ID, FetchOptions{Force: true})
}

// Send sends a message to the channel: a text, or MessageCreateOptions with embeds, files, a poll and so on.
func (ch *Channel) Send[M string | MessageOptions](ctx context.Context, message M) (*Message, error) {
	return ch.client.sendTo(ctx, ch.ID, ch.GuildID, messageOf(message))
}

// SendTyping shows for a few seconds that the bot is typing.
func (ch *Channel) SendTyping(ctx context.Context) error {
	return ch.client.run(ctx, rest.Ops.IndicateTyping, nil, ch.ID)
}

// BulkDelete deletes several messages: those with these IDs, or the latest ones with a number. It returns the IDs of the deleted ones.
func (ch *Channel) BulkDelete[M MessagesResolvable](ctx context.Context, messages M) (deleted []Snowflake, err error) {
	var ids []Snowflake
	switch v := any(messages).(type) {
	case []Snowflake:
		ids = v
	case []*Message:
		ids = Collection[*Message](v).Keys()
	case Collection[*Message]:
		ids = v.Keys()
	case int:
		if v <= 0 {
			return nil, nil
		}
		for m, err := range ch.Messages.All(ctx, FetchMessagesOptions{Limit: v}) {
			if err != nil {
				return nil, err
			}
			ids = append(ids, m.ID)
		}
	}
	for some := range slices.Chunk(ids, messagePage) {
		if len(some) == 1 { // the server only takes two or more
			err = ch.Messages.Delete(ctx, some[0])
		} else {
			err = ch.client.run(ctx, rest.Ops.BulkDeleteMessages, &rest.BulkDeleteMessagesRequest{MessageIDs: some}, ch.ID)
		}
		if err != nil {
			return deleted, err
		}
		deleted = append(deleted, some...)
	}
	return deleted, nil
}

// --- Changing a channel ---

// GuildChannelEditOptions describe changes to a channel or thread. Only what is set changes, new("") removes something.
type GuildChannelEditOptions struct {
	Name                          *string               `json:"name,omitzero"`
	Type                          *rest.ChannelType     `json:"type,omitzero"`
	Position                      *int                  `json:"-"`
	Topic                         *string               `json:"topic,omitzero"`
	NSFW                          *bool                 `json:"nsfw,omitzero"`
	Bitrate                       *int                  `json:"bitrate,omitzero"`
	UserLimit                     *int                  `json:"user_limit,omitzero"`
	RTCRegion                     *string               `json:"rtc_region,omitzero"`
	Parent                        *Snowflake            `json:"parent_id,omitzero"`
	LockPermissions               bool                  `json:"-"` // take over the permissions of the category
	RateLimitPerUser              *int                  `json:"rate_limit_per_user,omitzero"`
	PermissionOverwrites          []OverwriteData       `json:"permission_overwrites,omitzero"`
	DefaultAutoArchiveDuration    *int                  `json:"default_auto_archive_duration,omitzero"`
	DefaultThreadRateLimitPerUser *int                  `json:"default_thread_rate_limit_per_user,omitzero"`
	AvailableTags                 []ForumTag            `json:"available_tags,omitzero"`
	DefaultReactionEmoji          *DefaultReactionEmoji `json:"default_reaction_emoji,omitzero"`
	DefaultSortOrder              *int                  `json:"default_sort_order,omitzero"`
	DefaultForumLayout            *int                  `json:"default_forum_layout,omitzero"`
	Flags                         *int                  `json:"flags,omitzero"`
	Reason                        string                `json:"-"`

	// Threads and forum posts
	Archived            *bool       `json:"archived,omitzero"`
	Locked              *bool       `json:"locked,omitzero"`
	Invitable           *bool       `json:"invitable,omitzero"` // private threads: everybody in it can add others
	AutoArchiveDuration *int        `json:"auto_archive_duration,omitzero"`
	AppliedTags         []Snowflake `json:"applied_tags,omitzero"`

	// What only Fluxer has.
	Icon                        *string              `json:"icon,omitzero"`     // of a group: a file or an address
	OwnerID                     *Snowflake           `json:"owner_id,omitzero"` // same here
	LinkURL                     *string              `json:"url,omitzero"`
	ContentWarningLevel         *int                 `json:"content_warning_level,omitzero"`
	ContentWarningText          *string              `json:"content_warning_text,omitzero"`
	VoiceConnectionLimit        *int                 `json:"voice_connection_limit,omitzero"`
	DefaultTagSetting           *string              `json:"default_tag_setting,omitzero"`
	NSFWOverride                *bool                `json:"nsfw_override,omitzero"` // different from what the category says
	RTCP2P                      *bool                `json:"rtc_p2p,omitzero"`       // connects people directly, without a voice server
	Nicks                       map[Snowflake]string `json:"nicks,omitzero"`         // of the people in a group, "" removes one
	ModeratorsSeeAnonymousVotes *bool                `json:"moderators_see_anonymous_votes,omitzero"`
}

// ThreadEditOptions are the same, the fields for threads are further down.
type ThreadEditOptions = GuildChannelEditOptions

// Edit changes the channel or thread.
func (ch *Channel) Edit(ctx context.Context, options GuildChannelEditOptions) (*Channel, error) {
	c := ch.owner()
	if options.Type == nil && !ch.IsThread() && !ch.partial {
		options.Type = &ch.Type // the server validates the fields by channel type
	}
	if err := c.images(ctx, &options.Icon); err != nil {
		return nil, err
	}
	if options.LockPermissions {
		parent := ch.ParentID
		if options.Parent != nil {
			parent = *options.Parent
		}
		if parent != "" {
			list, err := ch.overwritesOf(ctx, parent)
			if err != nil {
				return nil, err
			}
			options.PermissionOverwrites = list
		}
	}
	if options.Position != nil {
		if err := ch.SetPosition(ctx, *options.Position, SetChannelPositionOptions{Reason: options.Reason}); err != nil {
			return nil, err
		}
	}
	out, err := c.call[Channel](because(ctx, options.Reason), rest.Ops.UpdateChannel, edit{options}, ch.id())
	if err == nil && out.GuildID == "" {
		out.GuildID = ch.GuildID
	}
	return out, err
}

func (ch *Channel) overwritesOf(ctx context.Context, id Snowflake) ([]OverwriteData, error) {
	p, err := ch.client.Channels.Fetch(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []OverwriteData{}
	for _, o := range p.Overwrites {
		out = append(out, OverwriteData{o.ID, o.Type, o.Allow, o.Deny})
	}
	return out, nil
}

// SetName renames the channel.
func (ch *Channel) SetName(ctx context.Context, name string, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{Name: &name, Reason: first(reason)})
}

// SetTopic changes the topic, an empty one removes it.
func (ch *Channel) SetTopic(ctx context.Context, topic string, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{Topic: &topic, Reason: first(reason)})
}

// SetNSFW marks the channel as for adults only, or not.
func (ch *Channel) SetNSFW(ctx context.Context, nsfw bool, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{NSFW: &nsfw, Reason: first(reason)})
}

// SetRateLimitPerUser sets how long members wait between two messages, 0 turns it off.
func (ch *Channel) SetRateLimitPerUser(ctx context.Context, d time.Duration, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{RateLimitPerUser: new(int(d / time.Second)), Reason: first(reason)})
}

// SetType turns a text channel into an announcement channel, or back.
func (ch *Channel) SetType(ctx context.Context, t rest.ChannelType, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{Type: &t, Reason: first(reason)})
}

// SetBitrate sets the sound quality of a voice channel in bits per second.
func (ch *Channel) SetBitrate(ctx context.Context, bitrate int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{Bitrate: &bitrate, Reason: first(reason)})
}

// SetUserLimit sets how many people fit into a voice channel, 0 for any number.
func (ch *Channel) SetUserLimit(ctx context.Context, limit int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{UserLimit: &limit, Reason: first(reason)})
}

// SetRTCRegion chooses the region of a voice channel, see Channel.FetchVoiceRegions. "" lets Fluxer decide.
func (ch *Channel) SetRTCRegion(ctx context.Context, region string, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{RTCRegion: &region, Reason: first(reason)})
}

// SetDefaultAutoArchiveDuration sets after which time new threads close, see ThreadAutoArchiveDuration.
func (ch *Channel) SetDefaultAutoArchiveDuration(ctx context.Context, minutes int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{DefaultAutoArchiveDuration: &minutes, Reason: first(reason)})
}

// SetDefaultThreadRateLimitPerUser sets how long members wait between two messages in new threads.
func (ch *Channel) SetDefaultThreadRateLimitPerUser(ctx context.Context, d time.Duration, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{DefaultThreadRateLimitPerUser: new(int(d / time.Second)), Reason: first(reason)})
}

// SetAvailableTags replaces the tags of a forum. Tags that keep their ID stay on the posts.
func (ch *Channel) SetAvailableTags(ctx context.Context, tags []ForumTag, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{AvailableTags: append([]ForumTag{}, tags...), Reason: first(reason)})
}

// SetDefaultReactionEmoji sets the emoji shown on every post of a forum, "" for none.
func (ch *Channel) SetDefaultReactionEmoji[E EmojiResolvable](ctx context.Context, emoji E, reason ...string) (*Channel, error) {
	e := ch.client.emoji(emoji)
	if e == nil {
		return ch.client.call[Channel](because(ctx, reason...), rest.Ops.UpdateChannel, map[string]any{"type": ch.Type, "default_reaction_emoji": nil}, ch.ID)
	}
	d := &DefaultReactionEmoji{ID: e.ID}
	if e.ID == "" {
		d.Name = e.Name
	}
	return ch.Edit(ctx, GuildChannelEditOptions{DefaultReactionEmoji: d, Reason: first(reason)})
}

// SetDefaultSortOrder sets how a forum sorts its posts, see SortOrderType.
func (ch *Channel) SetDefaultSortOrder(ctx context.Context, order int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{DefaultSortOrder: &order, Reason: first(reason)})
}

// SetDefaultForumLayout sets how a forum shows its posts, see ForumLayoutType.
func (ch *Channel) SetDefaultForumLayout(ctx context.Context, layout int, reason ...string) (*Channel, error) {
	return ch.Edit(ctx, GuildChannelEditOptions{DefaultForumLayout: &layout, Reason: first(reason)})
}

// SetParentOptions change what SetParent does.
type SetParentOptions struct {
	// LockPermissions: new(false) keeps the permissions of the channel. Otherwise it takes over those of the category.
	LockPermissions *bool
	Reason          string
}

// SetParent moves the channel into a category, "" takes it out.
func (ch *Channel) SetParent[C ChannelResolvable](ctx context.Context, category C, options ...SetParentOptions) (*Channel, error) {
	o := first(options)
	return ch.Edit(ctx, GuildChannelEditOptions{Parent: new(idOf(category)), LockPermissions: o.LockPermissions == nil || *o.LockPermissions, Reason: o.Reason})
}

// LockPermissions gives the channel the same permissions as its category.
func (ch *Channel) LockPermissions(ctx context.Context) (*Channel, error) {
	if ch.ParentID == "" {
		return nil, errors.New("fluxer: the channel is in no category")
	}
	return ch.Edit(ctx, GuildChannelEditOptions{LockPermissions: true})
}

// PermissionsLocked reports whether the channel has the same permissions as its category.
func (ch *Channel) PermissionsLocked() bool {
	p := ch.Parent()
	if p == nil {
		return false
	}
	set := func(ch *Channel) map[Snowflake][2]Permissions {
		out := map[Snowflake][2]Permissions{}
		for _, o := range ch.Overwrites {
			if o.Allow|o.Deny != 0 {
				out[o.ID] = [2]Permissions{o.Allow, o.Deny}
			}
		}
		return out
	}
	mine, theirs := set(ch), set(p)
	if len(mine) != len(theirs) {
		return false
	}
	for id, v := range mine {
		if theirs[id] != v {
			return false
		}
	}
	return true
}

// SetChannelPositionOptions change what SetPosition does.
type SetChannelPositionOptions struct {
	Relative bool // position is how many places to move down, or up if it is negative
	Reason   string
}

// SetPosition moves the channel within its category, 0 is the top.
func (ch *Channel) SetPosition(ctx context.Context, position int, options ...SetChannelPositionOptions) error {
	return ch.Guild().Channels.SetPosition(ctx, ch.ID, position, options...)
}

// GuildChannelCloneOptions say what is different in the copy. Everything else stays the same.
type GuildChannelCloneOptions = GuildChannelCreateOptions

// Clone copies the channel with its settings and permissions, but without messages, and puts it directly below.
func (ch *Channel) Clone(ctx context.Context, options ...GuildChannelCloneOptions) (*Channel, error) {
	if ch.owner() == nil {
		return nil, errNoClient
	}
	if ch.GuildID == "" || ch.IsThread() {
		return nil, errors.New("fluxer: only channels of a guild can be copied, no threads")
	}
	o := first(options)
	merged := GuildChannelCreateOptions{}
	for _, from := range []any{ch, o} { // the fields have the same names; what is not set in o is missing in its JSON
		data, err := jsonv2.Marshal(from)
		if err == nil {
			err = jsonv2.Unmarshal(data, &merged)
		}
		if err != nil {
			return nil, err
		}
	}
	merged.Name, merged.Reason = cmp.Or(o.Name, ch.Name), o.Reason
	if o.Type == 0 {
		merged.Type = ch.Type
	}
	if o.AvailableTags == nil {
		merged.AvailableTags = slices.Clone(ch.AvailableTags)
		for i := range merged.AvailableTags {
			merged.AvailableTags[i].ID = "" // the copy gets its own
		}
	}
	out, err := ch.Guild().Channels.Create(ctx, merged)
	if err != nil || o.Position != nil {
		return out, err
	}
	return out, ch.client.run(ctx, rest.Ops.UpdateGuildChannelPositions, []rest.ChannelPositionUpdateRequestItem{{ID: out.ID, PrecedingSiblingID: rest.Set(ch.ID)}}, ch.GuildID)
}

// Delete deletes the channel or thread. Direct messages are only closed, a group is left.
func (ch *Channel) Delete(ctx context.Context, reason ...string) error {
	return ch.client.run(because(ctx, reason...), rest.Ops.DeleteChannel, struct{}{}, ch.ID)
}

// VoiceRegion is a place where voice channels can run.
type VoiceRegion struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

func (r *VoiceRegion) key() Snowflake { return Snowflake(r.ID) }

// FetchVoiceRegions fetches the regions this voice channel can run in. Only user accounts can do that, bots have to know the ID.
func (ch *Channel) FetchVoiceRegions(ctx context.Context) (Collection[*VoiceRegion], error) {
	return ch.client.list[VoiceRegion](ctx, rest.Ops.ListRTCRegions, nil, ch.ID)
}

// FollowedChannelData is where the messages of an announcement channel go, and the webhook that writes them there.
type FollowedChannelData struct {
	ChannelID Snowflake `json:"channel_id"`
	WebhookID Snowflake `json:"webhook_id"`
}

// AddFollower sends the messages published in this announcement channel to another channel as well.
func (ch *Channel) AddFollower[C ChannelResolvable](ctx context.Context, channel C, reason ...string) (*FollowedChannelData, error) {
	return ch.client.call[FollowedChannelData](because(ctx, reason...), rest.Ops.FollowChannel, &rest.ChannelFollowRequest{WebhookChannelID: idOf(channel)}, ch.ID)
}

// FetchFollowerCount fetches in how many guilds and channels the posts of this announcement channel appear.
func (ch *Channel) FetchFollowerCount(ctx context.Context) (guilds, channels int, err error) {
	if ch.owner() == nil {
		return 0, 0, errNoClient
	}
	s, err := ch.client.REST.GetChannelFollowerStats(ctx, ch.ID)
	if err != nil {
		return 0, 0, err
	}
	return s.GuildCount, s.ChannelCount, nil
}

// FetchRateLimitLeft fetches how long the own account has to wait until it can write here again, 0 if not at all.
func (ch *Channel) FetchRateLimitLeft(ctx context.Context) (time.Duration, error) {
	if ch.owner() == nil {
		return 0, errNoClient
	}
	s, err := ch.client.REST.GetChannelSlowmodeState(ctx, ch.ID)
	if err != nil {
		return 0, err
	}
	return time.Duration(s.RetryAfterMs) * time.Millisecond, nil
}

// CreateWebhook creates a webhook that writes in this channel.
func (ch *Channel) CreateWebhook(ctx context.Context, options ChannelWebhookCreateOptions) (*Webhook, error) {
	return ch.client.createWebhook(ctx, ch.ID, options)
}

// FetchWebhooks fetches the webhooks of this channel.
func (ch *Channel) FetchWebhooks(ctx context.Context) (Collection[*Webhook], error) {
	return ch.client.list[Webhook](ctx, rest.Ops.ListChannelWebhooks, nil, ch.ID)
}

// CreateInvite creates an invite to this channel.
func (ch *Channel) CreateInvite(ctx context.Context, options ...InviteCreateOptions) (*Invite, error) {
	return ch.client.createInvite(ctx, ch.ID, ch.GuildID, first(options))
}

// FetchInvites fetches all invites to this channel.
func (ch *Channel) FetchInvites(ctx context.Context) (Collection[*Invite], error) {
	return ch.client.fetchInvites(ctx, rest.Ops.ListChannelInvites, ch.ID, ch.GuildID)
}

// --- Forums ---

// CreateTag adds a tag to the forum. The result is the forum with all its tags.
func (ch *Channel) CreateTag(ctx context.Context, tag ForumTag) (*Channel, error) {
	tag.ID = ""
	return ch.client.call[Channel](ctx, rest.Ops.CreateForumTag, tag, ch.ID)
}

// EditTag replaces the tag with the same ID.
func (ch *Channel) EditTag(ctx context.Context, tag ForumTag) (*Channel, error) {
	id := tag.ID
	tag.ID = ""
	return ch.client.call[Channel](ctx, rest.Ops.UpdateForumTag, tag, ch.ID, id)
}

// DeleteTag removes a tag from the forum and all its posts.
func (ch *Channel) DeleteTag(ctx context.Context, tagID Snowflake) (*Channel, error) {
	return ch.client.call[Channel](ctx, rest.Ops.DeleteForumTag, nil, ch.ID, tagID)
}

// --- guild.Channels ---

// GuildChannelManager is guild.Channels.
type GuildChannelManager struct {
	// Cache are the channels of the guild in the order of its settings, and the threads the client knows.
	Cache Cache[*Channel]
	guild *Guild
}

type channelsOfGuild struct{ g *Guild }

func (v channelsOfGuild) get(id Snowflake) *Channel {
	if v.g.client == nil {
		return nil
	}
	ch := v.g.client.cache.channel(id)
	if ch == nil && v.g.loaded != nil {
		return Collection[*Channel](slices.Concat(v.g.loaded.Channels, v.g.loaded.Threads)).Get(id)
	}
	if ch == nil || ch.GuildID != v.g.ID {
		return nil
	}
	return ch
}

func (v channelsOfGuild) values() []*Channel {
	if v.g.client == nil {
		return nil
	}
	list := v.g.client.cache.channelsOf(v.g.ID)
	if list == nil && v.g.loaded != nil {
		list = slices.Concat(v.g.loaded.Channels, v.g.loaded.Threads)
	}
	return sortChannels(list)
}

func (v channelsOfGuild) size() int { return len(v.values()) }

func sortChannels(list []*Channel) []*Channel {
	slices.SortStableFunc(list, func(a, b *Channel) int {
		return cmp.Or(compareBool(a.IsThread(), b.IsThread()), cmp.Compare(a.Position, b.Position), compareIDs(a.ID, b.ID))
	})
	return list
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// GuildChannelCreateOptions describe a new channel. All fields except Name are optional.
type GuildChannelCreateOptions struct {
	Name                          string                `json:"name"`
	Type                          rest.ChannelType      `json:"type"` // without it a text channel
	Topic                         string                `json:"topic,omitzero"`
	NSFW                          bool                  `json:"nsfw,omitzero"`
	Bitrate                       int                   `json:"bitrate,omitzero"`
	UserLimit                     int                   `json:"user_limit,omitzero"`
	Parent                        Snowflake             `json:"parent_id,omitzero"` // the category
	PermissionOverwrites          []OverwriteData       `json:"permission_overwrites,omitzero"`
	RateLimitPerUser              int                   `json:"rate_limit_per_user,omitzero"` // seconds
	DefaultAutoArchiveDuration    int                   `json:"default_auto_archive_duration,omitzero"`
	DefaultThreadRateLimitPerUser int                   `json:"default_thread_rate_limit_per_user,omitzero"`
	AvailableTags                 []ForumTag            `json:"available_tags,omitzero"`
	DefaultReactionEmoji          *DefaultReactionEmoji `json:"default_reaction_emoji,omitzero"`
	DefaultSortOrder              int                   `json:"default_sort_order,omitzero"`
	DefaultForumLayout            int                   `json:"default_forum_layout,omitzero"`
	Position                      *int                  `json:"-"`
	RTCRegion                     string                `json:"-"`
	Reason                        string                `json:"-"`

	// What only Fluxer has.
	LinkURL              string `json:"url,omitzero"`
	ContentWarningLevel  int    `json:"content_warning_level,omitzero"`
	ContentWarningText   string `json:"content_warning_text,omitzero"`
	VoiceConnectionLimit int    `json:"voice_connection_limit,omitzero"`
	DefaultTagSetting    string `json:"default_tag_setting,omitzero"`
	NSFWOverride         *bool  `json:"nsfw_override,omitzero"`
	Flags                int    `json:"flags,omitzero"`
}

// Create creates a channel.
func (m GuildChannelManager) Create(ctx context.Context, options GuildChannelCreateOptions) (*Channel, error) {
	c := m.guild.owner()
	ch, err := c.call[Channel](because(ctx, options.Reason), rest.Ops.CreateGuildChannel, options, m.guild.id())
	if err != nil {
		return nil, err
	}
	if options.RTCRegion != "" { // Fluxer does not take this at once
		if ch, err = ch.SetRTCRegion(ctx, options.RTCRegion, options.Reason); err != nil {
			return nil, err
		}
	}
	c.cache.addChannel(ch)
	if options.Position != nil {
		return ch, ch.SetPosition(ctx, *options.Position, SetChannelPositionOptions{Reason: options.Reason})
	}
	return ch, nil
}

// Fetch returns a channel, from the cache if possible.
func (m GuildChannelManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*Channel, error) {
	if m.guild.owner() == nil {
		return nil, errNoClient
	}
	return m.guild.client.Channels.Fetch(ctx, id, options...)
}

// FetchAll fetches all channels of the guild, without threads.
func (m GuildChannelManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*Channel], error) {
	c := m.guild.owner()
	list, err := c.list[Channel](ctx, rest.Ops.ListGuildChannels, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	if first(options).keeps() {
		c.cache.putChannels(list...)
	}
	return sortChannels(list), nil
}

// Edit changes a channel.
func (m GuildChannelManager) Edit[C ChannelResolvable](ctx context.Context, channel C, options GuildChannelEditOptions) (*Channel, error) {
	return m.guild.owner().channel(idOf(channel), m.guild.id()).Edit(ctx, options)
}

// Delete deletes a channel.
func (m GuildChannelManager) Delete[C ChannelResolvable](ctx context.Context, channel C, reason ...string) error {
	return m.guild.owner().channel(idOf(channel), m.guild.id()).Delete(ctx, reason...)
}

// SetPosition moves a channel within its category, 0 is the top.
func (m GuildChannelManager) SetPosition[C ChannelResolvable](ctx context.Context, channel C, position int, options ...SetChannelPositionOptions) error {
	id, o := idOf(channel), first(options)
	if o.Relative {
		ch, err := m.Fetch(ctx, id)
		if err != nil {
			return err
		}
		siblings := m.Cache.Filter(func(x *Channel) bool {
			return x.ParentID == ch.ParentID && !x.IsThread() && x.IsVoiceBased() == ch.IsVoiceBased()
		})
		position = min(max(slices.IndexFunc(siblings, func(x *Channel) bool { return x.ID == id })+position, 0), max(len(siblings)-1, 0))
	}
	return m.SetPositions(because(ctx, o.Reason), []ChannelPosition{{Channel: id, Position: &position}})
}

// ChannelPosition is where a channel goes.
type ChannelPosition struct {
	Channel         Snowflake  `json:"id"`
	Position        *int       `json:"position,omitzero"`
	Parent          *Snowflake `json:"parent_id,omitzero"`
	LockPermissions bool       `json:"lock_permissions,omitzero"` // only has an effect with another Parent

	PrecedingSibling *Snowflake `json:"preceding_sibling_id,omitzero"` // instead of Position: directly below this one, new(fluxer.Snowflake("")) for the top
}

// SetPositions moves several channels at once.
func (m GuildChannelManager) SetPositions(ctx context.Context, positions []ChannelPosition) error {
	return m.guild.owner().run(ctx, rest.Ops.UpdateGuildChannelPositions, edit{positions}, m.guild.id())
}

// FetchedThreads are threads and the bot's own memberships in them.
type FetchedThreads struct {
	Threads Collection[*Channel]      `json:"threads"`
	Members Collection[*ThreadMember] `json:"members"`
	HasMore bool                      `json:"has_more,omitzero"`
}

func (f *FetchedThreads) bind(c *Client) {
	for _, t := range f.Threads {
		t.bind(c)
		if m := f.Members.Find(func(m *ThreadMember) bool { return m.ThreadID == t.ID }); m != nil {
			t.OwnMember = m
			m.in(t)
		}
	}
}

// FetchActiveThreads fetches all threads and forum posts of the guild that are open.
func (m GuildChannelManager) FetchActiveThreads(ctx context.Context) (*FetchedThreads, error) {
	out, err := m.guild.owner().call[FetchedThreads](ctx, rest.Ops.ListGuildActiveThreads, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	m.guild.client.cache.putChannels(out.Threads...)
	return out, nil
}

// AddFollower sends the messages published in an announcement channel to another channel as well.
func (m GuildChannelManager) AddFollower[C, T ChannelResolvable](ctx context.Context, channel C, target T, reason ...string) (*FollowedChannelData, error) {
	return m.guild.owner().channel(idOf(channel), m.guild.id()).AddFollower(ctx, idOf(target), reason...)
}

// WebhookCreateOptions describe a new webhook.
type WebhookCreateOptions struct {
	Channel Snowflake
	Name    string
	Avatar  string // a file or an address
	Reason  string
}

// CreateWebhook creates a webhook.
func (m GuildChannelManager) CreateWebhook(ctx context.Context, options WebhookCreateOptions) (*Webhook, error) {
	return m.guild.owner().createWebhook(ctx, options.Channel, ChannelWebhookCreateOptions{options.Name, options.Avatar, options.Reason})
}

// FetchWebhooks fetches the webhooks of a channel.
func (m GuildChannelManager) FetchWebhooks[C ChannelResolvable](ctx context.Context, channel C) (Collection[*Webhook], error) {
	return m.guild.owner().list[Webhook](ctx, rest.Ops.ListChannelWebhooks, nil, idOf(channel))
}

// --- client.Channels ---

// ChannelManager is client.Channels.
type ChannelManager struct {
	// Cache are all channels, threads and direct messages the client knows.
	Cache  Cache[*Channel]
	client *Client
}

// Fetch returns a channel or thread, from the cache if possible.
func (m *ChannelManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*Channel, error) {
	o := first(options)
	if ch := m.Cache.Get(id); ch != nil && !o.Force {
		return ch, nil
	}
	ch, err := m.client.call[Channel](ctx, rest.Ops.GetChannel, nil, id)
	if err == nil && o.keeps() {
		m.client.cache.putChannels(ch)
	}
	return ch, err
}

// CreateMessage sends a message to a channel of which you may only have the ID, without fetching it first. See Channel.Send.
func (m *ChannelManager) CreateMessage[C ChannelResolvable, M string | MessageOptions](ctx context.Context, channel C, message M) (*Message, error) {
	return m.client.channel(idOf(channel), "").Send(ctx, message)
}

type allChannels struct{ c *Client }

func (v allChannels) get(id Snowflake) *Channel { return v.c.cache.channel(id) }
func (v allChannels) values() []*Channel        { return v.c.cache.allChannels() }
func (v allChannels) size() int                 { return len(v.values()) }

// --- category.Children ---

// CategoryChildManager is category.Children.
type CategoryChildManager struct {
	// Cache are the channels in the category.
	Cache   Cache[*Channel]
	channel *Channel
}

type childrenOfChannel struct{ ch *Channel }

func (v childrenOfChannel) get(id Snowflake) *Channel {
	if v.ch.client == nil {
		return nil
	}
	if x := v.ch.client.cache.channel(id); x != nil && x.ParentID == v.ch.ID {
		return x
	}
	return nil
}

func (v childrenOfChannel) values() []*Channel {
	if v.ch.client == nil {
		return nil
	}
	return sortChannels(slices.DeleteFunc(v.ch.client.cache.channelsOf(v.ch.GuildID), func(x *Channel) bool { return x.ParentID != v.ch.ID }))
}

func (v childrenOfChannel) size() int { return len(v.values()) }

// Create creates a channel in the category.
func (m CategoryChildManager) Create(ctx context.Context, options GuildChannelCreateOptions) (*Channel, error) {
	if m.channel.owner() == nil {
		return nil, errNoClient
	}
	options.Parent = m.channel.ID
	return m.channel.Guild().Channels.Create(ctx, options)
}

// --- channel.PermissionOverwrites ---

// PermissionOverwrites is what a role or somebody may or may not do in one channel, in addition to what they may do anyway.
type PermissionOverwrites struct {
	ID    Snowflake                 `json:"id"`   // of the role or user
	Type  rest.ChannelOverwriteType `json:"type"` // OverwriteType
	Allow Permissions               `json:"allow"`
	Deny  Permissions               `json:"deny"`

	channel *Channel
}

func (o *PermissionOverwrites) key() Snowflake { return o.ID }

// Edit changes some of these permissions, the others stay.
func (o *PermissionOverwrites) Edit(ctx context.Context, options PermissionOverwriteOptions, reason ...string) error {
	return o.channel.PermissionOverwrites.Edit(ctx, o.ID, options, GuildChannelOverwriteOptions{Type: &o.Type, Reason: first(reason)})
}

// Delete removes them.
func (o *PermissionOverwrites) Delete(ctx context.Context, reason ...string) error {
	return o.channel.PermissionOverwrites.Delete(ctx, o.ID, reason...)
}

// PermissionOverwriteManager is channel.PermissionOverwrites.
type PermissionOverwriteManager struct {
	// Cache is what is set at the moment, by the ID of the role or user.
	Cache   Cache[*PermissionOverwrites]
	channel *Channel
}

type overwritesOfChannel struct{ ch *Channel }

func (v overwritesOfChannel) get(id Snowflake) *PermissionOverwrites {
	return Collection[*PermissionOverwrites](v.ch.Overwrites).Get(id)
}
func (v overwritesOfChannel) values() []*PermissionOverwrites { return slices.Clone(v.ch.Overwrites) }
func (v overwritesOfChannel) size() int                       { return len(v.ch.Overwrites) }

// OverwriteData is what a role or somebody may or may not do in one channel.
type OverwriteData struct {
	ID    Snowflake                 `json:"id"` // of a role or user; the ID of the guild is @everyone
	Type  rest.ChannelOverwriteType `json:"type"`
	Allow Permissions               `json:"allow"`
	Deny  Permissions               `json:"deny"`
}

// PermissionOverwriteOptions say what changes. Combine PermissionFlagsBits with |.
type PermissionOverwriteOptions struct {
	Allow Permissions
	Deny  Permissions
	Unset Permissions // neither allowed nor denied: what the roles say counts again
}

// GuildChannelOverwriteOptions change what Create and Edit do.
type GuildChannelOverwriteOptions struct {
	Type   *rest.ChannelOverwriteType // only needed for an ID that the client does not know
	Reason string
}

// OverwriteResolvable is who the permissions are for: a role, somebody, or an ID.
type OverwriteResolvable interface {
	~string | *Role | *User | *GuildMember
}

func (m PermissionOverwriteManager) kind(ctx context.Context, target any, id Snowflake, o GuildChannelOverwriteOptions) (rest.ChannelOverwriteType, error) {
	switch {
	case o.Type != nil:
		return *o.Type, nil
	case m.Cache.Has(id):
		return m.Cache.Get(id).Type, nil
	}
	switch target.(type) {
	case *User, *GuildMember:
		return OverwriteType.Member, nil
	case *Role:
		return OverwriteType.Role, nil
	}
	g := m.channel.Guild()
	if g == nil {
		return 0, errors.New("fluxer: without a guild, it is not known whether the ID is a role or a member, see GuildChannelOverwriteOptions.Type")
	}
	_, err := g.Roles.Fetch(ctx, id)
	if IsCode(err, rest.CodeUnknownRole) {
		return OverwriteType.Member, nil
	}
	return OverwriteType.Role, err
}

func (m PermissionOverwriteManager) put(ctx context.Context, data OverwriteData, reason string) error {
	body := &rest.PermissionOverwriteCreateRequest{Type: data.Type, Allow: rest.Set(data.Allow), Deny: rest.Set(data.Deny)}
	return m.channel.client.run(because(ctx, reason), rest.Ops.SetChannelPermissionOverwrite, body, m.channel.ID, data.ID)
}

// Create sets the permissions of a role or user in this channel. What was set for them before is gone, see Edit.
func (m PermissionOverwriteManager) Create[T OverwriteResolvable](ctx context.Context, target T, options PermissionOverwriteOptions, more ...GuildChannelOverwriteOptions) error {
	if m.channel.owner() == nil {
		return errNoClient
	}
	id, o := idOf(target), first(more)
	kind, err := m.kind(ctx, target, id, o)
	if err != nil {
		return err
	}
	return m.put(ctx, OverwriteData{id, kind, options.Allow, options.Deny}, o.Reason)
}

// Edit changes some permissions of a role or user in this channel, the others stay as they are.
func (m PermissionOverwriteManager) Edit[T OverwriteResolvable](ctx context.Context, target T, options PermissionOverwriteOptions, more ...GuildChannelOverwriteOptions) error {
	if m.channel.owner() == nil {
		return errNoClient
	}
	id, o := idOf(target), first(more)
	kind, err := m.kind(ctx, target, id, o)
	if err != nil {
		return err
	}
	data := OverwriteData{ID: id, Type: kind}
	now, err := m.channel.client.Channels.Fetch(ctx, m.channel.ID)
	if err != nil {
		return err
	}
	if old := now.PermissionOverwrites.Cache.Get(id); old != nil {
		data.Allow, data.Deny = old.Allow, old.Deny
	}
	data.Allow = data.Allow&^(options.Deny|options.Unset) | options.Allow
	data.Deny = data.Deny&^(options.Allow|options.Unset) | options.Deny
	return m.put(ctx, data, o.Reason)
}

// Set replaces everything that is set for this channel.
func (m PermissionOverwriteManager) Set(ctx context.Context, overwrites []OverwriteData, reason ...string) (*Channel, error) {
	if m.channel.owner() == nil {
		return nil, errNoClient
	}
	return m.channel.Edit(ctx, GuildChannelEditOptions{PermissionOverwrites: append([]OverwriteData{}, overwrites...), Reason: first(reason)})
}

// Delete removes what is set for a role or user in this channel.
func (m PermissionOverwriteManager) Delete[T OverwriteResolvable](ctx context.Context, target T, reason ...string) error {
	return m.channel.owner().run(because(ctx, reason...), rest.Ops.DeleteChannelPermissionOverwrite, nil, m.channel.id(), idOf(target))
}
