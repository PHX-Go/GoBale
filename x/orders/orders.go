// Package orders manages the payment lifecycle: create, invoice, pre-checkout validation, idempotent receipt
// handling and reconciliation of stuck transactions through inquireTransaction
package orders

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Status of an order
type Status string

// Order statuses
const (
	Pending    Status = "pending"    // created, not yet confirmed by the wallet
	Authorized Status = "authorized" // pre-checkout approved, waiting for the receipt
	Paid       Status = "paid"
	Failed     Status = "failed"
	Cancelled  Status = "cancelled"
	Refunded   Status = "refunded"
)

// Order is a purchase
type Order struct {
	ID       int64
	Chat     int64
	User     int64
	Title    string
	Amount   int64 // IRR
	Status   Status
	TxID     string // pre-checkout id, used for inquireTransaction
	ChargeID string // provider charge id of the receipt
	Created  time.Time
	Updated  time.Time
	Meta     map[string]string
}

// Config configures the order manager
type Config struct {
	ProviderToken string
	// OnPaid is called exactly once per paid order; c is nil when payment was found by Reconcile
	OnPaid func(o *Order, c *gobale.Ctx)
	// OnFailed is called when an order ends as failed, cancelled or (found by Reconcile) refunded
	OnFailed func(o *Order)
}

// Orders is the manager
type Orders struct {
	bot   *gobale.Bot
	store gobale.Store
	ns    int64
	cfg   Config

	locks [256]sync.Mutex
}

// New creates the manager; call Mount to register the payment routes
func New(bot *gobale.Bot, cfg Config) *Orders {
	if cfg.ProviderToken == "" {
		cfg.ProviderToken = gobale.TestWalletToken
	}
	return &Orders{bot: bot, store: bot.Store(), ns: gobale.Namespace(4), cfg: cfg}
}

func newID() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.BigEndian.Uint64(b[:])>>12) + 1
}

func (o *Orders) lock(ctx context.Context, id int64) (func(), bool) {
	mu := &o.locks[uint64(id)%uint64(len(o.locks))]
	mu.Lock()
	lk, isDist := o.store.(gobale.Locker)
	if !isDist {
		return mu.Unlock, true
	}
	key := "order:" + strconv.FormatInt(id, 10)
	deadline := time.Now().Add(3 * time.Second)
	for {
		distUnlock, ok, err := lk.Acquire(ctx, key, 15*time.Second)
		if err == nil && ok {
			return func() {
				distUnlock()
				mu.Unlock()
			}, true
		}
		if err != nil || time.Now().After(deadline) || ctx.Err() != nil {
			mu.Unlock()
			return nil, false
		}
		t := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			mu.Unlock()
			return nil, false
		case <-t.C:
		}
	}
}

func save(ctx context.Context, o *Orders, ord *Order) error {
	ord.Updated = time.Now()
	meta := map[string]any{}
	for k, v := range ord.Meta {
		meta[k] = v
	}
	return o.store.Save(ctx, gobale.SessionKey{Chat: o.ns, User: ord.ID}, &gobale.SessionData{State: string(ord.Status), Data: map[string]any{
		"chat": ord.Chat, "user": ord.User, "title": ord.Title, "amount": ord.Amount, "tx": ord.TxID, "charge": ord.ChargeID,
		"created": ord.Created.UnixMilli(), "updated": ord.Updated.UnixMilli(), "meta": meta,
	}})
}

