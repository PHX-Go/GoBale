// Package pager renders paginated button lists (previous, next and page indicator)
package pager

import (
	"context"
	"strconv"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/x/fa"
)

// Item is one list entry shown as a button
type Item struct {
	Label string
	Data  string // callback data, handled by your own routes
}

// Source returns the items of one page and the total item count
type Source func(ctx context.Context, offset, limit int) (items []Item, total int, err error)

// FromSlice pages an in-memory list
func FromSlice(all []Item) Source {
	return func(_ context.Context, offset, limit int) ([]Item, int, error) {
		if offset >= len(all) {
			return nil, len(all), nil
		}
		return all[offset:min(offset+limit, len(all))], len(all), nil
	}
}

// Pager is a paginated list
type Pager struct {
	name   string
	src    Source
	size   int
	cols   int
	title  func(page, pages, total int) string
	empty  string
	footer []any
}

// New creates a pager; name must be unique per bot
func New(name string, src Source) *Pager {
	return &Pager{name: name, src: src, size: 8, cols: 1, empty: "موردی برای نمایش نیست.",
		title: func(page, pages, total int) string {
			return "فهرست (" + fa.Itoa(int64(total)) + " مورد) - صفحه " + fa.Itoa(int64(page)) + " از " + fa.Itoa(int64(pages))
		}}
}

// PageSize sets items per page (1 to 40)
func (p *Pager) PageSize(n int) *Pager { p.size = max(1, min(n, 40)); return p }

// Cols sets buttons per row (1 to 4)
func (p *Pager) Cols(n int) *Pager { p.cols = max(1, min(n, 4)); return p }

// Title customizes the header text
func (p *Pager) Title(fn func(page, pages, total int) string) *Pager { p.title = fn; return p }

// Empty sets the text shown for an empty list
func (p *Pager) Empty(t string) *Pager { p.empty = t; return p }

// Footer adds extra buttons (like a back button) under the navigation row
func (p *Pager) Footer(buttons ...any) *Pager { p.footer = buttons; return p }

// Mount registers the navigation route
func (p *Pager) Mount(bot *gobale.Bot) *Pager {
	bot.On().Callback("pg." + p.name + ":{p}").Do(func(c *gobale.Ctx) { p.ShowPage(c, c.ParamInt("p", 1)) })
	bot.On().Callback("pg." + p.name + ".noop").Do(func(c *gobale.Ctx) {})
	return p
}

// Show displays the first page
func (p *Pager) Show(c *gobale.Ctx) { p.ShowPage(c, 1) }

// ShowPage displays one page (1-based); out of range pages are clamped
func (p *Pager) ShowPage(c *gobale.Ctx, page int) {
	items, total, err := p.src(c.Context(), (max(page, 1)-1)*p.size, p.size)
	if err != nil {
		c.Log().Error("pager source failed", "pager", p.name, "err", err)
		_, _ = c.Show("خطا در دریافت فهرست.")
		return
	}
	if total == 0 {
		_, _ = c.Show(p.empty, p.footerRows()...)
		return
	}
	pages := (total + p.size - 1) / p.size
	if page > pages {
		// the list shrank: show the last page instead
		p.ShowPage(c, pages)
		return
	}
	page = max(page, 1)
	var rows []any
	var cur gobale.Row
	for _, it := range items {
		cur = append(cur, gobale.Btn(it.Label).Data(it.Data))
		if len(cur) == p.cols {
			rows = append(rows, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	if pages > 1 {
		nav := gobale.Row{p.navBtn("◀", page-1, page > 1), gobale.Btn(fa.Itoa(int64(page)) + "/" + fa.Itoa(int64(pages))).Data("pg." + p.name + ".noop"), p.navBtn("▶", page+1, page < pages)}
		rows = append(rows, nav)
	}
	rows = append(rows, p.footerRows()...)
	_, _ = c.Show(p.title(page, pages, total), rows...)
}

func (p *Pager) navBtn(label string, to int, enabled bool) any {
	if !enabled {
		return gobale.Btn("·").Disabled()
	}
	return gobale.Btn(label).Data("pg." + p.name + ":" + strconv.Itoa(to))
}

func (p *Pager) footerRows() []any {
	if len(p.footer) == 0 {
		return nil
	}
	return []any{gobale.Row(p.footer)}
}
