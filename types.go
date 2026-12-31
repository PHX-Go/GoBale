package gobale

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Chat types
const (
	ChatPrivate = "private"
	ChatGroup   = "group"
	ChatChannel = "channel"
)

// Member statuses
const (
	StatusCreator       = "creator"
	StatusAdministrator = "administrator"
	StatusMember        = "member"
	StatusRestricted    = "restricted"
)

// Transaction statuses returned by inquireTransaction
const (
	TxPending  = "pending"
	TxPaid     = "paid"
	TxFailed   = "failed"
	TxRejected = "rejected"

	TxRefunded          = "refunded"
	TxPartiallyRefunded = "partially_refunded"
)

// Message entity types
const (
	EntityMention    = "mention"
	EntityBotCommand = "bot_command"
)

// Update is a single incoming event
type Update struct {
	UpdateID         int64             `json:"update_id"`
	Message          *Message          `json:"message,omitempty"`
	EditedMessage    *Message          `json:"edited_message,omitempty"`
	CallbackQuery    *CallbackQuery    `json:"callback_query,omitempty"`
	PreCheckoutQuery *PreCheckoutQuery `json:"pre_checkout_query,omitempty"`
}

// User is a Bale user or bot
type User struct {
	ID                        int64  `json:"id"`
	IsBot                     bool   `json:"is_bot"`
	FirstName                 string `json:"first_name"`
	LastName                  string `json:"last_name,omitempty"`
	Username                  string `json:"username,omitempty"`
	LanguageCode              string `json:"language_code,omitempty"`
	HasMainWebApp             bool   `json:"has_main_web_app,omitempty"`
	HasTopicsEnabled          bool   `json:"has_topics_enabled,omitempty"`
	AllowsUsersToCreateTopics bool   `json:"allows_users_to_create_topics,omitempty"`
	CanJoinGroups             bool   `json:"can_join_groups,omitempty"`
}

// FullName joins first and last name
func (u *User) FullName() string {
	if u == nil {
		return ""
	}
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// Mention renders a clickable Bale mention for the user
func (u *User) Mention() string {
	if u == nil {
		return ""
	}
	return Mention(u.FullName(), u.ID)
}

// Chat is a conversation
type Chat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title,omitempty"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`
}

// ChatPhoto holds chat avatar file ids
type ChatPhoto struct {
	SmallFileID       string `json:"small_file_id"`
	SmallFileUniqueID string `json:"small_file_unique_id"`
	BigFileID         string `json:"big_file_id"`
	BigFileUniqueID   string `json:"big_file_unique_id"`
}

// ChatFullInfo is returned by getChat
type ChatFullInfo struct {
	Chat
	Photo        *ChatPhoto `json:"photo,omitempty"`
	Bio          string     `json:"bio,omitempty"`
	Description  string     `json:"description,omitempty"`
	InviteLink   string     `json:"invite_link,omitempty"`
	LinkedChatID string     `json:"linked_chat_id,omitempty"`
}

// MessageEntity marks a mention or bot command inside text (offset and length are in UTF-16 code units)
type MessageEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// PhotoSize is one size of a photo or thumbnail
type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Animation is a gif or silent mp4
type Animation struct {
	FileID       string     `json:"file_id"`
	FileUniqueID string     `json:"file_unique_id"`
	Width        int        `json:"width"`
	Height       int        `json:"height"`
	Duration     int        `json:"duration"`
	Thumbnail    *PhotoSize `json:"thumbnail,omitempty"`
	FileName     string     `json:"file_name,omitempty"`
	MimeType     string     `json:"mime_type,omitempty"`
	FileSize     int64      `json:"file_size,omitempty"`
}

// Audio is a music file
type Audio struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	Title        string `json:"title,omitempty"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Document is a general file
type Document struct {
	FileID       string     `json:"file_id"`
	FileUniqueID string     `json:"file_unique_id"`
	Thumbnail    *PhotoSize `json:"thumbnail,omitempty"`
	FileName     string     `json:"file_name,omitempty"`
	MimeType     string     `json:"mime_type,omitempty"`
	FileSize     int64      `json:"file_size,omitempty"`
}

// Video is a video file
type Video struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Voice is a voice note
type Voice struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
}

// Sticker is a sticker message payload
type Sticker struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Type         string `json:"type,omitempty"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// StickerSet represents a sticker pack
type StickerSet struct {
	Name      string     `json:"name"`
	Title     string     `json:"title"`
	Stickers  []Sticker  `json:"stickers"`
	Thumbnail *PhotoSize `json:"thumbnail,omitempty"`
}

// Contact is a shared phone contact
type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name,omitempty"`
	UserID      int64  `json:"user_id,omitempty"`
}

// Location is a map point
type Location struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}

// Invoice is a payment request message payload
type Invoice struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	TotalAmount int64  `json:"total_amount"`
}

