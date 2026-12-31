// Package acl adds persistent roles (for example mod < admin) on top of the bot owners
package acl

import (
	"context"
	"errors"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// OwnerRole is the implicit top role of users registered with Builder.Owner
const OwnerRole = "owner"

// ACL manages roles; roles are ordered from the weakest to the strongest
type ACL struct {
	bot    *gobale.Bot
	store  gobale.Store
	ns     int64
	levels map[string]int

	mu    sync.Mutex
	cache map[int64]cached
}

type cached struct {
	role  string
	until time.Time
}

// New creates an ACL with the ordered roles (default: "mod", "admin")
func New(bot *gobale.Bot, roles ...string) *ACL {
	if len(roles) == 0 {
		roles = []string{"mod", "admin"}
	}
	a := &ACL{bot: bot, store: bot.Store(), ns: gobale.Namespace(2), levels: map[string]int{}, cache: map[int64]cached{}}
	for i, r := range roles {
		if r == OwnerRole {
			panic("acl: the role name \"owner\" is reserved")
		}
		a.levels[r] = i + 1
	}
	a.levels[OwnerRole] = len(roles) + 1
	return a
}

// Grant gives a user a role
func (a *ACL) Grant(ctx context.Context, user int64, role string) error {
	if _, ok := a.levels[role]; !ok || role == OwnerRole {
		return errors.New("acl: unknown role " + role)
	}
	a.drop(user)
	return a.store.Save(ctx, gobale.SessionKey{Chat: a.ns, User: user}, &gobale.SessionData{State: role})
}

// Revoke removes a user's role
func (a *ACL) Revoke(ctx context.Context, user int64) error {
	a.drop(user)
	return a.store.Delete(ctx, gobale.SessionKey{Chat: a.ns, User: user})
}

func (a *ACL) drop(user int64) {
	a.mu.Lock()
	delete(a.cache, user)
	a.mu.Unlock()
}

// Role returns the effective role of a user ("" when none); bot owners are "owner"
func (a *ACL) Role(ctx context.Context, user int64) string {
	if a.bot.IsOwner(user) {
		return OwnerRole
	}
	a.mu.Lock()
	if c, ok := a.cache[user]; ok && time.Now().Before(c.until) {
		a.mu.Unlock()
		return c.role
	}
	a.mu.Unlock()
	role := ""
	if d, err := a.store.Load(ctx, gobale.SessionKey{Chat: a.ns, User: user}); err == nil && d != nil {
		role = d.State
	}
	a.mu.Lock()
	a.cache[user] = cached{role: role, until: time.Now().Add(30 * time.Second)}
	a.mu.Unlock()
	return role
}

// Allowed reports whether the user's role is at least min
func (a *ACL) Allowed(ctx context.Context, user int64, min string) bool {
	need, ok := a.levels[min]
	if !ok {
		return false
	}
	return a.levels[a.Role(ctx, user)] >= need
}

// Has reports whether the acting user has at least the role
func (a *ACL) Has(c *gobale.Ctx, min string) bool { return a.Allowed(c.Context(), c.UserID(), min) }

// Guard is a Route.Guard function: r.Guard(acl.Guard("mod"))
func (a *ACL) Guard(min string) func(*gobale.Ctx) bool {
	return func(c *gobale.Ctx) bool { return a.Has(c, min) }
}

// Require is a middleware that rejects users below the role, optionally telling them why
func (a *ACL) Require(min string, msg ...string) gobale.Handler {
	return func(c *gobale.Ctx) {
		if a.Has(c, min) {
			c.Next()
			return
		}
		if len(msg) > 0 {
			if c.Callback != nil {
				_ = c.Alert(msg[0])
			} else {
				_, _ = c.Reply().Text(msg[0]).Temp(8 * time.Second).Go()
			}
		}
		c.Abort()
	}
}

// List returns every granted role by user id (needs a Store that implements gobale.Lister)
func (a *ACL) List(ctx context.Context) (map[int64]string, error) {
	l, ok := a.store.(gobale.Lister)
	if !ok {
		return nil, errors.New("acl: the Store does not implement gobale.Lister")
	}
	ids, err := l.List(ctx, a.ns)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, id := range ids {
		if d, err := a.store.Load(ctx, gobale.SessionKey{Chat: a.ns, User: id}); err == nil && d != nil {
			out[id] = d.State
		}
	}
	return out, nil
}