func num(d map[string]any, k string) int64 {
	switch n := d[k].(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// Get returns an order or nil
func (o *Orders) Get(ctx context.Context, id int64) (*Order, error) {
	d, err := o.store.Load(ctx, gobale.SessionKey{Chat: o.ns, User: id})
	if err != nil || d == nil {
		return nil, err
	}
	s := func(k string) string { v, _ := d.Data[k].(string); return v }
	ord := &Order{ID: id, Chat: num(d.Data, "chat"), User: num(d.Data, "user"), Title: s("title"), Amount: num(d.Data, "amount"),
		Status: Status(d.State), TxID: s("tx"), ChargeID: s("charge"),
		Created: time.UnixMilli(num(d.Data, "created")), Updated: time.UnixMilli(num(d.Data, "updated")), Meta: map[string]string{}}
	if m, ok := d.Data["meta"].(map[string]any); ok {
		for k, v := range m {
			ord.Meta[k], _ = v.(string)
		}
	}
	return ord, nil
}

// Create stores a new pending order
func (o *Orders) Create(ctx context.Context, chat, user int64, title string, amount int64, meta map[string]string) (*Order, error) {
	if amount <= 0 {
		return nil, errors.New("orders: amount must be positive")
	}
	ord := &Order{ID: newID(), Chat: chat, User: user, Title: title, Amount: amount, Status: Pending, Created: time.Now(), Meta: meta}
	return ord, save(ctx, o, ord)
}

func payload(id int64) string { return "ord:" + strconv.FormatInt(id, 10) }

func parsePayload(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "ord:")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil
}

// Checkout creates an order and sends its invoice to the current chat
func (o *Orders) Checkout(c *gobale.Ctx, title, description string, amount int64, meta map[string]string) (*Order, error) {
	ord, err := o.Create(c.Context(), c.ChatID(), c.UserID(), title, amount, meta)
	if err != nil {
		return nil, err
	}
	_, err = c.Pay().Invoice(title, description, payload(ord.ID), o.cfg.ProviderToken).Price(title, amount).Go()
	if err != nil {
		ord.Status = Cancelled
		_ = save(c.Context(), o, ord)
		return nil, err
	}
	return ord, nil
}

// Mount registers pre-checkout validation and receipt handling
func (o *Orders) Mount() *Orders {
	o.bot.On().PreCheckout().Do(func(c *gobale.Ctx) {
		q := c.Checkout()
		id, ok := parsePayload(q.InvoicePayload)
		if !ok {
			_, _ = c.PreCheckout().Reject("سفارش نامعتبر است").Go()
			return
		}
		unlock, locked := o.lock(c.Context(), id)
		if !locked {
			_, _ = c.PreCheckout().Reject("خطای موقت؛ دوباره تلاش کنید").Go()
			return
		}
		defer unlock()
		ord, err := o.Get(c.Context(), id)
		switch {
		case err != nil:
			_, _ = c.PreCheckout().Reject("خطای موقت؛ دوباره تلاش کنید").Go()
		case ord == nil || ord.User != q.From.ID || ord.Amount != q.TotalAmount:
			_, _ = c.PreCheckout().Reject("اطلاعات سفارش مطابقت ندارد").Go()
		case ord.Status == Paid || ord.Status == Refunded:
			_, _ = c.PreCheckout().Reject("این سفارش قبلاً پرداخت شده است").Go()
		case ord.Status != Pending && ord.Status != Authorized:
			_, _ = c.PreCheckout().Reject("این سفارش دیگر معتبر نیست").Go()
		default:
			ord.Status, ord.TxID = Authorized, q.ID
			if err := save(c.Context(), o, ord); err != nil {
				_, _ = c.PreCheckout().Reject("خطای موقت؛ دوباره تلاش کنید").Go()
				return
			}
			_, _ = c.PreCheckout().OK().Go()
		}
	})
	o.bot.On().Payment().Do(func(c *gobale.Ctx) {
		p := c.Message.SuccessfulPayment
		id, ok := parsePayload(p.InvoicePayload)
		if !ok {
			return // not one of ours
		}
		o.markPaid(c.Context(), id, p.ProviderPaymentChargeID, p.TotalAmount, c)
	})
	return o
}

// markPaid finishes an order exactly once, whoever notices the payment first
func (o *Orders) markPaid(ctx context.Context, id int64, charge string, amount int64, c *gobale.Ctx) bool {
	unlock, locked := o.lock(ctx, id)
	if !locked {
		return false
	}
	ord, err := o.Get(ctx, id)
	if err != nil || ord == nil || ord.Status == Paid || ord.Status == Refunded || amount != ord.Amount {
		unlock()
		if ord != nil && ord.Status == Paid {
			o.bot.Logger().Debug("duplicate payment receipt ignored", "order", id)
		}
		return false
	}
	ord.Status, ord.ChargeID = Paid, charge
	if err := save(ctx, o, ord); err != nil {
		unlock()
		o.bot.Logger().Error("saving paid order failed", "order", id, "err", err)
		return false
	}
	unlock()
	if o.cfg.OnPaid != nil {
		o.cfg.OnPaid(ord, c)
	}
	return true
}

func (o *Orders) fail(ctx context.Context, ord *Order, st Status) bool {
	ord.Status = st
	return save(ctx, o, ord) == nil
}

// Reconcile settles orders whose receipt never arrived: authorized orders older than grace are checked with
// inquireTransaction, pending orders older than expire are cancelled. It returns how many orders changed.
func (o *Orders) Reconcile(ctx context.Context, grace, expire time.Duration) (int, error) {
	l, ok := o.store.(gobale.Lister)
	if !ok {
		return 0, errors.New("orders: the Store does not implement gobale.Lister")
	}
	ids, err := l.List(ctx, o.ns)
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return changed, ctx.Err()
		}
		ord, err := o.Get(ctx, id)
		if err != nil || ord == nil {
			continue
		}
		age := time.Since(ord.Updated)
		switch {
		case ord.Status == Authorized && ord.TxID != "" && age >= grace:
			tx, err := o.bot.Pay(0).Inquire(ord.TxID).Context(ctx).Go()
			if err != nil || tx == nil {
				continue
			}
			switch tx.Status {
			case gobale.TxPaid, gobale.TxPartiallyRefunded:
				if o.markPaid(ctx, id, tx.ProviderPaymentChargeID, ord.Amount, nil) {
					changed++
				}
			case gobale.TxFailed, gobale.TxRejected, gobale.TxRefunded:
				final := Failed
				if tx.Status == gobale.TxRefunded {
					final = Refunded
				}
				unlock, locked := o.lock(ctx, id)
				if !locked {
					continue
				}
				cur, _ := o.Get(ctx, id)
				ok := cur != nil && cur.Status == Authorized && o.fail(ctx, cur, final)
				unlock()
				if ok {
					changed++
					if o.cfg.OnFailed != nil {
						o.cfg.OnFailed(cur)
					}
				}
			}
		case ord.Status == Pending && age >= expire:
			unlock, locked := o.lock(ctx, id)
			if !locked {
				continue
			}
			cur, _ := o.Get(ctx, id)
			ok := cur != nil && cur.Status == Pending && o.fail(ctx, cur, Cancelled)
			unlock()
			if ok {
				changed++
				if o.cfg.OnFailed != nil {
					o.cfg.OnFailed(cur)
				}
			}
		}
	}
	return changed, nil
}

