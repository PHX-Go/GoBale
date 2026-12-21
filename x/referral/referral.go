// Package referral tracks user invitations via /start deep links, preventing self-referrals and duplicate credits
package referral

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale"
)

// Referral errors
var (
	ErrNoLister    = errors.New("referral: the Store does not implement gobale.Lister")
	ErrLockTimeout = errors.New("referral: could not acquire lock")
)

// Stats summarizes referrals brought by one user
type Stats struct {
	Count  int64
	LastAt time.Time
}

// Leader is one entry in the top-inviters ranking
type Leader struct {
	UserID int64
	Count  int64
	LastAt time.Time
}

// Tracker manages referral links, attribution and per-user counts
type Tracker struct {
	bot     *gobale.Bot
	store   gobale.Store
	ns      int64 // invitee -> inviter
	statsNS int64 // inviter -> stats
	prefix  string
	onJoin  func(c *gobale.Ctx, inviterID int64)

	inviteeLocks [128]sync.Mutex
	inviterLocks [128]sync.Mutex
}

// New creates a referral tracker using the bot Store under reserved namespaces
func New(bot *gobale.Bot) *Tracker {
	return &Tracker{
		bot:     bot,
		store:   bot.Store(),
		ns:      gobale.Namespace(6),
		statsNS: gobale.Namespace(8),
		prefix:  "ref_",
	}
}

// Prefix sets the deep link parameter prefix (default "ref_")
func (t *Tracker) Prefix(p string) *Tracker {
	if p != "" {
		t.prefix = p
	}
	return t
}

// OnJoin sets a hook called once when a new referral is recorded
func (t *Tracker) OnJoin(fn func(c *gobale.Ctx, inviterID int64)) *Tracker {
	t.onJoin = fn
	return t
}

// Code returns the start parameter for userID (e.g. "ref_12345")
func (t *Tracker) Code(userID int64) string {
	return t.prefix + strconv.FormatInt(userID, 10)
}

// Link returns the ble.ir deep link for userID (e.g. "https://ble.ir/my_bot?start=ref_12345")
func (t *Tracker) Link(userID int64) string {
	return t.bot.Link().Start(t.Code(userID))
}

// Parse extracts the inviter id from a start parameter
func (t *Tracker) Parse(param string) (int64, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(param), t.prefix)
	if !ok || rest == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(gobale.ToEnDigits(rest), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func (t *Tracker) acquire(ctx context.Context, local *sync.Mutex, key string) (func(), bool) {
	local.Lock()
	lk, isDist := t.store.(gobale.Locker)
	if !isDist {
		return local.Unlock, true
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		distUnlock, ok, err := lk.Acquire(ctx, key, 15*time.Second)
		if err == nil && ok {
			return func() {
				distUnlock()
				local.Unlock()
			}, true
		}
		if err != nil || time.Now().After(deadline) || ctx.Err() != nil {
			local.Unlock()
			return nil, false
		}
		tm := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			tm.Stop()
			local.Unlock()
			return nil, false
		case <-tm.C:
		}
	}
}

