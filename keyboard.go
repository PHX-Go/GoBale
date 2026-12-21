package gobale

import (
	"fmt"
	"net/url"
	"strings"
)

// Button styles supported by Bale
const (
	StylePrimary = "primary"
	StyleSuccess = "success"
	StyleDanger  = "danger"
)

// WebAppInfo points to a mini app
type WebAppInfo struct {
	URL string `json:"url"`
}

// CopyTextButton copies text when pressed
type CopyTextButton struct {
	Text string `json:"text"`
}

// InlineKeyboardButton is a button under a message
type InlineKeyboardButton struct {
	Text         string          `json:"text"`
	URL          string          `json:"url,omitempty"`
	CallbackData string          `json:"callback_data,omitempty"`
	WebApp       *WebAppInfo     `json:"web_app,omitempty"`
	CopyText     *CopyTextButton `json:"copy_text,omitempty"`
	Style        string          `json:"style,omitempty"`
	Disabled     *struct{}       `json:"disabled,omitempty"`

	err error // set by builders that failed to encode, reported when the message is sent
}

// InlineKeyboardMarkup is a keyboard attached to a message
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

// KeyboardButton is a reply keyboard button
type KeyboardButton struct {
	Text            string      `json:"text"`
	RequestContact  bool        `json:"request_contact,omitempty"`
	RequestLocation bool        `json:"request_location,omitempty"`
	WebApp          *WebAppInfo `json:"web_app,omitempty"`
	Style           string      `json:"style,omitempty"`
}

// ReplyKeyboardMarkup is a custom keyboard replacing the system keyboard
type ReplyKeyboardMarkup struct {
	Keyboard [][]KeyboardButton `json:"keyboard"`
}

// ReplyKeyboardRemove removes the custom keyboard
type ReplyKeyboardRemove struct {
	RemoveKeyboard bool `json:"remove_keyboard"`
}

// NewReplyKeyboardRemove builds a keyboard removal markup
func NewReplyKeyboardRemove() *ReplyKeyboardRemove { return &ReplyKeyboardRemove{RemoveKeyboard: true} }

// InlineButtonBuilder builds one inline button fluently
type InlineButtonBuilder struct{ btn InlineKeyboardButton }

// Btn starts an inline button with its label
func Btn(text string) *InlineButtonBuilder {
	return &InlineButtonBuilder{btn: InlineKeyboardButton{Text: text}}
}

// Data sets the callback data (max 64 bytes)
func (b *InlineButtonBuilder) Data(data string) *InlineButtonBuilder {
	b.btn.CallbackData = data
	return b
}

// Callback is an alias of Data
func (b *InlineButtonBuilder) Callback(data string) *InlineButtonBuilder { return b.Data(data) }

// URL makes the button open a link
func (b *InlineButtonBuilder) URL(link string) *InlineButtonBuilder {
	b.btn.URL = link
	return b
}

// Copy makes the button copy the given text
func (b *InlineButtonBuilder) Copy(text string) *InlineButtonBuilder {
	b.btn.CopyText = &CopyTextButton{Text: text}
	return b
}

// WebApp makes the button open a mini app
func (b *InlineButtonBuilder) WebApp(link string) *InlineButtonBuilder {
	b.btn.WebApp = &WebAppInfo{URL: link}
	return b
}

// Style sets the button color style
func (b *InlineButtonBuilder) Style(s string) *InlineButtonBuilder {
	b.btn.Style = s
	return b
}

// Primary paints the button with the main Bale color
func (b *InlineButtonBuilder) Primary() *InlineButtonBuilder { return b.Style(StylePrimary) }

// Success paints the button green
func (b *InlineButtonBuilder) Success() *InlineButtonBuilder { return b.Style(StyleSuccess) }

// Danger paints the button red
func (b *InlineButtonBuilder) Danger() *InlineButtonBuilder { return b.Style(StyleDanger) }

// Disabled renders the button greyed out and inert
func (b *InlineButtonBuilder) Disabled() *InlineButtonBuilder {
	b.btn.Disabled = &struct{}{}
	return b
}

