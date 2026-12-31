package orders_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
	"github.com/PHX-Go/GoBale/v2/gobaletest"
	"github.com/PHX-Go/GoBale/v2/x/orders"
)

type fixture struct {
	tt     *gobaletest.T
	ord    *orders.Orders
	paid   atomic.Int32
	failed atomic.Int32
	mu     sync.Mutex
	last   *orders.Order
}

func setup(t *testing.T) *fixture {
	f := &fixture{tt: gobaletest.New(t)}
	f.ord = orders.New(f.tt.Bot, orders.Config{
		OnPaid:   func(o *orders.Order, c *gobale.Ctx) { f.paid.Add(1); f.mu.Lock(); f.last = o; f.mu.Unlock() },
		OnFailed: func(o *orders.Order) { f.failed.Add(1) },
	}).Mount()
	f.tt.Bot.On().Cmd("buy").Do(func(c *gobale.Ctx) {
		if _, err := f.ord.Checkout(c, "اشتراک", "یک‌ماهه", 50000, map[string]string{"plan": "m1"}); err != nil {
			c.Say("خطا: " + err.Error())
		}
	})
	return f
}

func payloadOf(t *testing.T, tt *gobaletest.T) string {
	calls := tt.Calls("sendInvoice")
	if len(calls) == 0 {
		t.Fatal("no invoice sent")
	}
	return calls[len(calls)-1].Params["payload"].(string)
}

func TestHappyPathIsIdempotent(t *testing.T) {
	f := setup(t)
	u := f.tt.User(5).Says("/buy")
	p := payloadOf(t, f.tt)
	u.Pays(p, 50000)
	u.Sends(&gobale.Update{Message: &gobale.Message{MessageID: 99, Chat: gobale.Chat{ID: 5, Type: "private"}, From: &gobale.User{ID: 5},
		SuccessfulPayment: &gobale.SuccessfulPayment{InvoicePayload: p, TotalAmount: 50000, ProviderPaymentChargeID: "dup"}}}) // duplicate receipt
	if f.paid.Load() != 1 {
		t.Fatalf("OnPaid ran %d times", f.paid.Load())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.last.Status != orders.Paid || f.last.Meta["plan"] != "m1" || f.last.ChargeID == "" || f.last.User != 5 {
		t.Fatalf("%+v", f.last)
	}
	pc := f.tt.Calls("answerPreCheckoutQuery")
	if len(pc) != 1 || pc[0].Params["ok"] != true {
		t.Fatalf("%v", pc)
	}
}

func TestPreCheckoutRejections(t *testing.T) {
	f := setup(t)
	u := f.tt.User(5).Says("/buy")
	p := payloadOf(t, f.tt)
	check := func(user *gobaletest.Actor, payload string, amount int64) string {
		f.tt.Reset()
		user.Sends(&gobale.Update{PreCheckoutQuery: &gobale.PreCheckoutQuery{ID: "q", From: gobale.User{ID: user.ID}, TotalAmount: amount, InvoicePayload: payload}})
		c := f.tt.Calls("answerPreCheckoutQuery")
		if len(c) != 1 {
			t.Fatal("no answer")
		}
		if c[0].Params["ok"] == true {
			return ""
		}
		return c[0].Params["error_message"].(string)
	}
	if check(u, "garbage", 1) == "" {
		t.Fatal("foreign payload")
	}
	if check(u, p, 49999) == "" {
		t.Fatal("amount tampering must be rejected")
	}
	if check(f.tt.User(6), p, 50000) == "" {
		t.Fatal("another user must not pay this order")
	}
	if check(u, "ord:123456", 50000) == "" {
		t.Fatal("unknown order")
	}
	if check(u, p, 50000) != "" {
		t.Fatal("valid checkout must pass")
	}
	u.Pays(p, 50000)
	if msg := check(u, p, 50000); msg == "" {
		t.Fatal("paid order must not be payable again")
	}
}

func TestReconcileFindsPaidAndFailedAndExpires(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mk := func(user int64) (string, string) {
		f.tt.Reset()
		f.tt.User(user).Says("/buy")
		p := payloadOf(t, f.tt)
		txid := "tx" + p
		f.tt.User(user).Sends(&gobale.Update{PreCheckoutQuery: &gobale.PreCheckoutQuery{ID: txid, From: gobale.User{ID: user}, TotalAmount: 50000, InvoicePayload: p}})
		return p, txid
	}
	_, paidTx := mk(1)
	_, failedTx := mk(2)
	f.tt.Reset()
	f.tt.User(3).Says("/buy") // stays pending forever
	f.tt.Stub("inquireTransaction", `{"ok":true,"result":{"id":"x","status":"pending"}}`)
	if n, _ := f.ord.Reconcile(ctx, 0, time.Hour); n != 0 {
		t.Fatalf("pending transactions must not change: %d", n)
	}
	_ = paidTx
	_ = failedTx
	f.tt.Stub("inquireTransaction", `{"ok":true,"result":{"id":"x","status":"paid"}}`)
	n, err := f.ord.Reconcile(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// both authorized orders look paid to the stub, the pending one expires
	if n != 3 || f.paid.Load() != 2 || f.failed.Load() != 1 {
		t.Fatalf("changed=%d paid=%d failed=%d", n, f.paid.Load(), f.failed.Load())
	}
	// second pass changes nothing
	if n, _ := f.ord.Reconcile(ctx, 0, 0); n != 0 || f.paid.Load() != 2 {
		t.Fatalf("not idempotent: %d %d", n, f.paid.Load())
	}
}

func TestCreateValidation(t *testing.T) {
	f := setup(t)
	if _, err := f.ord.Create(context.Background(), 1, 1, "x", 0, nil); err == nil {
		t.Fatal("zero amount")
	}
}

func TestRefundPartialThenRest(t *testing.T) {
	f := setup(t)
	u := f.tt.User(5).Says("/buy")
	p := payloadOf(t, f.tt)
	u.Pays(p, 50000)
	f.mu.Lock()
	id := f.last.ID
	f.mu.Unlock()
	ctx := context.Background()
	if err := f.ord.Refund(ctx, id, 20000); err != nil {
		t.Fatal(err)
	}
	if o, _ := f.ord.Get(ctx, id); o.Status != orders.Paid || o.Meta["refunded"] != "20000" {
		t.Fatalf("%+v", o)
	}
	if err := f.ord.Refund(ctx, id, 40000); err == nil {
		t.Fatal("over refund accepted")
	}
	if err := f.ord.Refund(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	if o, _ := f.ord.Get(ctx, id); o.Status != orders.Refunded {
		t.Fatalf("%+v", o)
	}
	calls := f.tt.Calls("refundTransaction")
	if len(calls) != 2 || calls[1].Params["amount"].(float64) != 30000 {
		t.Fatalf("%v", calls)
	}
}