// SuccessfulPayment is the receipt of a finished wallet payment
type SuccessfulPayment struct {
	Currency                string `json:"currency"`
	TotalAmount             int64  `json:"total_amount"`
	InvoicePayload          string `json:"invoice_payload"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string `json:"provider_payment_charge_id"`
}

// WebAppData is data sent from a mini app through sendData
type WebAppData struct {
	Data string `json:"data"`
}

// ForumTopicCreated is the service message of a new topic
type ForumTopicCreated struct {
	Name string `json:"name,omitempty"`
}

// ForumTopic is a topic in a private chat with the bot
type ForumTopic struct {
	MessageThreadID int64  `json:"message_thread_id"`
	Name            string `json:"name"`
}

// Message is a chat message
type Message struct {
	MessageID         int64                 `json:"message_id"`
	MessageThreadID   int64                 `json:"message_thread_id,omitempty"`
	From              *User                 `json:"from,omitempty"`
	Date              int64                 `json:"date"`
	Chat              Chat                  `json:"chat"`
	SenderChat        *Chat                 `json:"sender_chat,omitempty"`
	ForwardFrom       *User                 `json:"forward_from,omitempty"`
	ForwardFromChat   *Chat                 `json:"forward_from_chat,omitempty"`
	ForwardFromMsgID  int64                 `json:"forward_from_message_id,omitempty"`
	ForwardDate       int64                 `json:"forward_date,omitempty"`
	ReplyToMessage    *Message              `json:"reply_to_message,omitempty"`
	EditDate          int64                 `json:"edit_date,omitempty"`
	MediaGroupID      string                `json:"media_group_id,omitempty"`
	Text              string                `json:"text,omitempty"`
	Entities          []MessageEntity       `json:"entities,omitempty"`
	Animation         *Animation            `json:"animation,omitempty"`
	Audio             *Audio                `json:"audio,omitempty"`
	Document          *Document             `json:"document,omitempty"`
	Photo             []PhotoSize           `json:"photo,omitempty"`
	Sticker           *Sticker              `json:"sticker,omitempty"`
	Video             *Video                `json:"video,omitempty"`
	Voice             *Voice                `json:"voice,omitempty"`
	Caption           string                `json:"caption,omitempty"`
	CaptionEntities   []MessageEntity       `json:"caption_entities,omitempty"`
	Contact           *Contact              `json:"contact,omitempty"`
	Location          *Location             `json:"location,omitempty"`
	NewChatMembers    []User                `json:"new_chat_members,omitempty"`
	LeftChatMember    *User                 `json:"left_chat_member,omitempty"`
	Invoice           *Invoice              `json:"invoice,omitempty"`
	SuccessfulPayment *SuccessfulPayment    `json:"successful_payment,omitempty"`
	WebAppData        *WebAppData           `json:"web_app_data,omitempty"`
	ReplyMarkup       *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
	ForumTopicCreated *ForumTopicCreated    `json:"forum_topic_created,omitempty"`
}

// Kind classifies what a message carries
type Kind string

// Message kinds
const (
	KindText      Kind = "text"
	KindPhoto     Kind = "photo"
	KindVideo     Kind = "video"
	KindAudio     Kind = "audio"
	KindVoice     Kind = "voice"
	KindDocument  Kind = "document"
	KindAnimation Kind = "animation"
	KindSticker   Kind = "sticker"
	KindContact   Kind = "contact"
	KindLocation  Kind = "location"
	KindInvoice   Kind = "invoice"
	KindPayment   Kind = "payment"
	KindWebApp    Kind = "web_app_data"
	KindJoin      Kind = "join"
	KindLeave     Kind = "leave"
	KindTopic     Kind = "topic"
	KindOther     Kind = "other"
)

// Kind returns the dominant content kind of the message
func (m *Message) Kind() Kind {
	switch {
	case m == nil:
		return KindOther
	case len(m.NewChatMembers) > 0:
		return KindJoin
	case m.LeftChatMember != nil:
		return KindLeave
	case m.SuccessfulPayment != nil:
		return KindPayment
	case m.WebAppData != nil:
		return KindWebApp
	case m.ForumTopicCreated != nil:
		return KindTopic
	case m.Animation != nil:
		return KindAnimation
	case len(m.Photo) > 0:
		return KindPhoto
	case m.Video != nil:
		return KindVideo
	case m.Audio != nil:
		return KindAudio
	case m.Voice != nil:
		return KindVoice
	case m.Document != nil:
		return KindDocument
	case m.Sticker != nil:
		return KindSticker
	case m.Contact != nil:
		return KindContact
	case m.Location != nil:
		return KindLocation
	case m.Invoice != nil:
		return KindInvoice
	case m.Text != "":
		return KindText
	}
	return KindOther
}

// Content returns the text or the caption of the message
func (m *Message) Content() string {
	if m == nil {
		return ""
	}
	if m.Text != "" {
		return m.Text
	}
	return m.Caption
}

// ContentEntities returns Entities for text messages and CaptionEntities for media captions
func (m *Message) ContentEntities() []MessageEntity {
	if m == nil {
		return nil
	}
	if m.Text != "" {
		return m.Entities
	}
	return m.CaptionEntities
}

// EntityText extracts the substring of Content() covered by e, converting UTF-16 offsets safely
func (m *Message) EntityText(e MessageEntity) string {
	return utf16Slice(m.Content(), e.Offset, e.Length)
}

// EntitiesOf returns all extracted substrings of Content() matching entityType
func (m *Message) EntitiesOf(entityType string) []string {
	var out []string
	for _, e := range m.ContentEntities() {
		if e.Type == entityType {
			if txt := m.EntityText(e); txt != "" {
				out = append(out, txt)
			}
		}
	}
	return out
}

// Mentions returns all @username mentions present in the message
func (m *Message) Mentions() []string { return m.EntitiesOf(EntityMention) }

// Commands returns all /command entities present in the message
func (m *Message) Commands() []string { return m.EntitiesOf(EntityBotCommand) }

func utf16Slice(s string, offset, length int) string {
	if s == "" || offset < 0 || length <= 0 {
		return ""
	}
	end := offset + length
	startByte, endByte := -1, -1
	pos := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if pos == offset {
			startByte = i
		}
		if pos == end {
			endByte = i
			break
		}
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		pos += n
		if startByte < 0 && pos > offset {
			startByte = i
		}
		i += w
		if endByte < 0 && pos >= end {
			endByte = i
			break
		}
	}
	if startByte < 0 {
		return ""
	}
	if endByte < 0 {
		endByte = len(s)
	}
	return s[startByte:endByte]
}

// MessageID wraps the id returned by copyMessage
type MessageID struct {
	MessageID int64 `json:"message_id"`
}

// CallbackQuery is raised when an inline button is pressed
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data,omitempty"`
}