func num(d map[string]any, k string) int64 {
	switch n := d[k].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// Record saves an invitation if inviteeID has not been referred before and is not inviterID.
// It returns true only when a new referral was recorded.
func (t *Tracker) Record(ctx context.Context, inviteeID, inviterID int64) (bool, error) {
	if inviteeID <= 0 || inviterID <= 0 || inviteeID == inviterID {
		return false, nil
	}

	unlockInvitee, ok := t.acquire(ctx, &t.inviteeLocks[uint64(inviteeID)%uint64(len(t.inviteeLocks))], "ref:invitee:"+strconv.FormatInt(inviteeID, 10))
	if !ok {
		return false, ErrLockTimeout
	}
	old, err := t.store.Load(ctx, gobale.SessionKey{Chat: t.ns, User: inviteeID})
	if err != nil {
		unlockInvitee()
		return false, err
	}
	if old != nil && num(old.Data, "inviter") > 0 {
		unlockInvitee()
		return false, nil
	}
	now := time.Now()
	if err := t.store.Save(ctx, gobale.SessionKey{Chat: t.ns, User: inviteeID}, &gobale.SessionData{
		Data: map[string]any{"inviter": inviterID, "at": now.UnixMilli()},
	}); err != nil {
		unlockInvitee()
		return false, err
	}
	unlockInvitee()

	unlockInviter, ok := t.acquire(ctx, &t.inviterLocks[uint64(inviterID)%uint64(len(t.inviterLocks))], "ref:inviter:"+strconv.FormatInt(inviterID, 10))
	if !ok {
		return true, ErrLockTimeout
	}
	defer unlockInviter()
	var count int64
	sd, err := t.store.Load(ctx, gobale.SessionKey{Chat: t.statsNS, User: inviterID})
	if err != nil {
		return true, err
	}
	if sd != nil {
		count = num(sd.Data, "count")
	}
	if err := t.store.Save(ctx, gobale.SessionKey{Chat: t.statsNS, User: inviterID}, &gobale.SessionData{
		Data: map[string]any{"count": count + 1, "last": now.UnixMilli()},
	}); err != nil {
		return true, err
	}
	return true, nil
}

// Inviter returns the user id that referred inviteeID (0 when none)
func (t *Tracker) Inviter(ctx context.Context, inviteeID int64) (int64, error) {
	if inviteeID <= 0 {
		return 0, nil
	}
	d, err := t.store.Load(ctx, gobale.SessionKey{Chat: t.ns, User: inviteeID})
	if err != nil || d == nil {
		return 0, err
	}
	return num(d.Data, "inviter"), nil
}

// Stats returns how many users inviterID has referred
func (t *Tracker) Stats(ctx context.Context, inviterID int64) (Stats, error) {
	if inviterID <= 0 {
		return Stats{}, nil
	}
	d, err := t.store.Load(ctx, gobale.SessionKey{Chat: t.statsNS, User: inviterID})
	if err != nil || d == nil {
		return Stats{}, err
	}
	var last time.Time
	if ms := num(d.Data, "last"); ms > 0 {
		last = time.UnixMilli(ms)
	}
	return Stats{Count: num(d.Data, "count"), LastAt: last}, nil
}

// Top returns the inviters with the highest referral counts (requires gobale.Lister on Store)
func (t *Tracker) Top(ctx context.Context, limit int) ([]Leader, error) {
	l, ok := t.store.(gobale.Lister)
	if !ok {
		return nil, ErrNoLister
	}
	ids, err := l.List(ctx, t.statsNS)
	if err != nil {
		return nil, err
	}
	out := make([]Leader, 0, len(ids))
	for _, id := range ids {
		st, err := t.Stats(ctx, id)
		if err != nil || st.Count == 0 {
			continue
		}
		out = append(out, Leader{UserID: id, Count: st.Count, LastAt: st.LastAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].UserID < out[j].UserID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Handler records the referral from /start <prefix><inviterID>, runs OnJoin if newly recorded, and calls next handlers
func (t *Tracker) Handler(next ...gobale.Handler) gobale.Handler {
	return func(c *gobale.Ctx) {
		if inviterID, ok := t.Parse(c.StartParam()); ok {
			recorded, err := t.Record(c.Context(), c.UserID(), inviterID)
			if err != nil {
				c.Log().Warn("referral record failed", "err", err)
			} else if recorded && t.onJoin != nil {
				t.onJoin(c, inviterID)
			}
		}
		for _, h := range next {
			h(c)
		}
	}
}

// Mount registers an On().DeepLink("<prefix>*") route that tracks referrals and runs optional follow-up handlers
func (t *Tracker) Mount(next ...gobale.Handler) *Tracker {
	t.bot.On().DeepLink(t.prefix + "*").Do(t.Handler(next...))
	return t
}
