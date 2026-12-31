// Package widgets has ready-made inline UI parts: Jalali calendar, numeric keypad, star rating, multi-select and progress bars
package widgets

import (
	"strconv"
	"strings"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/x/fa"
)

// Bar renders a progress bar, e.g. Bar(0.6, 10) is ▰▰▰▰▰▰▱▱▱▱
func Bar(fraction float64, width int) string {
	if width < 1 {
		width = 10
	}
	fraction = max(0, min(1, fraction))
	full := int(fraction*float64(width) + 0.5)
	return strings.Repeat("▰", full) + strings.Repeat("▱", width-full)
}

// Percent renders a bar followed by a Persian percentage
func Percent(fraction float64, width int) string {
	return Bar(fraction, width) + " " + fa.Itoa(int64(max(0, min(1, fraction))*100+0.5)) + "٪"
}

// ---- stars ----

// StarsWidget is a star rating row
type StarsWidget struct {
	name   string
	max    int
	onRate func(*gobale.Ctx, int)
}

// Stars creates a rating widget (default five stars)
func Stars(name string) *StarsWidget { return &StarsWidget{name: name, max: 5} }

// Max sets the number of stars
func (s *StarsWidget) Max(n int) *StarsWidget { s.max = max(1, min(n, 8)); return s }

// OnRate sets the handler called with the chosen number of stars
func (s *StarsWidget) OnRate(fn func(*gobale.Ctx, int)) *StarsWidget { s.onRate = fn; return s }

// Row returns buttons for Buttons(); stars up to selected are filled
func (s *StarsWidget) Row(selected int) []any {
	out := make([]any, 0, s.max)
	for i := 1; i <= s.max; i++ {
		label := "☆"
		if i <= selected {
			label = "★"
		}
		out = append(out, gobale.Btn(label).Data("st."+s.name+":"+strconv.Itoa(i)))
	}
	return out
}

// Mount registers the callback route
func (s *StarsWidget) Mount(bot *gobale.Bot) *StarsWidget {
	bot.On().Callback("st." + s.name + ":{n}").Do(func(c *gobale.Ctx) {
		n := c.ParamInt("n")
		if n < 1 || n > s.max {
			return
		}
		if s.onRate != nil {
			s.onRate(c, n)
		}
	})
	return s
}

// ---- calendar ----

// CalendarWidget is a Jalali month picker
type CalendarWidget struct {
	name       string
	minY, maxY int
	onPick     func(*gobale.Ctx, fa.Date)
	loc        *time.Location
}

// Calendar creates a Jalali date picker
func Calendar(name string) *CalendarWidget {
	return &CalendarWidget{name: name, minY: 1300, maxY: 1500, loc: time.Local}
}

// Years limits the selectable years
func (w *CalendarWidget) Years(min, max int) *CalendarWidget { w.minY, w.maxY = min, max; return w }

// Location sets the time zone used to find today
func (w *CalendarWidget) Location(l *time.Location) *CalendarWidget { w.loc = l; return w }

// OnPick sets the handler called with the chosen Jalali date
func (w *CalendarWidget) OnPick(fn func(*gobale.Ctx, fa.Date)) *CalendarWidget {
	w.onPick = fn
	return w
}

// Mount registers navigation and pick routes
func (w *CalendarWidget) Mount(bot *gobale.Bot) *CalendarWidget {
	bot.On().Callback("cal." + w.name + ".nav:{y}:{m}").Do(func(c *gobale.Ctx) {
		w.Show(c, c.ParamInt("y"), c.ParamInt("m"))
	})
	bot.On().Callback("cal." + w.name + ".pick:{y}:{m}:{d}").Do(func(c *gobale.Ctx) {
		d := fa.Date{Year: c.ParamInt("y"), Month: c.ParamInt("m"), Day: c.ParamInt("d")}
		if d.Month < 1 || d.Month > 12 || d.Day < 1 || d.Day > fa.DaysIn(d.Year, d.Month) {
			return
		}
		if w.onPick != nil {
			w.onPick(c, d)
		}
	})
	bot.On().Callback("cal." + w.name + ".noop").Do(func(c *gobale.Ctx) {})
	return w
}

func blank() *gobale.InlineButtonBuilder { return gobale.Btn("·").Disabled() }

