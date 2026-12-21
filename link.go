package gobale

import (
	"net/url"
	"strings"
)

// LinkHost is the Bale deep link domain
const LinkHost = "https://ble.ir"

// LinkChain builds ble.ir deep links for this bot
type LinkChain struct{ b *Bot }

// Link opens the deep link builder; the bot username is fetched on first use
func (b *Bot) Link() *LinkChain { return &LinkChain{b: b} }

func (l *LinkChain) name() string {
	if n := l.b.Username(); n != "" {
		return n
	}
	if _, err := l.b.Init(l.b.workCtx); err != nil {
		return ""
	}
	return l.b.Username()
}

// Chat links to the bot chat
func (l *LinkChain) Chat() string { return LinkUser(l.name()) }

// Start links to the bot chat and sends /start <param>
func (l *LinkChain) Start(param ...string) string { return LinkStart(l.name(), param...) }

// StartGroup lets the user add the bot to a group (web client only)
func (l *LinkChain) StartGroup() string { return LinkStartGroup(l.name()) }

// App opens the main mini app
func (l *LinkChain) App(startParam string, mode ...string) string {
	return LinkMiniApp(l.name(), startParam, mode...)
}

// Direct opens a named direct mini app link
func (l *LinkChain) Direct(shortName, startParam string) string {
	return LinkDirectApp(l.name(), shortName, startParam)
}

// LinkUser links to a user, bot, group or channel by public username
func LinkUser(username string) string { return LinkHost + "/" + strings.TrimPrefix(username, "@") }

// LinkStart links to a bot and sends /start with the parameter
func LinkStart(bot string, param ...string) string {
	l := LinkUser(bot)
	if len(param) > 0 && param[0] != "" {
		l += "?start=" + url.QueryEscape(param[0])
	}
	return l
}

// LinkStartGroup lets the user pick a group to add the bot to
func LinkStartGroup(bot string) string { return LinkUser(bot) + "?startgroup" }

// LinkMiniApp opens the main mini app, mode is "fullscreen" or "compact"
func LinkMiniApp(bot, startParam string, mode ...string) string {
	l := LinkUser(bot) + "?startapp"
	if startParam != "" {
		l += "=" + url.QueryEscape(startParam)
	}
	if len(mode) > 0 && mode[0] != "" {
		l += "&mode=" + url.QueryEscape(mode[0])
	}
	return l
}

// LinkDirectApp opens a mini app registered under a short name
func LinkDirectApp(bot, shortName, startParam string) string {
	l := LinkUser(bot) + "/" + shortName + "?startapp"
	if startParam != "" {
		l += "=" + url.QueryEscape(startParam)
	}
	return l
}

// LinkShare opens the Bale share dialog with url and text prefilled
func LinkShare(shareURL, text string) string {
	q := url.Values{}
	if shareURL != "" {
		q.Set("url", shareURL)
	}
	if text != "" {
		q.Set("text", text)
	}
	return LinkHost + "/share?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

// LinkJoin builds a group or channel invite link from its token
func LinkJoin(token string) string { return LinkHost + "/join/" + token }