// Refund returns all (amount 0) or part of a paid order to the payer and records it. The order becomes
// Refunded once the whole amount has been returned; partial totals are kept in Meta["refunded"].
// If the call fails without an answer, check Pay().Inquire(order.TxID) before trying again.
func (o *Orders) Refund(ctx context.Context, id, amount int64) error {
	unlock, locked := o.lock(ctx, id)
	if !locked {
		return errors.New("orders: order is busy")
	}
	defer unlock()
	ord, err := o.Get(ctx, id)
	if err != nil {
		return err
	}
	if ord == nil || ord.Status != Paid || ord.TxID == "" {
		return errors.New("orders: only a paid order can be refunded")
	}
	done, _ := strconv.ParseInt(ord.Meta["refunded"], 10, 64)
	left := ord.Amount - done
	if amount < 0 || amount > left {
		return errors.New("orders: refund exceeds the remaining amount")
	}
	if amount == 0 {
		amount = left
	}
	send := amount
	if done == 0 && amount == ord.Amount {
		send = 0 // full refund
	}
	if _, err := o.bot.Pay(ord.User).Refund(ord.User, ord.TxID, send).Context(ctx).Go(); err != nil {
		return err
	}
	done += amount
	if ord.Meta == nil {
		ord.Meta = map[string]string{}
	}
	ord.Meta["refunded"] = strconv.FormatInt(done, 10)
	if done >= ord.Amount {
		ord.Status = Refunded
	}
	return save(ctx, o, ord)
}

// StartReconciler runs Reconcile every interval until ctx ends
func (o *Orders) StartReconciler(ctx context.Context, every, grace, expire time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := o.Reconcile(ctx, grace, expire); err != nil {
					o.bot.Logger().Warn("order reconcile failed", "err", err)
				} else if n > 0 {
					o.bot.Logger().Info("orders reconciled", "changed", n)
				}
			}
		}
	}()
}