// Show renders the month (0, 0 means the current month); title is the text above the grid
func (w *CalendarWidget) Show(c *gobale.Ctx, year, month int, title ...string) {
	today := fa.From(time.Now().In(w.loc))
	if year == 0 || month == 0 {
		year, month = today.Year, today.Month
	}
	year = max(w.minY, min(w.maxY, year))
	month = max(1, min(12, month))
	py, pm := year, month-1
	if pm < 1 {
		py, pm = year-1, 12
	}
	ny, nm := year, month+1
	if nm > 12 {
		ny, nm = year+1, 1
	}
	prev, next := any(blank()), any(blank())
	if py >= w.minY {
		prev = gobale.Btn("◀").Data("cal." + w.name + ".nav:" + strconv.Itoa(py) + ":" + strconv.Itoa(pm))
	}
	if ny <= w.maxY {
		next = gobale.Btn("▶").Data("cal." + w.name + ".nav:" + strconv.Itoa(ny) + ":" + strconv.Itoa(nm))
	}
	rows := []any{
		gobale.Row{prev, gobale.Btn(fa.Months[month-1] + " " + fa.Itoa(int64(year))).Data("cal." + w.name + ".noop"), next},
	}
	var wd []any
	for _, n := range []string{"ش", "ی", "د", "س", "چ", "پ", "ج"} {
		wd = append(wd, gobale.Btn(n).Disabled())
	}
	rows = append(rows, gobale.Row(wd))
	first := fa.Date{Year: year, Month: month, Day: 1}.Time(time.UTC)
	offset := (int(first.Weekday()) + 1) % 7
	var week []any
	for i := 0; i < offset; i++ {
		week = append(week, blank())
	}
	for d := 1; d <= fa.DaysIn(year, month); d++ {
		b := gobale.Btn(fa.Itoa(int64(d))).Data("cal." + w.name + ".pick:" + strconv.Itoa(year) + ":" + strconv.Itoa(month) + ":" + strconv.Itoa(d))
		if today.Year == year && today.Month == month && today.Day == d {
			b.Success()
		}
		week = append(week, b)
		if len(week) == 7 {
			rows = append(rows, gobale.Row(week))
			week = nil
		}
	}
	if len(week) > 0 {
		for len(week) < 7 {
			week = append(week, blank())
		}
		rows = append(rows, gobale.Row(week))
	}
	text := "تاریخ را انتخاب کنید"
	if len(title) > 0 {
		text = title[0]
	}
	_, _ = c.Show(text, rows...)
}

// ---- numpad ----

// NumpadWidget is an inline numeric keypad that keeps its value in the button data (no session needed)
type NumpadWidget struct {
	name   string
	maxLen int
	mask   bool
	title  string
	onDone func(*gobale.Ctx, string)
}

// Numpad creates a keypad (default 6 digits)
func Numpad(name string) *NumpadWidget {
	return &NumpadWidget{name: name, maxLen: 6, title: "عدد را وارد کنید"}
}

// MaxLen limits the digits (1 to 12)
func (n *NumpadWidget) MaxLen(l int) *NumpadWidget { n.maxLen = max(1, min(l, 12)); return n }

// Mask shows dots instead of digits (PIN entry)
func (n *NumpadWidget) Mask() *NumpadWidget { n.mask = true; return n }

// Title sets the prompt text
func (n *NumpadWidget) Title(t string) *NumpadWidget { n.title = t; return n }

// OnDone sets the handler called with the entered digits
func (n *NumpadWidget) OnDone(fn func(*gobale.Ctx, string)) *NumpadWidget { n.onDone = fn; return n }

func (n *NumpadWidget) render(c *gobale.Ctx, v string) {
	var shown string
	switch {
	case v == "":
		shown = "—"
	case n.mask:
		shown = strings.Repeat("●", len(v))
	default:
		shown = fa.Digits(v)
	}
	key := func(k, label string) *gobale.InlineButtonBuilder {
		cur := v
		if cur == "" {
			cur = "_"
		}
		return gobale.Btn(label).Data("np." + n.name + ":" + cur + ":" + k)
	}
	var rows []any
	for _, r := range [][]string{{"1", "2", "3"}, {"4", "5", "6"}, {"7", "8", "9"}} {
		var row gobale.Row
		for _, d := range r {
			row = append(row, key(d, fa.Digits(d)))
		}
		rows = append(rows, row)
	}
	rows = append(rows, gobale.Row{key("b", "⌫").Danger(), key("0", "۰"), key("ok", "✔").Success()})
	_, _ = c.Show(n.title+"\n"+shown, rows...)
}

// Show sends or edits the keypad
func (n *NumpadWidget) Show(c *gobale.Ctx) { n.render(c, "") }

// Mount registers the key route
func (n *NumpadWidget) Mount(bot *gobale.Bot) *NumpadWidget {
	bot.On().Callback("np." + n.name + ":{v}:{k}").Do(func(c *gobale.Ctx) {
		v, k := c.Param("v"), c.Param("k")
		if v == "_" {
			v = ""
		}
		switch {
		case k == "b":
			if v != "" {
				v = v[:len(v)-1]
			}
		case k == "ok":
			if v != "" && n.onDone != nil {
				n.onDone(c, v)
			}
			return
		case len(k) == 1 && k[0] >= '0' && k[0] <= '9':
			if len(v) < n.maxLen {
				v += k
			}
		}
		n.render(c, v)
	})
	return n
}

