package gobale

import (
	"errors"
	"fmt"
	"strings"
)

// Default separator: twelve heavy minus signs
const (
	DefaultSeparatorUnit  = "\u2796"
	DefaultSeparatorCount = 12
	maxSeparatorCount     = 100
	sepPlaceholder        = "{sep}"
)

// Separator repeats unit count times without needing a bot
func Separator(unit string, count int) string { return strings.Repeat(unit, count) }

// Separator sets the central separator as unit repeated count times (default "➖" x 12)
func (b *Builder) Separator(unit string, count int) *Builder {
	b.sepSet = true
	if unit == "" || count < 1 || count > maxSeparatorCount {
		b.sepErr = fmt.Errorf("gobale: separator needs a non-empty unit and a count between 1 and %d", maxSeparatorCount)
		return b
	}
	b.sepErr = nil
	b.sepText = strings.Repeat(unit, count)
	return b
}

// SeparatorText sets the exact separator string, for patterns that are not one repeated unit
func (b *Builder) SeparatorText(full string) *Builder {
	b.sepSet = true
	if strings.TrimSpace(full) == "" {
		b.sepErr = errors.New("gobale: separator text must not be empty")
		return b
	}
	b.sepErr = nil
	b.sepText = full
	return b
}

// SeparatorAuto turns the automatic {sep} replacement in outgoing texts on or off (default on)
func (b *Builder) SeparatorAuto(on bool) *Builder {
	b.sepNoAuto = !on
	return b
}

// Sep returns the central separator
func (b *Bot) Sep() string { return b.sep }

// Sep returns the central separator of the bot
func (c *Ctx) Sep() string { return c.Bot.sep }

// expand replaces {sep} with the central separator in outgoing text
func (b *Bot) expand(s string) string {
	if !b.sepAuto || !strings.Contains(s, sepPlaceholder) {
		return s
	}
	return strings.ReplaceAll(s, sepPlaceholder, b.sep)
}

// Sep appends a separator line; it becomes the bot's central separator when the text is sent
func (t *TextChain) Sep() *TextChain { return t.Line(sepPlaceholder) }