// Build returns the finished button
func (b *InlineButtonBuilder) Build() InlineKeyboardButton { return b.btn }

// ReplyButtonBuilder builds one reply keyboard button
type ReplyButtonBuilder struct{ btn KeyboardButton }

// ReplyBtn starts a reply keyboard button
func ReplyBtn(text string) *ReplyButtonBuilder {
	return &ReplyButtonBuilder{btn: KeyboardButton{Text: text}}
}

// Contact makes the button share the user phone number
func (b *ReplyButtonBuilder) Contact() *ReplyButtonBuilder {
	b.btn.RequestContact = true
	return b
}

// Location makes the button share a location
func (b *ReplyButtonBuilder) Location() *ReplyButtonBuilder {
	b.btn.RequestLocation = true
	return b
}

// WebApp makes the button open a mini app
func (b *ReplyButtonBuilder) WebApp(link string) *ReplyButtonBuilder {
	b.btn.WebApp = &WebAppInfo{URL: link}
	return b
}

// Style sets the button color style
func (b *ReplyButtonBuilder) Style(s string) *ReplyButtonBuilder {
	b.btn.Style = s
	return b
}

// Build returns the finished button
func (b *ReplyButtonBuilder) Build() KeyboardButton { return b.btn }

// InlineMarkupBuilder assembles an inline keyboard row by row
type InlineMarkupBuilder struct{ m InlineKeyboardMarkup }

// InlineMarkup starts an inline keyboard
func InlineMarkup() *InlineMarkupBuilder { return &InlineMarkupBuilder{} }

// Row appends a row; accepts strings (label,data pairs), *InlineButtonBuilder and InlineKeyboardButton
func (b *InlineMarkupBuilder) Row(buttons ...any) *InlineMarkupBuilder {
	if row := toInlineRow(buttons); len(row) > 0 {
		b.m.InlineKeyboard = append(b.m.InlineKeyboard, row)
	}
	return b
}

// Grid splits label,data pairs into rows of cols buttons
func (b *InlineMarkupBuilder) Grid(cols int, pairs ...any) *InlineMarkupBuilder {
	for _, row := range chunkInline(toInlineRow(pairs), cols) {
		b.m.InlineKeyboard = append(b.m.InlineKeyboard, row)
	}
	return b
}

// Build returns the keyboard
func (b *InlineMarkupBuilder) Build() *InlineKeyboardMarkup {
	m := b.m
	return &m
}

// ReplyMarkupBuilder assembles a reply keyboard
type ReplyMarkupBuilder struct{ m ReplyKeyboardMarkup }

// ReplyMarkup starts a reply keyboard
func ReplyMarkup() *ReplyMarkupBuilder { return &ReplyMarkupBuilder{} }

// Row appends a row of plain strings, *ReplyButtonBuilder or KeyboardButton
func (b *ReplyMarkupBuilder) Row(buttons ...any) *ReplyMarkupBuilder {
	if row := toReplyRow(buttons); len(row) > 0 {
		b.m.Keyboard = append(b.m.Keyboard, row)
	}
	return b
}

// Grid splits labels into rows of cols buttons
func (b *ReplyMarkupBuilder) Grid(cols int, labels ...any) *ReplyMarkupBuilder {
	row := toReplyRow(labels)
	for len(row) > 0 {
		n := min(cols, len(row))
		b.m.Keyboard = append(b.m.Keyboard, row[:n])
		row = row[n:]
	}
	return b
}

// Build returns the keyboard
func (b *ReplyMarkupBuilder) Build() *ReplyKeyboardMarkup {
	m := b.m
	return &m
}

// CB joins parts into a callback data string such as "buy:42"
func CB(parts ...any) string {
	ss := make([]string, len(parts))
	for i, p := range parts {
		ss[i] = fmt.Sprint(p)
	}
	return strings.Join(ss, ":")
}

