package gobale

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MaxTextLength is the Bale text limit; longer texts are split automatically
const MaxTextLength = 4096

type sendKind uint8

const (
	kindNone sendKind = iota
	kindText
	kindPhoto
	kindAudio
	kindDocument
	kindVideo
	kindVoice
	kindAnimation
	kindSticker
	kindLocation
	kindContact
	kindForward
	kindCopy
)

// SendChain composes and sends one message
type SendChain struct {
	b    *Bot
	ctx  context.Context
	c    *Ctx
	chat any

	kind    sendKind
	text    string
	file    any
	caption string
	replyTo int64
	thread  int64

	inline   *InlineKeyboardMarkup
	reply    *ReplyKeyboardMarkup
	markup   any
	lat, lon float64
	accuracy float64
	phone    string
	first    string
	last     string
	fromChat any
	fromID   int64

	temp     time.Duration
	business bool
	err      error
}

// Send opens a send chain towards any chat id or @channelusername
func (b *Bot) Send(chat any) *SendChain {
	return &SendChain{b: b, ctx: b.workCtx, chat: chat}
}

// Send opens a send chain towards the current chat
func (c *Ctx) Send() *SendChain {
	return &SendChain{b: c.Bot, ctx: c.ctx, c: c, chat: c.ChatID()}
}

// Reply opens a send chain that replies to the current message
func (c *Ctx) Reply() *SendChain {
	s := c.Send()
	if c.Message != nil {
		s.replyTo = c.Message.MessageID
		if c.Message.MessageThreadID != 0 {
			s.thread = c.Message.MessageThreadID
		}
	}
	return s
}

// ReplyText replies with plain text
func (c *Ctx) ReplyText(text string) (*Message, error) { return c.Reply().Text(text).Go() }

// SendText sends plain text to the current chat
func (c *Ctx) SendText(text string) (*Message, error) { return c.Send().Text(text).Go() }

// Context overrides the request context
func (s *SendChain) Context(ctx context.Context) *SendChain {
	s.ctx = ctx
	return s
}

// Text sets the message text
func (s *SendChain) Text(t string) *SendChain {
	s.setKind(kindText)
	s.text = t
	return s
}

// Textf sets formatted message text
func (s *SendChain) Textf(format string, a ...any) *SendChain {
	return s.Text(fmt.Sprintf(format, a...))
}

func (s *SendChain) media(k sendKind, f any) *SendChain {
	s.setKind(k)
	s.file = f
	return s
}

// Photo sends an image: file_id, URL or InputFile (use FilePath to upload a local file)
func (s *SendChain) Photo(f any) *SendChain { return s.media(kindPhoto, f) }

// Audio sends a music file (mp3 or m4a)
func (s *SendChain) Audio(f any) *SendChain { return s.media(kindAudio, f) }

// Doc sends a general file
func (s *SendChain) Doc(f any) *SendChain { return s.media(kindDocument, f) }

// Video sends an mp4 video
func (s *SendChain) Video(f any) *SendChain { return s.media(kindVideo, f) }

// Voice sends a voice note (ogg, up to 1MB by URL)
func (s *SendChain) Voice(f any) *SendChain { return s.media(kindVoice, f) }

// Anim sends a gif or silent mp4
func (s *SendChain) Anim(f any) *SendChain { return s.media(kindAnimation, f) }

// Sticker sends a static or animated (.tgs) sticker by file_id or upload; stickers have no caption
func (s *SendChain) Sticker(f any) *SendChain { return s.media(kindSticker, f) }

// Location sends a map point
func (s *SendChain) Location(lat, lon float64) *SendChain {
	s.setKind(kindLocation)
	s.lat, s.lon = lat, lon
	return s
}

// Accuracy sets the location uncertainty radius in meters (0-1500)
func (s *SendChain) Accuracy(m float64) *SendChain {
	s.accuracy = m
	return s
}

// Contact sends a phone contact
func (s *SendChain) Contact(phone, firstName, lastName string) *SendChain {
	s.setKind(kindContact)
	s.phone, s.first, s.last = phone, firstName, lastName
	return s
}

// Forward forwards a message into the target chat
func (s *SendChain) Forward(fromChat any, messageID int64) *SendChain {
	s.setKind(kindForward)
	s.fromChat, s.fromID = fromChat, messageID
	return s
}

// Copy copies a message without a forward header
func (s *SendChain) Copy(fromChat any, messageID int64) *SendChain {
	s.setKind(kindCopy)
	s.fromChat, s.fromID = fromChat, messageID
	return s
}

