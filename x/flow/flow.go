// Package flow builds multi-step conversations (wizards) with validation, back, cancel, choices and timeouts
package flow

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Data holds the answers of a flow, keyed by step key
type Data map[string]any

// String returns an answer as text
func (d Data) String(k string) string {
	if v, ok := d[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// Int returns a numeric answer
func (d Data) Int(k string) int64 {
	switch n := d[k].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

// Has reports whether the step was answered (skipped optional steps are absent)
func (d Data) Has(k string) bool { v, ok := d[k]; return ok && v != nil }

// Messages are the texts the flow itself sends
type Messages struct {
	Cancelled string
	Expired   string
	Back      string
	Cancel    string
	Yes       string
	No        string
	Retry     string
	UseButton string
	Stale     string
}

// DefaultMessages are Persian defaults
var DefaultMessages = Messages{
	Cancelled: "فرم لغو شد.",
	Expired:   "مهلت این فرم تمام شد؛ لطفاً دوباره شروع کنید.",
	Back:      "◀ بازگشت",
	Cancel:    "✖ لغو",
	Yes:       "✅ تأیید",
	No:        "❌ لغو",
	Retry:     "⚠️ ",
	UseButton: "لطفاً یکی از دکمه‌ها را انتخاب کنید.",
	Stale:     "این مرحله دیگر معتبر نیست.",
}

type kind uint8

const (
	kText kind = iota
	kInt
	kChoice
	kConfirm
)

type option struct{ Label, Value string }

type step struct {
	key      string
	prompt   string
	kind     kind
	opts     []option
	validate []func(string) (any, error)
	skip     string
	when     func(Data) bool
}

// Flow is a wizard definition
type Flow struct {
	name    string
	steps   []*step
	done    func(*gobale.Ctx, Data)
	onCanc  func(*gobale.Ctx)
	msgs    Messages
	timeout time.Duration
	cancels []string
	bot     *gobale.Bot
}

// New starts a flow definition; name must be unique per bot and use letters, digits or _
func New(name string) *Flow {
	return &Flow{name: name, msgs: DefaultMessages, cancels: []string{"/cancel", "لغو"}}
}

// StepBuilder configures the step just added; every Flow method is also available on it
type StepBuilder struct {
	*Flow
	s *step
}

func (f *Flow) add(s *step) *StepBuilder {
	for _, o := range f.steps {
		if o.key == s.key {
			panic("flow: duplicate step key " + s.key)
		}
	}
	f.steps = append(f.steps, s)
	return &StepBuilder{Flow: f, s: s}
}

// Text asks for free text
func (f *Flow) Text(key, prompt string) *StepBuilder {
	return f.add(&step{key: key, prompt: prompt, kind: kText})
}

// Int asks for a whole number (Persian digits accepted)
func (f *Flow) Int(key, prompt string) *StepBuilder {
	return f.add(&step{key: key, prompt: prompt, kind: kInt})
}

// Choice asks to pick one option; an option is "label" or "label|value"
func (f *Flow) Choice(key, prompt string, options ...string) *StepBuilder {
	s := &step{key: key, prompt: prompt, kind: kChoice}
	for _, o := range options {
		label, value, ok := strings.Cut(o, "|")
		if !ok {
			value = label
		}
		s.opts = append(s.opts, option{label, value})
	}
	if len(s.opts) == 0 {
		panic("flow: Choice needs options")
	}
	return f.add(s)
}

// Confirm shows a summary of all answers and asks for confirmation
func (f *Flow) Confirm(prompt string) *StepBuilder {
	return f.add(&step{key: "_confirm", prompt: prompt, kind: kConfirm})
}

// Min requires at least n characters
func (b *StepBuilder) Min(n int) *StepBuilder {
	return b.Validate(func(s string) (any, error) {
		if len([]rune(s)) < n {
			return nil, fmt.Errorf("حداقل %d کاراکتر لازم است", n)
		}
		return s, nil
	})
}

// Max allows at most n characters
func (b *StepBuilder) Max(n int) *StepBuilder {
	return b.Validate(func(s string) (any, error) {
		if len([]rune(s)) > n {
			return nil, fmt.Errorf("حداکثر %d کاراکتر مجاز است", n)
		}
		return s, nil
	})
}

// Between limits an Int step to a range
func (b *StepBuilder) Between(lo, hi int64) *StepBuilder {
	return b.Validate(func(s string) (any, error) {
		n, _ := strconv.ParseInt(s, 10, 64)
		if n < lo || n > hi {
			return nil, fmt.Errorf("عدد باید بین %d و %d باشد", lo, hi)
		}
		return n, nil
	})
}

// Pattern requires the text to match a regular expression; msg is shown otherwise
func (b *StepBuilder) Pattern(expr, msg string) *StepBuilder {
	re := regexp.MustCompile(expr)
	return b.Validate(func(s string) (any, error) {
		if !re.MatchString(s) {
			return nil, errors.New(msg)
		}
		return s, nil
	})
}

// Validate adds a custom check; the returned value is stored (nil keeps the parsed value)
func (b *StepBuilder) Validate(fn func(string) (any, error)) *StepBuilder {
	b.s.validate = append(b.s.validate, fn)
	return b
}

// Optional adds a skip button with the given label
func (b *StepBuilder) Optional(label string) *StepBuilder { b.s.skip = label; return b }

// When makes the step conditional on previous answers
func (b *StepBuilder) When(fn func(Data) bool) *StepBuilder { b.s.when = fn; return b }

// Done sets the completion handler
func (f *Flow) Done(fn func(*gobale.Ctx, Data)) *Flow { f.done = fn; return f }

// OnCancel sets a handler called after the user cancels
func (f *Flow) OnCancel(fn func(*gobale.Ctx)) *Flow { f.onCanc = fn; return f }

// Timeout makes an unfinished flow expire after d of inactivity
func (f *Flow) Timeout(d time.Duration) *Flow { f.timeout = d; return f }

// CancelWords replaces the texts that cancel the flow (default "/cancel" and "لغو")
func (f *Flow) CancelWords(w ...string) *Flow { f.cancels = w; return f }

// Messages replaces the built-in texts
func (f *Flow) Messages(m Messages) *Flow { f.msgs = m; return f }

func (f *Flow) stateName(i int) string { return "fl." + f.name + "." + strconv.Itoa(i) }
func (f *Flow) dataKey() string        { return "_fl." + f.name }
func (f *Flow) cb(s string) string     { return "fl." + f.name + "." + s }

type memory struct {
	data Data
	step int
	mid  int64
	exp  int64
}

func (f *Flow) load(c *gobale.Ctx) *memory {
	m := &memory{data: Data{}}
	raw, ok := c.Session().Get(f.dataKey())
	if !ok {
		return m
	}
	mp, _ := raw.(map[string]any)
	if d, ok := mp["d"].(map[string]any); ok {
		m.data = Data(d)
	}
	m.step = int(toInt(mp["s"]))
	m.mid = toInt(mp["m"])
	m.exp = toInt(mp["e"])
	return m
}

func toInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func (f *Flow) save(c *gobale.Ctx, m *memory) {
	if f.timeout > 0 {
		m.exp = time.Now().Add(f.timeout).UnixMilli()
	}
	c.Session().Set(f.dataKey(), map[string]any{"d": map[string]any(m.data), "s": m.step, "m": m.mid, "e": m.exp})
}

func (f *Flow) clear(c *gobale.Ctx) {
	c.Session().Del(f.dataKey())
	c.ClearState()
}

// Mount registers the routes of the flow
func (f *Flow) Mount(bot *gobale.Bot) *Flow {
	if len(f.steps) == 0 {
		panic("flow: " + f.name + " has no steps")
	}
	f.bot = bot
	for i, s := range f.steps {
		if s.kind == kText || s.kind == kInt || s.kind == kChoice || s.kind == kConfirm {
			bot.On().State(f.stateName(i)).Do(f.onText(i))
		}
	}
	bot.On().Callback(f.cb("c") + ":{s}:{o}").Do(f.onChoice)
	bot.On().Callback(f.cb("y")).Do(func(c *gobale.Ctx) { f.finish(c) })
	bot.On().Callback(f.cb("back")).Do(f.onBack)
	bot.On().Callback(f.cb("skip")).Do(f.onSkip)
	bot.On().Callback(f.cb("cancel")).Do(func(c *gobale.Ctx) { f.cancel(c) })
	return f
}

// Start begins (or restarts) the flow for the current user
func (f *Flow) Start(c *gobale.Ctx) {
	m := &memory{data: Data{}}
	f.advance(c, m, 0)
}

// advance moves to the first applicable step at or after i, or finishes
func (f *Flow) advance(c *gobale.Ctx, m *memory, i int) {
	for i < len(f.steps) && f.steps[i].when != nil && !f.steps[i].when(m.data) {
		i++
	}
	if i >= len(f.steps) {
		f.finish(c)
		return
	}
	m.step = i
	c.SetState(f.stateName(i))
	f.ask(c, m, false)
}

func (f *Flow) navRow(m *memory, s *step) []any {
	var row []any
	if m.step > 0 {
		row = append(row, gobale.Btn(f.msgs.Back).Data(f.cb("back")))
	}
	if s.skip != "" {
		row = append(row, gobale.Btn(s.skip).Data(f.cb("skip")))
	}
	return append(row, gobale.Btn(f.msgs.Cancel).Data(f.cb("cancel")).Danger())
}

func (f *Flow) ask(c *gobale.Ctx, m *memory, inPlace bool) {
	s := f.steps[m.step]
	text := s.prompt
	var rows []any
	switch s.kind {
	case kChoice:
		var opts []any
		for oi, o := range s.opts {
			opts = append(opts, gobale.Btn(o.Label).Data(f.cb("c")+":"+strconv.Itoa(m.step)+":"+strconv.Itoa(oi)))
		}
		for len(opts) > 0 {
			n := min(2, len(opts))
			rows = append(rows, gobale.Row(opts[:n]))
			opts = opts[n:]
		}
	case kConfirm:
		var sb strings.Builder
		sb.WriteString(s.prompt)
		for _, st := range f.steps {
			if st.kind != kConfirm && m.data.Has(st.key) {
				sb.WriteString("\n• " + st.key + ": " + m.data.String(st.key))
			}
		}
		text = sb.String()
		rows = append(rows, gobale.Row{gobale.Btn(f.msgs.Yes).Data(f.cb("y")).Success()})
	}
	rows = append(rows, gobale.Row(f.navRow(m, s)))
	var msg *gobale.Message
	if inPlace && c.Callback != nil && c.Message != nil {
		msg, _ = c.Show(text, rows...)
		if msg == nil {
			m.mid = c.Message.MessageID
		}
	} else {
		// the previous prompt must not stay clickable
		if m.mid != 0 {
			_, _ = c.Bot.Edit(c.ChatID(), m.mid).ClearButtons().Go()
		}
		msg, _ = c.Say(text, rows...)
	}
	if msg != nil {
		m.mid = msg.MessageID
	}
	f.save(c, m)
}

func (f *Flow) isCancel(text string) bool {
	text = strings.TrimSpace(text)
	for _, w := range f.cancels {
		if strings.EqualFold(text, w) {
			return true
		}
	}
	return false
}

func (f *Flow) expired(c *gobale.Ctx, m *memory) bool {
	if f.timeout > 0 && m.exp > 0 && time.Now().UnixMilli() > m.exp {
		f.clear(c)
		_, _ = c.Say(f.msgs.Expired)
		return true
	}
	return false
}

func (f *Flow) onText(i int) gobale.Handler {
	return func(c *gobale.Ctx) {
		m := f.load(c)
		if f.expired(c, m) {
			return
		}
		text := strings.TrimSpace(c.Text())
		if f.isCancel(text) {
			f.cancel(c)
			return
		}
		s := f.steps[i]
		if s.kind == kChoice || s.kind == kConfirm {
			_, _ = c.Say(f.msgs.UseButton)
			return
		}
		var val any = text
		if s.kind == kInt {
			norm := gobale.ToEnDigits(text)
			n, err := strconv.ParseInt(norm, 10, 64)
			if err != nil {
				f.retry(c, m, errors.New("یک عدد صحیح وارد کنید"))
				return
			}
			val, text = n, norm
		}
		for _, v := range s.validate {
			out, err := v(text)
			if err != nil {
				f.retry(c, m, err)
				return
			}
			if out != nil {
				val = out
			}
		}
		m.data[s.key] = val
		f.advance(c, m, i+1)
	}
}

func (f *Flow) retry(c *gobale.Ctx, m *memory, err error) {
	_, _ = c.Say(f.msgs.Retry + err.Error())
	f.save(c, m)
}

func (f *Flow) onChoice(c *gobale.Ctx) {
	m := f.load(c)
	si, oi := c.ParamInt("s", -1), c.ParamInt("o", -1)
	if f.expired(c, m) {
		return
	}
	if si != m.step || si < 0 || si >= len(f.steps) || f.steps[si].kind != kChoice || oi < 0 || oi >= len(f.steps[si].opts) {
		_ = c.Toast(f.msgs.Stale)
		return
	}
	s, o := f.steps[si], f.steps[si].opts[oi]
	m.data[s.key] = o.Value
	_, _ = c.Edit().Text(s.prompt + "\n✅ " + o.Label).ClearButtons().Go()
	m.mid = 0
	f.advance(c, m, si+1)
}

func (f *Flow) onBack(c *gobale.Ctx) {
	m := f.load(c)
	if f.expired(c, m) {
		return
	}
	i := m.step - 1
	for i > 0 && f.steps[i].when != nil && !f.steps[i].when(m.data) {
		i--
	}
	if i < 0 {
		i = 0
	}
	delete(m.data, f.steps[i].key)
	m.step = i
	c.SetState(f.stateName(i))
	f.ask(c, m, true)
}

func (f *Flow) onSkip(c *gobale.Ctx) {
	m := f.load(c)
	if f.expired(c, m) {
		return
	}
	if m.step >= len(f.steps) || f.steps[m.step].skip == "" {
		_ = c.Toast(f.msgs.Stale)
		return
	}
	delete(m.data, f.steps[m.step].key)
	_, _ = c.Edit().Text(f.steps[m.step].prompt + "\n⏭").ClearButtons().Go()
	m.mid = 0
	f.advance(c, m, m.step+1)
}

func (f *Flow) cancel(c *gobale.Ctx) {
	f.clear(c)
	if c.Callback != nil {
		_, _ = c.Edit().Text(f.msgs.Cancelled).ClearButtons().Go()
	} else {
		_, _ = c.Say(f.msgs.Cancelled)
	}
	if f.onCanc != nil {
		f.onCanc(c)
	}
}

func (f *Flow) finish(c *gobale.Ctx) {
	m := f.load(c)
	data := m.data
	f.clear(c)
	if c.Callback != nil {
		_, _ = c.Edit().ClearButtons().Go()
	}
	if f.done != nil {
		f.done(c, data)
	}
}