// PreCheckoutQuery asks the bot to confirm a wallet payment
type PreCheckoutQuery struct {
	ID             string `json:"id"`
	From           User   `json:"from"`
	Currency       string `json:"currency"`
	TotalAmount    int64  `json:"total_amount"`
	InvoicePayload string `json:"invoice_payload"`
}

// File is a downloadable file descriptor
type File struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileSize     int64  `json:"file_size,omitempty"`
	FilePath     string `json:"file_path,omitempty"`
}

// ChatMember merges all member kinds into one struct
type ChatMember struct {
	Status string `json:"status"`
	User   User   `json:"user"`

	CanDeleteMessages   bool `json:"can_delete_messages,omitempty"`
	CanManageVideoChats bool `json:"can_manage_video_chats,omitempty"`
	CanRestrictMembers  bool `json:"can_restrict_members,omitempty"`
	CanPromoteMembers   bool `json:"can_promote_members,omitempty"`
	CanChangeInfo       bool `json:"can_change_info,omitempty"`
	CanInviteUsers      bool `json:"can_invite_users,omitempty"`
	CanPostStories      bool `json:"can_post_stories,omitempty"`
	CanPostMessages     bool `json:"can_post_messages,omitempty"`
	CanEditMessages     bool `json:"can_edit_messages,omitempty"`
	CanPinMessages      bool `json:"can_pin_messages,omitempty"`

	IsMember         bool `json:"is_member,omitempty"`
	CanSendMessages  bool `json:"can_send_messages,omitempty"`
	CanSendAudios    bool `json:"can_send_audios,omitempty"`
	CanSendDocuments bool `json:"can_send_documents,omitempty"`
	CanSendPhotos    bool `json:"can_send_photos,omitempty"`
	CanSendVideos    bool `json:"can_send_videos,omitempty"`
}

// IsAdmin reports whether the member is the owner or an administrator
func (m *ChatMember) IsAdmin() bool {
	return m != nil && (m.Status == StatusCreator || m.Status == StatusAdministrator)
}

// BotCommand is one entry of the bot command menu
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// WebhookInfo describes the active webhook
type WebhookInfo struct {
	URL string `json:"url"`
}

// LabeledPrice is one line of an invoice in IRR
type LabeledPrice struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
}

// Transaction is returned by inquireTransaction
type Transaction struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	UserID    int64  `json:"userID"`
	Amount    int64  `json:"amount"`
	CreatedAt int64  `json:"createdAt"`

	ProviderPaymentChargeID string `json:"provider_payment_charge_id,omitempty"`
}

// BotName is returned by getMyName
type BotName struct {
	Name string `json:"name"`
}

// BotDescription is returned by getMyDescription (the welcome text of an empty chat)
type BotDescription struct {
	Description string `json:"description"`
}

// BotShortDescription is returned by getMyShortDescription (shown on the profile page)
type BotShortDescription struct {
	ShortDescription string `json:"short_description"`
}