// Caption sets the caption of a media message
func (s *SendChain) Caption(c string) *SendChain {
	s.caption = c
	return s
}

// ReplyTo replies to a message id
func (s *SendChain) ReplyTo(id int64) *SendChain {
	s.replyTo = id
	return s
}

// Thread sends into a topic of a private chat
func (s *SendChain) Thread(id int64) *SendChain {
	s.thread = id
	return s
}

// Markup attaches any keyboard markup explicitly
func (s *SendChain) Markup(m any) *SendChain {
	s.markup = m
	return s
}

// RemoveMenu removes the custom reply keyboard
func (s *SendChain) RemoveMenu() *SendChain {
	s.markup = NewReplyKeyboardRemove()
	return s
}

// Buttons appends one inline row: label,data string pairs, Btn() builders or ready buttons
func (s *SendChain) Buttons(items ...any) *SendChain {
	row := toInlineRow(items)
	if len(row) == 0 {
		return s
	}
	if s.inline == nil {
		s.inline = &InlineKeyboardMarkup{}
	}
	s.inline.InlineKeyboard = append(s.inline.InlineKeyboard, row)
	return s
}

// Grid appends inline buttons in rows of cols
func (s *SendChain) Grid(cols int, items ...any) *SendChain {
	for _, row := range chunkInline(toInlineRow(items), cols) {
		if s.inline == nil {
			s.inline = &InlineKeyboardMarkup{}
		}
		s.inline.InlineKeyboard = append(s.inline.InlineKeyboard, row)
	}
	return s
}

// Confirm appends a yes/no row with success and danger colors
func (s *SendChain) Confirm(yesData, noData string) *SendChain {
	return s.Buttons(Btn("✅ تأیید").Data(yesData).Success(), Btn("❌ لغو").Data(noData).Danger())
}

// ReplyMenu appends one reply keyboard row
func (s *SendChain) ReplyMenu(items ...any) *SendChain {
	row := toReplyRow(items)
	if len(row) == 0 {
		return s
	}
	if s.reply == nil {
		s.reply = &ReplyKeyboardMarkup{}
	}
	s.reply.Keyboard = append(s.reply.Keyboard, row)
	return s
}

// ReplyGrid appends reply keyboard buttons in rows of cols
func (s *SendChain) ReplyGrid(cols int, items ...any) *SendChain {
	row := toReplyRow(items)
	if s.reply == nil {
		s.reply = &ReplyKeyboardMarkup{}
	}
	for len(row) > 0 {
		n := min(cols, len(row))
		s.reply.Keyboard = append(s.reply.Keyboard, row[:n])
		row = row[n:]
	}
	return s
}

// Temp deletes the message after d
func (s *SendChain) Temp(d time.Duration) *SendChain {
	s.temp = d
	return s
}

// Business sends through the business API (private chats, file_id media only)
func (s *SendChain) Business() *SendChain {
	s.business = true
	return s
}

var kindNames = map[sendKind]string{
	kindText: "Text", kindPhoto: "Photo", kindAudio: "Audio", kindDocument: "Doc", kindVideo: "Video",
	kindVoice: "Voice", kindAnimation: "Anim", kindSticker: "Sticker", kindLocation: "Location", kindContact: "Contact",
	kindForward: "Forward", kindCopy: "Copy",
}

// setKind records the content kind and flags a second, different kind as a programming error
func (s *SendChain) setKind(k sendKind) {
	if s.kind != kindNone && s.kind != k && s.err == nil {
		s.err = fmt.Errorf("%w: %s() called after %s()", ErrConflictingContent, kindNames[k], kindNames[s.kind])
	}
	s.kind = k
}

func (s *SendChain) isMedia() bool {
	switch s.kind {
	case kindPhoto, kindAudio, kindDocument, kindVideo, kindVoice, kindAnimation:
		return true
	}
	return false
}

func (s *SendChain) finalMarkup() any {
	switch {
	case s.markup != nil:
		return s.markup
	case s.inline != nil:
		return s.inline
	case s.reply != nil:
		return s.reply
	}
	return nil
}

func (s *SendChain) base(chat any) map[string]any {
	p := map[string]any{"chat_id": chat}
	if s.replyTo != 0 {
		p["reply_to_message_id"] = s.replyTo
	}
	if s.thread != 0 {
		p["message_thread_id"] = s.thread
	}
	return p
}

