package gobale

import (
	"fmt"
	"strings"
)

// Bale renders every message as its own Markdown dialect; these helpers produce the supported forms.

// Bold wraps text in single stars; Bale needs a space before the first and after the second star
func Bold(t string) string { return fmt.Sprintf(" *%s* ", t) }

// Italic wraps text in single underscores with the surrounding spaces Bale requires
func Italic(t string) string { return fmt.Sprintf(" _%s_ ", t) }

// Link renders [text](url)
func Link(t, u string) string { return fmt.Sprintf("[%s](%s)", t, u) }

// Code renders a multi-line code block
func Code(t string) string { return "```\n" + t + "\n```" }

// InlineCode renders inline code (shown by the web client only)
func InlineCode(t string) string { return "`" + t + "`" }

// Tooltip renders a short title that opens the full text on tap
func Tooltip(title, body string) string { return fmt.Sprintf("```[%s]%s```", title, body) }

// Mention renders a clickable mention of a user id
func Mention(name string, userID int64) string { return fmt.Sprintf("[%s](uid:%d)", name, userID) }

// SendLink renders a link that sends value to the bot when tapped
func SendLink(label, value string) string { return fmt.Sprintf("[%s](send:%s)", label, value) }

// Hashtag renders a clickable hashtag
func Hashtag(tag string) string {
	return "#" + strings.ReplaceAll(strings.TrimPrefix(tag, "#"), " ", "_")
}

// Todo renders a checklist item
func Todo(done bool, label string) string {
	if done {
		return "- [x] " + label
	}
	return "- [ ] " + label
}

// TextChain builds multi-line messages with {placeholders}
type TextChain struct {
	sb   strings.Builder
	vars map[string]string
}

// Text opens the message template builder
func Text() *TextChain { return &TextChain{} }

// Line appends parts followed by a newline
func (t *TextChain) Line(parts ...string) *TextChain {
	for _, p := range parts {
		t.sb.WriteString(p)
	}
	t.sb.WriteByte('\n')
	return t
}

// Bind sets a placeholder value
func (t *TextChain) Bind(k string, v any) *TextChain {
	if t.vars == nil {
		t.vars = map[string]string{}
	}
	t.vars[k] = fmt.Sprint(v)
	return t
}

// Go renders the text
func (t *TextChain) Go() string {
	res := strings.TrimRight(t.sb.String(), "\n")
	for k, v := range t.vars {
		res = strings.ReplaceAll(res, "{"+k+"}", v)
	}
	return res
}
