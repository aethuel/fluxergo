package fluxer

import (
	"context"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Everything here is for user accounts (ClientOptions.UserAccount), so for apps of your own instead of bots. Whether that is
// allowed depends on the rules of the instance.

// --- Friends ---

// Friend is a friend, an open friend request or a blocked user, see its Type.
type Friend struct {
	ID       Snowflake              `json:"id"`   // of the user
	Type     rest.RelationshipTypes `json:"type"` // RelationshipType
	User     *User                  `json:"user,omitzero"`
	Nickname string                 `json:"nickname,omitzero"` // only you see it
	Since    time.Time              `json:"since,omitzero"`

	ShareVoiceActivity        bool `json:"share_voice_activity,omitzero"` // the friend sees which voice channel you are in
	FriendSharesVoiceActivity bool `json:"friend_shares_voice_activity,omitzero"`
}

func (f *Friend) key() Snowflake { return f.ID }

func (f *Friend) bind(c *Client) {
	f.User = c.adopt(f.User)
}

// FriendManager is client.Friends, for the friends of a user account.
type FriendManager struct{ client *Client }

// FetchAll fetches all friends, requests and blocked users.
func (f *FriendManager) FetchAll(ctx context.Context) (Collection[*Friend], error) {
	return f.client.list[Friend](ctx, rest.Ops.ListUserRelationships, nil)
}

// Add sends a friend request.
func (f *FriendManager) Add[U UserResolvable](ctx context.Context, user U) (*Friend, error) {
	return f.client.call[Friend](ctx, rest.Ops.SendFriendRequest, &rest.FriendRequestCreateRequest{}, idOf(user))
}

// AddByName sends a friend request to a username, or "name#1234" where users have numbers.
func (f *FriendManager) AddByName(ctx context.Context, name string) (*Friend, error) {
	body := &rest.FriendRequestByTagRequest{Username: name}
	if user, number, ok := strings.Cut(name, "#"); ok {
		body.Username, body.Discriminator = user, new(rest.Scalar(number))
	}
	return f.client.call[Friend](ctx, rest.Ops.SendFriendRequestByTag, body)
}

// Accept accepts a friend request.
func (f *FriendManager) Accept[U UserResolvable](ctx context.Context, user U) (*Friend, error) {
	return f.set(ctx, idOf(user), rest.RelationshipTypesInputFriend)
}

// Block blocks a user.
func (f *FriendManager) Block[U UserResolvable](ctx context.Context, user U) (*Friend, error) {
	return f.set(ctx, idOf(user), rest.RelationshipTypesInputBlocked)
}

func (f *FriendManager) set(ctx context.Context, userID Snowflake, to rest.RelationshipTypesInput) (*Friend, error) {
	return f.client.call[Friend](ctx, rest.Ops.AcceptOrUpdateFriendRequest, &rest.RelationshipTypePutRequest{Type: &to}, userID)
}

// Remove ends a friendship, declines or withdraws a request, or unblocks a user.
func (f *FriendManager) Remove[U UserResolvable](ctx context.Context, user U) error {
	return f.client.run(ctx, rest.Ops.RemoveRelationship, nil, idOf(user))
}

// SetNickname gives a friend a name only you see; an empty text removes it.
func (f *FriendManager) SetNickname[U UserResolvable](ctx context.Context, user U, name string) (*Friend, error) {
	body := edit{struct {
		Nickname string `json:"nickname"`
	}{name}}
	return f.client.call[Friend](ctx, rest.Ops.UpdateRelationshipNickname, body, idOf(user))
}

// --- Conversations ---

// FetchDMs fetches the open direct messages and groups.
func (m *ChannelManager) FetchDMs(ctx context.Context) (Collection[*Channel], error) {
	list, err := m.client.list[Channel](ctx, rest.Ops.ListPrivateChannels, nil)
	m.client.cache.putChannels(list...)
	return list, err
}

// CreateGroup opens a group conversation with several friends.
func (m *ChannelManager) CreateGroup(ctx context.Context, userIDs ...Snowflake) (*Channel, error) {
	ch, err := m.client.call[Channel](ctx, rest.Ops.CreatePrivateChannel, &rest.CreatePrivateChannelRequest{Recipients: userIDs})
	if err == nil {
		m.client.cache.addChannel(ch)
	}
	return ch, err
}

// AddRecipient adds a friend to a group conversation.
func (ch *Channel) AddRecipient[U UserResolvable](ctx context.Context, user U) error {
	return ch.client.run(ctx, rest.Ops.AddGroupDMRecipient, nil, ch.ID, idOf(user))
}

// RemoveRecipient removes somebody from a group conversation; with the own ID you leave it.
func (ch *Channel) RemoveRecipient[U UserResolvable](ctx context.Context, user U) error {
	return ch.client.run(ctx, rest.Ops.RemoveGroupDMRecipient, struct{}{}, ch.ID, idOf(user))
}

// --- Notes ---

// FetchNote reads the note you wrote about a user. It is empty without one.
func (m *UserManager) FetchNote[U UserResolvable](ctx context.Context, user U) (string, error) {
	n, err := m.client.call[UserNote](ctx, rest.Ops.GetNoteOnUser, nil, idOf(user))
	switch {
	case IsNotFound(err):
		return "", nil
	case err != nil:
		return "", err
	}
	return n.Note, nil
}

// SetNote writes a note about a user that only you see; an empty text removes it.
func (m *UserManager) SetNote[U UserResolvable](ctx context.Context, user U, note string) error {
	body := edit{struct {
		Note string `json:"note"`
	}{note}}
	return m.client.run(ctx, rest.Ops.SetNoteOnUser, body, idOf(user))
}