func (s *SendChain) call(method string, p map[string]any, out any) error {
	return s.b.tr.call(s.ctx, method, p, s.business, out)
}

// Go sends the message; long texts are split and the last part is returned
func (s *SendChain) Go() (*Message, error) {
	if s.err != nil {
		return nil, s.err
	}
	chat, err := resolveChat(s.chat)
	if err != nil {
		return nil, err
	}
	if s.caption != "" && !s.isMedia() {
		return nil, ErrCaptionNeedsMedia
	}
	kbs := 0
	for _, has := range []bool{s.markup != nil, s.inline != nil, s.reply != nil} {
		if has {
			kbs++
		}
	}
	if kbs > 1 {
		return nil, ErrConflictingKeyboards
	}
	markup := s.finalMarkup()
	if err := validateMarkup(markup); err != nil {
		return nil, err
	}
	if s.business {
		if err := s.checkBusiness(chat); err != nil {
			return nil, err
		}
	}

	var msg *Message
	switch s.kind {
	case kindText:
		msg, err = s.sendText(chat, markup)
	case kindPhoto:
		msg, err = s.sendFile("sendPhoto", "photo", chat, markup, MaxPhotoUpload)
	case kindAudio:
		msg, err = s.sendFile("sendAudio", "audio", chat, markup, MaxFileUpload)
	case kindDocument:
		msg, err = s.sendFile("sendDocument", "document", chat, markup, MaxFileUpload)
	case kindVideo:
		msg, err = s.sendFile("sendVideo", "video", chat, markup, MaxFileUpload)
	case kindVoice:
		msg, err = s.sendFile("sendVoice", "voice", chat, markup, MaxFileUpload)
	case kindAnimation:
		msg, err = s.sendFile("sendAnimation", "animation", chat, markup, MaxFileUpload)
	case kindSticker:
		msg, err = s.sendFile("sendSticker", "sticker", chat, markup, MaxFileUpload)
	case kindLocation:
		if s.lat < -90 || s.lat > 90 || s.lon < -180 || s.lon > 180 || s.accuracy < 0 || s.accuracy > 1500 {
			return nil, fmt.Errorf("%w: lat %v lon %v accuracy %v (lat -90..90, lon -180..180, accuracy 0..1500)", ErrInvalidLocation, s.lat, s.lon, s.accuracy)
		}
		p := s.base(chat)
		p["latitude"], p["longitude"] = s.lat, s.lon
		if s.accuracy > 0 {
			p["horizontal_accuracy"] = s.accuracy
		}
		if markup != nil {
			p["reply_markup"] = markup
		}
		msg = &Message{}
		err = s.call("sendLocation", p, msg)
	case kindContact:
		if strings.TrimSpace(s.phone) == "" || strings.TrimSpace(s.first) == "" {
			return nil, fmt.Errorf("%w: phone number and first name are required", ErrInvalidContact)
		}
		p := s.base(chat)
		p["phone_number"], p["first_name"] = s.phone, s.first
		if s.last != "" {
			p["last_name"] = s.last
		}
		if markup != nil {
			p["reply_markup"] = markup
		}
		msg = &Message{}
		err = s.call("sendContact", p, msg)
	case kindForward:
		from, ferr := resolveChat(s.fromChat)
		if ferr != nil {
			return nil, ferr
		}
		msg = &Message{}
		err = s.call("forwardMessage", map[string]any{"chat_id": chat, "from_chat_id": from, "message_id": s.fromID}, msg)
	case kindCopy:
		from, ferr := resolveChat(s.fromChat)
		if ferr != nil {
			return nil, ferr
		}
		var id MessageID
		err = s.call("copyMessage", map[string]any{"chat_id": chat, "from_chat_id": from, "message_id": s.fromID}, &id)
		msg = &Message{MessageID: id.MessageID}
	default:
		return nil, ErrEmptyMessage
	}
	if err != nil {
		return nil, err
	}
	if s.temp > 0 && msg != nil && msg.MessageID != 0 {
		id, d, b := msg.MessageID, s.temp, s.b
		b.after(d, func() { _, _ = b.Delete(chat, id).Go() })
	}
	return msg, nil
}

