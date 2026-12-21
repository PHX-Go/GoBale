package gobale

import (
	"log/slog"
	"os"
	"strings"
	"time"
)

// LogLevel builds the default stderr logger at the given level (ignored when Logger() is set)
func (b *Builder) LogLevel(l slog.Level) *Builder {
	b.logLevel = &l
	return b
}

// LogJSON switches the default logger to JSON lines
func (b *Builder) LogJSON() *Builder {
	b.logJSON = true
	return b
}

// Quiet discards all library logs
func (b *Builder) Quiet() *Builder {
	b.quiet = true
	return b
}

// SlowHandler warns when one update takes longer than d (default 5s, 0 disables)
func (b *Builder) SlowHandler(d time.Duration) *Builder {
	b.slow = d
	return b
}

// buildLogger picks the logger; every library record carries component=gobale
func (b *Builder) buildLogger() *slog.Logger {
	var l *slog.Logger
	switch {
	case b.logger != nil:
		l = b.logger
	case b.quiet:
		l = slog.New(slog.DiscardHandler)
	case b.logLevel != nil || b.logJSON:
		lvl := slog.LevelInfo
		if b.logLevel != nil {
			lvl = *b.logLevel
		}
		opts := &slog.HandlerOptions{Level: lvl, ReplaceAttr: redactToken(b.token)}
		var h slog.Handler = slog.NewTextHandler(os.Stderr, opts)
		if b.logJSON {
			h = slog.NewJSONHandler(os.Stderr, opts)
		}
		l = slog.New(h)
	default:
		l = slog.Default()
	}
	l = l.With("component", "gobale")
	if b.name != "" {
		l = l.With("bot", b.name)
	}
	return l
}

// redactToken hides the bot token from any string or error attribute of the default handlers
func redactToken(token string) func([]string, slog.Attr) slog.Attr {
	if token == "" {
		return nil
	}
	return func(_ []string, a slog.Attr) slog.Attr {
		switch v := a.Value.Any().(type) {
		case string:
			if strings.Contains(v, token) {
				a.Value = slog.StringValue(strings.ReplaceAll(v, token, "<token>"))
			}
		case error:
			if s := v.Error(); strings.Contains(s, token) {
				a.Value = slog.StringValue(strings.ReplaceAll(s, token, "<token>"))
			}
		}
		return a
	}
}

// Log returns a logger already carrying update, chat, user and command attributes
func (c *Ctx) Log() *slog.Logger {
	if c.log == nil {
		attrs := []any{"update", c.Update.UpdateID}
		if id := c.ChatID(); id != 0 {
			attrs = append(attrs, "chat", id)
		}
		if id := c.UserID(); id != 0 {
			attrs = append(attrs, "user", id)
		}
		switch {
		case c.cmd != "":
			attrs = append(attrs, "cmd", c.cmd)
		case c.Callback != nil:
			attrs = append(attrs, "callback", true)
		}
		c.log = c.Bot.log.With(attrs...)
	}
	return c.log
}