// ---- multi-select ----

type msItem struct {
	label, value string
}

// MultiSelectWidget is a stateless checkbox list whose selection bitmask travels inside callback_data
type MultiSelectWidget struct {
	name      string
	items     []msItem
	cols      int
	minPick   int
	title     string
	doneLabel string
	onChange  func(*gobale.Ctx, []string)
	onDone    func(*gobale.Ctx, []string)
}

// MultiSelect creates a checkbox selector; options use "label" or "label|value" (1 to 62 items)
func MultiSelect(name string, options ...string) *MultiSelectWidget {
	if name == "" || len(options) == 0 || len(options) > 62 {
		panic("widgets: MultiSelect needs a name and 1 to 62 options")
	}
	items := make([]msItem, 0, len(options))
	for _, o := range options {
		label, val, ok := strings.Cut(o, "|")
		if !ok {
			val = label
		}
		items = append(items, msItem{label: label, value: val})
	}
	return &MultiSelectWidget{
		name:      name,
		items:     items,
		cols:      2,
		title:     "موارد را انتخاب کنید:",
		doneLabel: "✔ تأیید",
	}
}

// Cols sets option buttons per row (1 to 4)
func (m *MultiSelectWidget) Cols(n int) *MultiSelectWidget { m.cols = max(1, min(n, 4)); return m }

// Min requires at least n selected items before Done triggers
func (m *MultiSelectWidget) Min(n int) *MultiSelectWidget { m.minPick = max(0, n); return m }

// Title sets the prompt text
func (m *MultiSelectWidget) Title(t string) *MultiSelectWidget { m.title = t; return m }

// DoneLabel changes the confirmation button text
func (m *MultiSelectWidget) DoneLabel(l string) *MultiSelectWidget { m.doneLabel = l; return m }

// OnChange sets a handler called whenever an item is toggled
func (m *MultiSelectWidget) OnChange(fn func(*gobale.Ctx, []string)) *MultiSelectWidget {
	m.onChange = fn
	return m
}

// OnDone sets the handler called with the selected values when confirmed
func (m *MultiSelectWidget) OnDone(fn func(*gobale.Ctx, []string)) *MultiSelectWidget {
	m.onDone = fn
	return m
}

func (m *MultiSelectWidget) selected(mask uint64) []string {
	var out []string
	for i, it := range m.items {
		if mask&(uint64(1)<<i) != 0 {
			out = append(out, it.value)
		}
	}
	return out
}

func (m *MultiSelectWidget) render(c *gobale.Ctx, mask uint64) {
	enc := strconv.FormatUint(mask, 36)
	var rows []any
	var cur gobale.Row
	for i, it := range m.items {
		prefix := "☐ "
		if mask&(uint64(1)<<i) != 0 {
			prefix = "☑ "
		}
		cur = append(cur, gobale.Btn(prefix+it.label).Data("ms."+m.name+":"+enc+":"+strconv.Itoa(i)))
		if len(cur) == m.cols {
			rows = append(rows, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	rows = append(rows, gobale.Row{gobale.Btn(m.doneLabel).Data("ms." + m.name + ":" + enc + ":ok").Success()})
	_, _ = c.Show(m.title, rows...)
}

// Show displays the selector with optional preselected item values
func (m *MultiSelectWidget) Show(c *gobale.Ctx, preselected ...string) {
	var mask uint64
	if len(preselected) > 0 {
		want := map[string]bool{}
		for _, p := range preselected {
			want[p] = true
		}
		for i, it := range m.items {
			if want[it.value] {
				mask |= uint64(1) << i
			}
		}
	}
	m.render(c, mask)
}

// Mount registers the callback route
func (m *MultiSelectWidget) Mount(bot *gobale.Bot) *MultiSelectWidget {
	bot.On().Callback("ms." + m.name + ":{m}:{k}").Do(func(c *gobale.Ctx) {
		mask, err := strconv.ParseUint(c.Param("m"), 36, 64)
		if err != nil {
			return
		}
		k := c.Param("k")
		if k == "ok" {
			sel := m.selected(mask)
			if m.minPick > 0 && len(sel) < m.minPick {
				_ = c.Toast("حداقل " + fa.Itoa(int64(m.minPick)) + " مورد انتخاب کنید")
				return
			}
			if m.onDone != nil {
				m.onDone(c, sel)
			}
			return
		}
		idx, err := strconv.Atoi(k)
		if err != nil || idx < 0 || idx >= len(m.items) {
			return
		}
		mask ^= uint64(1) << idx
		if m.onChange != nil {
			m.onChange(c, m.selected(mask))
		}
		m.render(c, mask)
	})
	return m
}