func (s *SendChain) checkBusiness(chat any) error {
	if _, ok := chat.(int64); !ok {
		return ErrBusinessUnsupported
	}
	switch s.kind {
	case kindText, kindForward:
		return nil
	case kindPhoto, kindVideo, kindAudio, kindDocument:
		f, err := toInputFile(s.file)
		if err != nil || f.kind != fileID {
			return ErrBusinessUnsupported
		}
		return nil
	}
	return ErrBusinessUnsupported
}

func (s *SendChain) sendText(chat any, markup any) (*Message, error) {
	text := s.b.expand(s.text)
	if strings.TrimSpace(text) == "" {
		return nil, ErrEmptyMessage
	}
	parts := splitText(text, MaxTextLength)
	var last *Message
	for i, part := range parts {
		p := s.base(chat)
		p["text"] = part
		// keyboard belongs to the final chunk so buttons sit under the end of the text
		if markup != nil && i == len(parts)-1 {
			p["reply_markup"] = markup
		}
		if i > 0 {
			delete(p, "reply_to_message_id")
		}
		m := &Message{}
		if err := s.call("sendMessage", p, m); err != nil {
			return last, err
		}
		last = m
	}
	return last, nil
}

func (s *SendChain) sendFile(method, field string, chat any, markup any, limit int64) (*Message, error) {
	f, err := toInputFile(s.file)
	if err != nil {
		return nil, err
	}
	if err := f.checkSize(limit); err != nil {
		return nil, err
	}
	caption := s.b.expand(s.caption)
	if len([]rune(caption)) > 4096 {
		return nil, ErrCaptionTooLong
	}
	p := s.base(chat)
	p[field] = f.param()
	if caption != "" {
		p["caption"] = caption
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	m := &Message{}
	if err := s.call(method, p, m); err != nil {
		return nil, err
	}
	return m, nil
}

// splitText cuts text into chunks of at most limit runes, preferring line and word boundaries
func splitText(text string, limit int) []string {
	r := []rune(text)
	if len(r) <= limit {
		return []string{text}
	}
	var out []string
	for len(r) > limit {
		cut := limit
		for i := limit; i > limit/2; i-- {
			if r[i-1] == '\n' {
				cut = i
				break
			}
		}
		if cut == limit {
			for i := limit; i > limit/2; i-- {
				if r[i-1] == ' ' {
					cut = i
					break
				}
			}
		}
		out = append(out, string(r[:cut]))
		r = r[cut:]
	}
	if len(r) > 0 {
		out = append(out, string(r))
	}
	return out
}

// resolveChat normalizes chat ids: numbers, numeric strings and @usernames
func resolveChat(chat any) (any, error) {
	switch v := chat.(type) {
	case nil:
		return nil, ErrNoChat
	case int64:
		if v == 0 {
			return nil, ErrNoChat
		}
		return v, nil
	case int:
		if v == 0 {
			return nil, ErrNoChat
		}
		return int64(v), nil
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, ErrNoChat
		}
		var n int64
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && fmt.Sprint(n) == v {
			return n, nil
		}
		if !strings.HasPrefix(v, "@") {
			v = "@" + v
		}
		return v, nil
	}
	return nil, fmt.Errorf("gobale: unsupported chat type %T", chat)
}

// Chat actions for sendChatAction
const (
	ActionTyping        = "typing"
	ActionUploadPhoto   = "upload_photo"
	ActionRecordVideo   = "record_video"
	ActionUploadVideo   = "upload_video"
	ActionRecordVoice   = "record_voice"
	ActionUploadVoice   = "upload_voice"
	ActionChooseSticker = "choose_sticker"
)

// Action shows a chat action such as typing for a few seconds
func (c *Ctx) Action(action string) {
	if id := c.ChatID(); id != 0 {
		_, _ = c.Bot.ChatAction(id, action).Context(c.ctx).Go()
	}
}

// KeepAction shows a chat action immediately and refreshes it every 4.5 seconds until stop is called or the handler context ends
func (c *Ctx) KeepAction(action string) (stop func()) {
	id := c.ChatID()
	if id == 0 {
		return func() {}
	}
	ctx, cancel := context.WithCancel(c.ctx)
	var once sync.Once
	stop = func() { once.Do(cancel) }
	_, _ = c.Bot.ChatAction(id, action).Context(ctx).Go()
	c.Bot.Go(func() {
		t := time.NewTicker(4500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := c.Bot.ChatAction(id, action).Context(ctx).Go(); err != nil {
					return
				}
			}
		}
	})
	return stop
}

// KeepTyping shows the typing indicator continuously until stop is called or the handler ends
func (c *Ctx) KeepTyping() (stop func()) { return c.KeepAction(ActionTyping) }