// toInlineRow converts loosely typed button values into one row
func toInlineRow(items []any) []InlineKeyboardButton {
	var row []InlineKeyboardButton
	for i := 0; i < len(items); i++ {
		switch t := items[i].(type) {
		case string:
			if i+1 < len(items) {
				if data, ok := items[i+1].(string); ok {
					row = append(row, InlineKeyboardButton{Text: t, CallbackData: data})
					i++
					continue
				}
			}
			row = append(row, InlineKeyboardButton{Text: t, CallbackData: t})
		case *InlineButtonBuilder:
			if t != nil {
				row = append(row, t.btn)
			}
		case InlineKeyboardButton:
			row = append(row, t)
		}
	}
	return row
}

func chunkInline(row []InlineKeyboardButton, cols int) [][]InlineKeyboardButton {
	if cols < 1 {
		cols = 1
	}
	var out [][]InlineKeyboardButton
	for len(row) > 0 {
		n := min(cols, len(row))
		out = append(out, row[:n])
		row = row[n:]
	}
	return out
}

func toReplyRow(items []any) []KeyboardButton {
	var row []KeyboardButton
	for _, it := range items {
		switch t := it.(type) {
		case string:
			row = append(row, KeyboardButton{Text: t})
		case *ReplyButtonBuilder:
			if t != nil {
				row = append(row, t.btn)
			}
		case KeyboardButton:
			row = append(row, t)
		}
	}
	return row
}

// validateMarkup checks Bale constraints on keyboards before sending
func validateMarkup(m any) error {
	switch t := m.(type) {
	case *InlineKeyboardMarkup:
		if t != nil {
			return validateInline(t)
		}
	case InlineKeyboardMarkup:
		return validateInline(&t)
	case *ReplyKeyboardMarkup:
		if t != nil {
			return validateReply(t)
		}
	}
	return nil
}

func validateInline(kb *InlineKeyboardMarkup) error {
	for ri, row := range kb.InlineKeyboard {
		for bi, b := range row {
			where := fmt.Sprintf("row %d button %d %q", ri+1, bi+1, b.Text)
			if b.err != nil {
				return fmt.Errorf("%w: %s: %w", ErrInvalidButton, where, b.err)
			}
			if strings.TrimSpace(b.Text) == "" {
				return fmt.Errorf("%w: %s has no label", ErrInvalidButton, where)
			}
			if len(b.CallbackData) > 64 {
				return fmt.Errorf("%w: %s data is %d bytes: %q", ErrCallbackDataTooLong, where, len(b.CallbackData), b.CallbackData)
			}
			actions := 0
			for _, has := range []bool{b.CallbackData != "", b.URL != "", b.WebApp != nil, b.CopyText != nil} {
				if has {
					actions++
				}
			}
			switch {
			case actions > 1:
				return fmt.Errorf("%w: %s has several actions, use exactly one of Data/URL/WebApp/Copy", ErrInvalidButton, where)
			case actions == 0 && b.Disabled == nil:
				return fmt.Errorf("%w: %s has no action (Data/URL/WebApp/Copy) and is not Disabled()", ErrInvalidButton, where)
			}
			if b.WebApp != nil {
				if u, err := url.Parse(b.WebApp.URL); err != nil || u.Scheme != "https" {
					return fmt.Errorf("%w: %s web_app url must be https: %q", ErrInvalidButton, where, b.WebApp.URL)
				}
			}
			if b.CopyText != nil && (len(b.CopyText.Text) == 0 || len([]rune(b.CopyText.Text)) > 256) {
				return fmt.Errorf("%w: %s copy_text must be 1-256 characters", ErrInvalidButton, where)
			}
		}
	}
	return nil
}

func validateReply(kb *ReplyKeyboardMarkup) error {
	for ri, row := range kb.Keyboard {
		for bi, b := range row {
			if strings.TrimSpace(b.Text) == "" {
				return fmt.Errorf("%w: reply menu row %d button %d has no label", ErrInvalidButton, ri+1, bi+1)
			}
			if b.WebApp != nil {
				if u, err := url.Parse(b.WebApp.URL); err != nil || u.Scheme != "https" {
					return fmt.Errorf("%w: reply menu button %q web_app url must be https", ErrInvalidButton, b.Text)
				}
			}
		}
	}
	return nil
}
