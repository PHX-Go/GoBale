package gobale

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// EditChain edits text, caption or buttons of an existing message
type EditChain struct {
	b       *Bot
	ctx     context.Context
	c       *Ctx
	chat    any
	msgID   int64
	text    *string
	caption *string
	inline  *InlineKeyboardMarkup
	markup  any
}

// Edit opens an edit chain for the message of the current update (a button press edits its own message)
func (c *Ctx) Edit() *EditChain {
	e := &EditChain{b: c.Bot, ctx: c.ctx, c: c, chat: c.ChatID()}
	if c.Message != nil {
		e.msgID = c.Message.MessageID
	}
	return e
}

// Edit opens an edit chain for any message
func (b *Bot) Edit(chat any, messageID int64) *EditChain {
	return &EditChain{b: b, ctx: b.workCtx, chat: chat, msgID: messageID}
}

// Context overrides the request context
func (e *EditChain) Context(ctx context.Context) *EditChain {
	if ctx != nil {
		e.ctx = ctx
	}
	return e
}

// Message targets another message of the same chat
func (e *EditChain) Message(id int64) *EditChain {
	e.msgID = id
	return e
}

// Text replaces the text
func (e *EditChain) Text(t string) *EditChain {
	e.text = &t
	return e
}

// Textf replaces the text using fmt.Sprintf
func (e *EditChain) Textf(format string, a ...any) *EditChain {
	return e.Text(fmt.Sprintf(format, a...))
}

// T replaces the text from a translation key; placeholders as alternating name, value pairs
func (e *EditChain) T(key string, kv ...any) *EditChain {
	if e.c != nil {
		return e.Text(e.c.T(key, kv...))
	}
	if i := e.b.i18n; i != nil {
		return e.Text(i.T(i.def, key, kv...))
	}
	return e.Text(key)
}

// Caption replaces the caption of a media message
func (e *EditChain) Caption(t string) *EditChain {
	e.caption = &t
	return e
}

// Captionf replaces the caption of a media message using fmt.Sprintf
func (e *EditChain) Captionf(format string, a ...any) *EditChain {
	return e.Caption(fmt.Sprintf(format, a...))
}

// Markup replaces the inline keyboard
func (e *EditChain) Markup(m *InlineKeyboardMarkup) *EditChain {
	e.markup = m
	return e
}

// Buttons appends an inline row to the new keyboard
func (e *EditChain) Buttons(items ...any) *EditChain {
	row := toInlineRow(items)
	if len(row) == 0 {
		return e
	}
	if e.inline == nil {
		e.inline = &InlineKeyboardMarkup{}
	}
	e.inline.InlineKeyboard = append(e.inline.InlineKeyboard, row)
	return e
}

// Grid appends inline buttons in rows of cols
func (e *EditChain) Grid(cols int, items ...any) *EditChain {
	for _, row := range chunkInline(toInlineRow(items), cols) {
		if e.inline == nil {
			e.inline = &InlineKeyboardMarkup{}
		}
		e.inline.InlineKeyboard = append(e.inline.InlineKeyboard, row)
	}
	return e
}

// ClearButtons removes the inline keyboard
func (e *EditChain) ClearButtons() *EditChain {
	e.markup = &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{}}
	return e
}

