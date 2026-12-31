// Package menu provides page navigation with an automatic back stack stored in the session
package menu

import gobale "github.com/PHX-Go/GoBale/v2"

// View is what a page renders
type View struct {
	text string
	rows []any
	back bool
	name string
}

// Text sets the page text
func (v *View) Text(t string) *View { v.text = t; return v }

// Row adds one row of buttons (label,data pairs or Btn builders)
func (v *View) Row(items ...any) *View { v.rows = append(v.rows, gobale.Row(items)); return v }

// Go adds a button row that opens another page
func (v *View) Go(label, page string) *View {
	return v.Row(gobale.Btn(label).Data("mn." + v.name + ".go:" + page))
}

// NoBack hides the automatic back button on this page
func (v *View) NoBack() *View { v.back = false; return v }

// Page renders one menu page
type Page func(c *gobale.Ctx, v *View)

// Menu is a set of pages with a back stack
type Menu struct {
	name      string
	pages     map[string]Page
	backLabel string
}

// New creates a menu; name must be unique per bot
func New(name string) *Menu {
	return &Menu{name: name, pages: map[string]Page{}, backLabel: "◀ بازگشت"}
}

// BackLabel changes the back button text
func (m *Menu) BackLabel(l string) *Menu { m.backLabel = l; return m }

// Page registers a page
func (m *Menu) Page(id string, p Page) *Menu { m.pages[id] = p; return m }

func (m *Menu) key() string { return "_mn." + m.name }

func (m *Menu) stack(c *gobale.Ctx) []string {
	raw, _ := c.Session().Get(m.key())
	var out []string
	if list, ok := raw.([]any); ok {
		for _, x := range list {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	} else if list, ok := raw.([]string); ok {
		out = append(out, list...)
	}
	return out
}

func (m *Menu) render(c *gobale.Ctx, stack []string) {
	id := stack[len(stack)-1]
	page, ok := m.pages[id]
	if !ok {
		_ = c.Toast("صفحه پیدا نشد")
		return
	}
	v := &View{back: len(stack) > 1, name: m.name}
	page(c, v)
	rows := v.rows
	if v.back {
		rows = append(rows, gobale.Row{gobale.Btn(m.backLabel).Data("mn." + m.name + ".back")})
	}
	_, _ = c.Show(v.text, rows...)
}

// Open shows a page and resets the back stack to it
func (m *Menu) Open(c *gobale.Ctx, id string) {
	c.Session().Set(m.key(), []string{id})
	m.render(c, []string{id})
}

// Mount registers navigation routes
func (m *Menu) Mount(bot *gobale.Bot) *Menu {
	bot.On().Callback("mn." + m.name + ".go:{p}").Do(func(c *gobale.Ctx) {
		st := m.stack(c)
		if len(st) == 0 || st[len(st)-1] != c.Param("p") {
			st = append(st, c.Param("p"))
		}
		c.Session().Set(m.key(), st)
		m.render(c, st)
	})
	bot.On().Callback("mn." + m.name + ".back").Do(func(c *gobale.Ctx) {
		st := m.stack(c)
		if len(st) > 1 {
			st = st[:len(st)-1]
		}
		if len(st) == 0 {
			_ = c.Toast("منویی باز نیست")
			return
		}
		c.Session().Set(m.key(), st)
		m.render(c, st)
	})
	return m
}

// Depth returns how many pages are on the stack of the current user
func (m *Menu) Depth(c *gobale.Ctx) int { return len(m.stack(c)) }
