// Package users keeps a registry of the people who talk to the bot (first seen, last seen, language, blocked)
package users

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// ErrNoLister is returned by listing functions when the Store cannot enumerate records
var ErrNoLister = errors.New("users: the Store does not implement gobale.Lister (use MemoryStore, FileStore, sqlstore or redisstore)")

const maxUserCache = 16384

// User is one registry record
type User struct {
	ID        int64
	Name      string
	Username  string
	Lang      string
	FirstSeen time.Time
	LastSeen  time.Time
	Blocked   bool
}

// Registry stores users in the bot Store under a reserved namespace
type Registry struct {
	store       gobale.Store
	ns          int64
	touchEvery  time.Duration
	privateOnly bool

	mu    sync.Mutex
	cache map[int64]entry
}

type entry struct {
	u     User
	wrote time.Time
}

// New creates a registry on the bot Store
func New(bot *gobale.Bot) *Registry {
	return &Registry{store: bot.Store(), ns: gobale.Namespace(1), touchEvery: 10 * time.Minute, privateOnly: true, cache: map[int64]entry{}}
}

// TouchEvery sets how often last-seen is written for an already known user (default 10 minutes)
func (r *Registry) TouchEvery(d time.Duration) *Registry { r.touchEvery = d; return r }

// IncludeGroups also registers people seen in groups (default: private chats only, the only ones the bot can message)
func (r *Registry) IncludeGroups() *Registry { r.privateOnly = false; return r }

func toRecord(u *User) *gobale.SessionData {
	return &gobale.SessionData{Data: map[string]any{
		"name": u.Name, "username": u.Username, "lang": u.Lang,
		"first": u.FirstSeen.UnixMilli(), "last": u.LastSeen.UnixMilli(), "blocked": u.Blocked,
	}}
}

func fromRecord(id int64, d *gobale.SessionData) *User {
	num := func(k string) int64 {
		switch n := d.Data[k].(type) {
		case float64:
			return int64(n)
		case int64:
			return n
		case int:
			return int64(n)
		case json.Number:
			v, _ := n.Int64()
			return v
		}
		return 0
	}
	str := func(k string) string { s, _ := d.Data[k].(string); return s }
	blocked, _ := d.Data["blocked"].(bool)
	return &User{ID: id, Name: str("name"), Username: str("username"), Lang: str("lang"),
		FirstSeen: time.UnixMilli(num("first")), LastSeen: time.UnixMilli(num("last")), Blocked: blocked}
}

// Get returns a user or nil when unknown
func (r *Registry) Get(ctx context.Context, id int64) (*User, error) {
	d, err := r.store.Load(ctx, gobale.SessionKey{Chat: r.ns, User: id})
	if err != nil || d == nil {
		return nil, err
	}
	return fromRecord(id, d), nil
}

func (r *Registry) put(ctx context.Context, u *User) error {
	return r.store.Save(ctx, gobale.SessionKey{Chat: r.ns, User: u.ID}, toRecord(u))
}

// Track is a middleware that records every user; place it before your routes with On().Use(reg.Track())
func (r *Registry) Track() gobale.Handler {
	return func(c *gobale.Ctx) {
		if u := c.From(); u != nil && u.ID > 0 && !u.IsBot && (!r.privateOnly || c.IsPrivate() || c.Callback != nil && c.Message != nil && c.Message.Chat.Type == gobale.ChatPrivate) {
			if err := r.touch(c.Context(), u); err != nil {
				c.Log().Warn("user registry write failed", "err", err)
			}
		}
		c.Next()
	}
}

func (r *Registry) touch(ctx context.Context, from *gobale.User) error {
	now := time.Now()
	r.mu.Lock()
	e, ok := r.cache[from.ID]
	r.mu.Unlock()
	if !ok {
		old, err := r.Get(ctx, from.ID)
		if err != nil {
			return err
		}
		if old != nil {
			e.u = *old
			e.wrote = old.LastSeen
		}
	}
	changed := e.u.ID == 0 || e.u.Name != from.FullName() || e.u.Username != from.Username || e.u.Lang != from.LanguageCode || e.u.Blocked
	if e.u.ID == 0 {
		e.u.FirstSeen = now
	}
	e.u.ID, e.u.Name, e.u.Username, e.u.Lang, e.u.LastSeen, e.u.Blocked = from.ID, from.FullName(), from.Username, from.LanguageCode, now, false
	if changed || now.Sub(e.wrote) >= r.touchEvery {
		if err := r.put(ctx, &e.u); err != nil {
			return err
		}
		e.wrote = now
	}
	r.mu.Lock()
	if _, exists := r.cache[from.ID]; !exists && len(r.cache) >= maxUserCache {
		cutoff := max(r.touchEvery, time.Hour)
		for id, ce := range r.cache {
			if now.Sub(ce.u.LastSeen) > cutoff {
				delete(r.cache, id)
			}
		}
		for id := range r.cache {
			if len(r.cache) < maxUserCache*3/4 {
				break
			}
			delete(r.cache, id)
		}
	}
	r.cache[from.ID] = e
	r.mu.Unlock()
	return nil
}

// MarkBlocked flags a user as unreachable (or reachable again)
func (r *Registry) MarkBlocked(ctx context.Context, id int64, blocked bool) error {
	u, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if u == nil {
		u = &User{ID: id, FirstSeen: time.Now(), LastSeen: time.Now()}
	}
	u.Blocked = blocked
	r.mu.Lock()
	delete(r.cache, id)
	r.mu.Unlock()
	return r.put(ctx, u)
}

// IDs lists reachable (not blocked) user ids in ascending order
func (r *Registry) IDs(ctx context.Context) ([]int64, error) {
	all, err := r.all(ctx)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, u := range all {
		if !u.Blocked {
			out = append(out, u.ID)
		}
	}
	return out, nil
}

func (r *Registry) all(ctx context.Context) ([]*User, error) {
	if bl, ok := r.store.(gobale.BatchLoader); ok {
		recs, err := bl.LoadAll(ctx, r.ns)
		if err != nil {
			return nil, err
		}
		out := make([]*User, 0, len(recs))
		for id, d := range recs {
			if d != nil {
				out = append(out, fromRecord(id, d))
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return out, nil
	}
	l, ok := r.store.(gobale.Lister)
	if !ok {
		return nil, ErrNoLister
	}
	ids, err := l.List(ctx, r.ns)
	if err != nil {
		return nil, err
	}
	out := make([]*User, 0, len(ids))
	for _, id := range ids {
		if u, err := r.Get(ctx, id); err == nil && u != nil {
			out = append(out, u)
		}
	}
	return out, nil
}

// Stats summarizes the registry
type Stats struct {
	Total, Blocked, Active24h, Active7d int
}

// Stats counts users; "active" means seen within the window
func (r *Registry) Stats(ctx context.Context) (Stats, error) {
	all, err := r.all(ctx)
	if err != nil {
		return Stats{}, err
	}
	var s Stats
	now := time.Now()
	for _, u := range all {
		s.Total++
		if u.Blocked {
			s.Blocked++
			continue
		}
		if now.Sub(u.LastSeen) <= 24*time.Hour {
			s.Active24h++
		}
		if now.Sub(u.LastSeen) <= 7*24*time.Hour {
			s.Active7d++
		}
	}
	return s, nil
}