// WithAction runs fn while keeping a chat action visible
func (c *Ctx) WithAction(action string, fn func()) {
	stop := c.KeepAction(action)
	defer stop()
	fn()
}

// WithTyping runs fn while keeping the typing indicator visible
func (c *Ctx) WithTyping(fn func()) { c.WithAction(ActionTyping, fn) }

// ChatAction calls sendChatAction
func (b *Bot) ChatAction(chat any, action string) *Call[bool] {
	return newCall[bool](b, "sendChatAction").Param("chat_id", chat).Param("action", action)
}

// AlbumChain sends photos and videos as one album
type AlbumChain struct {
	s     *SendChain
	items []map[string]any
	files map[string]any
	err   error
}

// Album starts a media group of 2 to 10 photos or videos
func (s *SendChain) Album() *AlbumChain {
	return &AlbumChain{s: s, files: map[string]any{}}
}

func (a *AlbumChain) add(kind string, f any, caption []string) *AlbumChain {
	in, err := toInputFile(f)
	if err != nil {
		a.err = err
		return a
	}
	limit := MaxFileUpload
	if kind == "photo" {
		limit = MaxPhotoUpload
	}
	if err := in.checkSize(limit); err != nil {
		a.err = err
		return a
	}
	item := map[string]any{"type": kind}
	if in.kind == fileUpload {
		name := fmt.Sprintf("file%d", len(a.items))
		a.files[name] = in
		item["media"] = "attach://" + name
	} else {
		item["media"] = in.value
	}
	if len(caption) > 0 && caption[0] != "" {
		capText := a.s.b.expand(caption[0])
		if len([]rune(capText)) > 1024 {
			a.err = errors.New("gobale: album caption exceeds 1024 characters")
			return a
		}
		item["caption"] = capText
	}
	a.items = append(a.items, item)
	return a
}

// Photo adds an image
func (a *AlbumChain) Photo(f any, caption ...string) *AlbumChain { return a.add("photo", f, caption) }

// Video adds a video
func (a *AlbumChain) Video(f any, caption ...string) *AlbumChain { return a.add("video", f, caption) }

// VideoMeta sets width, height, duration (seconds) and an optional JPEG thumbnail upload on the video added last
func (a *AlbumChain) VideoMeta(width, height, duration int, thumbnail ...InputFile) *AlbumChain {
	if len(a.items) == 0 || a.items[len(a.items)-1]["type"] != "video" {
		a.err = errors.New("gobale: VideoMeta() must follow Video()")
		return a
	}
	item := a.items[len(a.items)-1]
	for k, v := range map[string]int{"width": width, "height": height, "duration": duration} {
		if v > 0 {
			item[k] = v
		}
	}
	if len(thumbnail) > 0 {
		t := thumbnail[0]
		if !t.IsUpload() {
			a.err = errors.New("gobale: a thumbnail must be a new upload")
			return a
		}
		if err := t.checkSize(200 << 10); err != nil {
			a.err = err
			return a
		}
		name := fmt.Sprintf("thumb%d", len(a.items)-1)
		a.files[name] = t
		item["thumbnail"] = "attach://" + name
	}
	return a
}

// Go sends the album
func (a *AlbumChain) Go() ([]Message, error) {
	if a.err != nil {
		return nil, a.err
	}
	if a.s.business {
		return nil, ErrBusinessUnsupported
	}
	if len(a.items) < 2 || len(a.items) > 10 {
		return nil, errors.New("gobale: an album needs 2 to 10 items")
	}
	chat, err := resolveChat(a.s.chat)
	if err != nil {
		return nil, err
	}
	p := a.s.base(chat)
	delete(p, "message_thread_id")
	p["media"] = a.items
	for k, v := range a.files {
		p[k] = v
	}
	var out []Message
	if err := a.s.b.tr.call(a.s.ctx, "sendMediaGroup", p, false, &out); err != nil {
		return nil, err
	}
	if a.s.temp > 0 && len(out) > 0 {
		ids := make([]int64, 0, len(out))
		for _, m := range out {
			if m.MessageID != 0 {
				ids = append(ids, m.MessageID)
			}
		}
		if len(ids) > 0 {
			d, b := a.s.temp, a.s.b
			b.after(d, func() {
				for _, id := range ids {
					_, _ = b.Delete(chat, id).Go()
				}
			})
		}
	}
	return out, nil
}
