package gobale

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
)

const langSessionKey = "_lang"

// I18n holds translations; keys may be flat ("welcome") or nested in JSON ("menu.back")
type I18n struct {
	mu    sync.RWMutex
	def   string
	langs map[string]map[string]string
}

// NewI18n creates a catalog; the default language is the fallback for missing keys
func NewI18n(defaultLang string) *I18n {
	return &I18n{def: normLang(defaultLang), langs: map[string]map[string]string{}}
}

func normLang(l string) string {
	l = strings.ToLower(strings.TrimSpace(l))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	return l
}

// Add registers flat messages for a language
func (i *I18n) Add(lang string, msgs map[string]string) *I18n {
	lang = normLang(lang)
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.langs[lang] == nil {
		i.langs[lang] = map[string]string{}
	}
	for k, v := range msgs {
		i.langs[lang][k] = v
	}
	return i
}

// LoadJSON reads a (possibly nested) JSON object of messages
func (i *I18n) LoadJSON(lang string, r io.Reader) error {
	var raw map[string]any
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return fmt.Errorf("gobale: i18n %s: %w", lang, err)
	}
	flat := map[string]string{}
	flatten("", raw, flat)
	i.Add(lang, flat)
	return nil
}

// LoadFS loads every <lang>.json in dir, works with embed.FS and os.DirFS
func (i *I18n) LoadFS(fsys fs.FS, dir string) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f, err := fsys.Open(path.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		err = i.LoadJSON(strings.TrimSuffix(e.Name(), ".json"), f)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func flatten(prefix string, in map[string]any, out map[string]string) {
	for k, v := range in {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch t := v.(type) {
		case map[string]any:
			flatten(key, t, out)
		case string:
			out[key] = t
		default:
			out[key] = fmt.Sprint(t)
		}
	}
}

// Has reports whether a language is loaded
func (i *I18n) Has(lang string) bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	_, ok := i.langs[normLang(lang)]
	return ok
}

// Langs lists loaded language codes
func (i *I18n) Langs() []string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	out := make([]string, 0, len(i.langs))
	for l := range i.langs {
		out = append(out, l)
	}
	return out
}

// Default returns the fallback language
func (i *I18n) Default() string { return i.def }

// T translates key; kv are alternating placeholder names and values for {name} slots.
// Missing keys fall back to the default language and finally to the key itself.
func (i *I18n) T(lang, key string, kv ...any) string {
	i.mu.RLock()
	msg, ok := i.langs[normLang(lang)][key]
	if !ok {
		msg, ok = i.langs[i.def][key]
	}
	i.mu.RUnlock()
	if !ok {
		return key
	}
	for n := 0; n+1 < len(kv); n += 2 {
		msg = strings.ReplaceAll(msg, "{"+fmt.Sprint(kv[n])+"}", fmt.Sprint(kv[n+1]))
	}
	return msg
}

// I18n installs the translation catalog
func (b *Builder) I18n(i *I18n) *Builder {
	b.i18n = i
	return b
}

// I18n returns the installed catalog, nil when none
func (b *Bot) I18n() *I18n { return b.i18n }

// Lang resolves the user language: saved choice, then Bale language_code, then the default
func (c *Ctx) Lang() string {
	i := c.Bot.i18n
	if i == nil {
		return ""
	}
	if c.lang != "" {
		return c.lang
	}
	lang := i.def
	if saved := c.Session().String(langSessionKey); saved != "" && i.Has(saved) {
		lang = normLang(saved)
	} else if u := c.From(); u != nil && u.LanguageCode != "" && i.Has(u.LanguageCode) {
		lang = normLang(u.LanguageCode)
	}
	c.lang = lang
	return lang
}

// SetLang saves the user language choice in the session
func (c *Ctx) SetLang(lang string) {
	c.lang = normLang(lang)
	c.Session().Set(langSessionKey, c.lang)
}

// T translates key into the language of the current user
func (c *Ctx) T(key string, kv ...any) string {
	i := c.Bot.i18n
	if i == nil {
		return key
	}
	return c.Bot.expand(i.T(c.Lang(), key, kv...))
}

// T sets the text from a translation key; placeholders as alternating name, value pairs
func (s *SendChain) T(key string, kv ...any) *SendChain {
	if s.c != nil {
		return s.Text(s.c.T(key, kv...))
	}
	if i := s.b.i18n; i != nil {
		return s.Text(i.T(i.def, key, kv...))
	}
	return s.Text(key)
}