// Go applies the edit; a no-op edit is not an error
func (e *EditChain) Go() (*Message, error) {
	chat, err := resolveChat(e.chat)
	if err != nil {
		return nil, err
	}
	if e.msgID == 0 {
		return nil, errors.New("gobale: missing message id to edit")
	}
	if e.text != nil && e.caption != nil {
		return nil, fmt.Errorf("%w: Text() and Caption() in one edit", ErrConflictingContent)
	}
	if e.markup != nil && e.inline != nil {
		return nil, ErrConflictingKeyboards
	}
	var markup any = e.markup
	if markup == nil && e.inline != nil {
		markup = e.inline
	}
	if err := validateMarkup(markup); err != nil {
		return nil, err
	}
	p := map[string]any{"chat_id": chat, "message_id": e.msgID}
	var method string
	switch {
	case e.text != nil:
		text := e.b.expand(*e.text)
		if strings.TrimSpace(text) == "" {
			return nil, ErrEmptyMessage
		}
		if utf8.RuneCountInString(text) > MaxTextLength {
			return nil, fmt.Errorf("gobale: text exceeds %d characters", MaxTextLength)
		}
		method, p["text"] = "editMessageText", text
	case e.caption != nil:
		caption := e.b.expand(*e.caption)
		if utf8.RuneCountInString(caption) > 4096 {
			return nil, ErrCaptionTooLong
		}
		method, p["caption"] = "editMessageCaption", caption
	case markup != nil:
		method = "editMessageReplyMarkup"
	default:
		return nil, ErrEmptyMessage
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	m := &Message{}
	err = e.b.tr.call(e.ctx, method, p, false, m)
	if err != nil && isNotModified(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Delete removes a message (allowed within 48 hours)
func (b *Bot) Delete(chat any, messageID int64) *Call[bool] {
	return newCall[bool](b, "deleteMessage").Param("chat_id", chat).Param("message_id", messageID)
}

// DelChain deletes a message now or after a delay
type DelChain struct {
	b     *Bot
	ctx   context.Context
	chat  any
	id    int64
	delay time.Duration
}

// Del opens a delete chain for the current message
func (c *Ctx) Del() *DelChain {
	d := &DelChain{b: c.Bot, ctx: c.ctx, chat: c.ChatID()}
	if c.Message != nil {
		d.id = c.Message.MessageID
	}
	return d
}

// Message targets another message id
func (d *DelChain) Message(id int64) *DelChain {
	d.id = id
	return d
}

// Delay postpones the deletion
func (d *DelChain) Delay(t time.Duration) *DelChain {
	d.delay = t
	return d
}

// Go deletes the message; with a delay it returns immediately
func (d *DelChain) Go() error {
	if d.delay > 0 {
		b, chat, id := d.b, d.chat, d.id
		b.after(d.delay, func() { _, _ = b.Delete(chat, id).Go() })
		return nil
	}
	_, err := d.b.Delete(d.chat, d.id).Context(d.ctx).Go()
	return err
}

// Delete removes the current message right away
func (c *Ctx) Delete() error { return c.Del().Go() }

// AnswerChain answers a callback query
type AnswerChain struct {
	c     *Ctx
	text  string
	alert bool
}

// Answer opens the callback answer chain; unanswered callbacks are answered automatically after the handler
func (c *Ctx) Answer() *AnswerChain { return &AnswerChain{c: c} }

// Text sets the toast text (up to 200 characters)
func (a *AnswerChain) Text(t string) *AnswerChain {
	a.text = t
	return a
}

// Alert shows the text as a modal alert
func (a *AnswerChain) Alert() *AnswerChain {
	a.alert = true
	return a
}

// Go sends the answer; very old clients get the text as a message instead
func (a *AnswerChain) Go() error {
	c := a.c
	if c.Callback == nil {
		return errors.New("gobale: not a callback update")
	}
	c.answered = true
	// callback ids starting with 1 belong to clients without answerCallbackQuery support
	if len(c.Callback.ID) > 0 && c.Callback.ID[0] == '1' && a.text != "" {
		_, err := c.Send().Text(a.text).Go()
		return err
	}
	if r := []rune(a.text); len(r) > 200 {
		a.text = string(r[:199]) + "…"
	}
	call := newCall[bool](c.Bot, "answerCallbackQuery").Context(c.ctx).Param("callback_query_id", c.Callback.ID)
	if a.text != "" {
		call.Param("text", a.text)
	}
	if a.alert {
		call.Param("show_alert", true)
	}
	_, err := call.Go()
	return err
}
