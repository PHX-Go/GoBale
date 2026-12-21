package gobale

import (
	"context"
	"encoding/json"
	"time"
)

// InviteLink decodes both plain string and object forms returned by invite link methods
type InviteLink string

// UnmarshalJSON implements json.Unmarshaler
func (l *InviteLink) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*l = InviteLink(s)
		return nil
	}
	var o struct {
		InviteLink string `json:"invite_link"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	*l = InviteLink(o.InviteLink)
	return nil
}

// String returns the link text
func (l InviteLink) String() string { return string(l) }

// ChatChain groups group and channel administration methods
type ChatChain struct {
	b    *Bot
	ctx  context.Context
	chat any
}

// Chat opens the administration chain of a chat
func (b *Bot) Chat(chat any) *ChatChain { return &ChatChain{b: b, ctx: b.workCtx, chat: chat} }

// Leave makes the bot leave a group or channel
func (b *Bot) Leave(chat any) *Call[bool] { return b.Chat(chat).Leave() }

// Leave makes the bot leave the current group or channel
func (c *Ctx) Leave() *Call[bool] { return c.Chat().Leave() }

func (c *ChatChain) withCtx(ctx context.Context) *ChatChain {
	c.ctx = ctx
	return c
}

func chatCall[T any](c *ChatChain, method string) *Call[T] {
	return newCall[T](c.b, method).Context(c.ctx).Param("chat_id", c.chat)
}

// Ban bans a member
func (c *ChatChain) Ban(userID int64) *Call[bool] {
	return chatCall[bool](c, "banChatMember").Param("user_id", userID)
}

// Unban lifts a ban; the user stays out unless they rejoin through a link
func (c *ChatChain) Unban(userID int64, onlyIfBanned ...bool) *Call[bool] {
	call := chatCall[bool](c, "unbanChatMember").Param("user_id", userID)
	if len(onlyIfBanned) > 0 && onlyIfBanned[0] {
		call.Param("only_if_banned", true)
	}
	return call
}

// Kick removes a member but lets them come back through an invite link
func (c *ChatChain) Kick(userID int64) error {
	if _, err := c.Ban(userID).Go(); err != nil {
		return err
	}
	_, err := c.Unban(userID).Go()
	return err
}

// Leave makes the bot leave the chat
func (c *ChatChain) Leave() *Call[bool] { return chatCall[bool](c, "leaveChat") }

// Info loads full chat information
func (c *ChatChain) Info() *Call[*ChatFullInfo] { return chatCall[*ChatFullInfo](c, "getChat") }

// MembersCount returns the member count
func (c *ChatChain) MembersCount() *Call[int] { return chatCall[int](c, "getChatMembersCount") }

// Member loads one member
func (c *ChatChain) Member(userID int64) *Call[*ChatMember] {
	return chatCall[*ChatMember](c, "getChatMember").Param("user_id", userID)
}

// Admins lists administrators
func (c *ChatChain) Admins() *Call[[]ChatMember] {
	return chatCall[[]ChatMember](c, "getChatAdministrators")
}

// Pin pins a message (earlier pins stay)
func (c *ChatChain) Pin(messageID int64) *Call[bool] {
	return chatCall[bool](c, "pinChatMessage").Param("message_id", messageID)
}

// Unpin unpins a message, or the latest pin when no id is given
func (c *ChatChain) Unpin(messageID ...int64) *Call[bool] {
	call := chatCall[bool](c, "unpinChatMessage")
	if len(messageID) > 0 && messageID[0] != 0 {
		call.Param("message_id", messageID[0])
	}
	return call
}

// UnpinAll clears every pin
func (c *ChatChain) UnpinAll() *Call[bool] { return chatCall[bool](c, "unpinAllChatMessages") }

// Title renames the chat
func (c *ChatChain) Title(t string) *Call[bool] {
	return chatCall[bool](c, "setChatTitle").Param("title", t)
}

// Desc changes the description
func (c *ChatChain) Desc(d string) *Call[bool] {
	return chatCall[bool](c, "setChatDescription").Param("description", d)
}

// DelPhoto removes the chat photo
func (c *ChatChain) DelPhoto() *Call[bool] { return chatCall[bool](c, "deleteChatPhoto") }

// NewInvite creates a fresh invite link
func (c *ChatChain) NewInvite() *Call[InviteLink] {
	return chatCall[InviteLink](c, "createChatInviteLink")
}

// ExportInvite renews the primary invite link
func (c *ChatChain) ExportInvite() *Call[InviteLink] {
	return chatCall[InviteLink](c, "exportChatInviteLink")
}

// RevokeInvite revokes a link and returns the replacement
func (c *ChatChain) RevokeInvite(link string) *Call[InviteLink] {
	return chatCall[InviteLink](c, "revokeChatInviteLink").Param("invite_link", link)
}

// PromoteChain grants or revokes administrator rights
type PromoteChain struct {
	c      *ChatChain
	userID int64
	perms  map[string]bool
}

// Promote opens the promotion chain; calling Go without permissions demotes nothing, use Demote for that
func (c *ChatChain) Promote(userID int64) *PromoteChain {
	return &PromoteChain{c: c, userID: userID, perms: map[string]bool{}}
}

func (p *PromoteChain) set(k string, v bool) *PromoteChain {
	p.perms[k] = v
	return p
}

// ChangeInfo toggles the right to edit chat info
func (p *PromoteChain) ChangeInfo(v bool) *PromoteChain { return p.set("can_change_info", v) }

// PostMessages toggles posting in channels
func (p *PromoteChain) PostMessages(v bool) *PromoteChain { return p.set("can_post_messages", v) }

// EditMessages toggles editing others' messages in channels
func (p *PromoteChain) EditMessages(v bool) *PromoteChain { return p.set("can_edit_messages", v) }

// DeleteMessages toggles deleting messages
func (p *PromoteChain) DeleteMessages(v bool) *PromoteChain { return p.set("can_delete_messages", v) }

// ManageVideoChats toggles video chat management
func (p *PromoteChain) ManageVideoChats(v bool) *PromoteChain {
	return p.set("can_manage_video_chats", v)
}

// InviteUsers toggles inviting members
func (p *PromoteChain) InviteUsers(v bool) *PromoteChain { return p.set("can_invite_users", v) }

// RestrictMembers toggles removing members
func (p *PromoteChain) RestrictMembers(v bool) *PromoteChain {
	return p.set("can_restrict_members", v)
}

// All grants every right
func (p *PromoteChain) All() *PromoteChain {
	for _, k := range []string{"can_change_info", "can_delete_messages", "can_manage_video_chats", "can_invite_users", "can_restrict_members"} {
		p.perms[k] = true
	}
	return p
}

// Go sends the promotion; unspecified rights stay untouched
func (p *PromoteChain) Go() (bool, error) {
	call := chatCall[bool](p.c, "promoteChatMember").Param("user_id", p.userID)
	for k, v := range p.perms {
		call.Param(k, v)
	}
	return call.Go()
}

// Demote removes every administrator right
func (c *ChatChain) Demote(userID int64) (bool, error) {
	p := c.Promote(userID)
	for _, k := range []string{"can_change_info", "can_post_messages", "can_edit_messages", "can_delete_messages", "can_manage_video_chats", "can_invite_users", "can_restrict_members"} {
		p.perms[k] = false
	}
	return p.Go()
}

type adminKey struct{ chat, user int64 }
type adminVal struct {
	ok    bool
	until time.Time
}

// IsAdmin tells whether a user owns or administers a chat; results are cached for 30 seconds
func (b *Bot) IsAdmin(ctx context.Context, chat, user int64) (bool, error) {
	k := adminKey{chat, user}
	if v, ok := b.adminCache.Load(k); ok {
		if av := v.(adminVal); time.Now().Before(av.until) {
			return av.ok, nil
		}
	}
	m, err := b.Chat(chat).withCtx(ctx).Member(user).Go()
	if err != nil {
		return false, err
	}
	ok := m.IsAdmin()
	b.adminCache.Store(k, adminVal{ok: ok, until: time.Now().Add(30 * time.Second)})
	if b.adminStores.Add(1)%512 == 0 {
		b.sweepAdminCache()
	}
	return ok, nil
}

// sweepAdminCache drops expired entries so large bots do not grow the cache forever
func (b *Bot) sweepAdminCache() {
	now := time.Now()
	b.adminCache.Range(func(k, v any) bool {
		if now.After(v.(adminVal).until) {
			b.adminCache.Delete(k)
		}
		return true
	})
}
