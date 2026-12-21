package gobale

import (
	"context"
	"errors"
	"fmt"
)

// TestWalletToken is the sandbox provider token: it behaves like a real one but moves no money.
// Only the current owner of the bot can pay with it (check done when the payment starts), so test with the owner account.
const TestWalletToken = "WALLET-TEST-1111111111111111"

// PayChain groups wallet payment methods
type PayChain struct {
	b    *Bot
	ctx  context.Context
	chat any
}

// Pay opens the payment chain towards a chat
func (b *Bot) Pay(chat any) *PayChain { return &PayChain{b: b, ctx: b.workCtx, chat: chat} }

// Pay opens the payment chain towards the current chat
func (c *Ctx) Pay() *PayChain { return &PayChain{b: c.Bot, ctx: c.ctx, chat: c.ChatID()} }

// InvoiceChain builds a money request message
type InvoiceChain struct {
	p       *PayChain
	title   string
	desc    string
	payload string
	token   string
	prices  []LabeledPrice
	photo   string
	replyTo int64
	thread  int64
	link    bool
}

// Invoice starts a money request message; amounts are in IRR (rial)
func (p *PayChain) Invoice(title, description, payload, providerToken string) *InvoiceChain {
	return &InvoiceChain{p: p, title: title, desc: description, payload: payload, token: providerToken}
}

// Price adds one priced line
func (i *InvoiceChain) Price(label string, amount int64) *InvoiceChain {
	i.prices = append(i.prices, LabeledPrice{Label: label, Amount: amount})
	return i
}

// Photo sets the product image URL
func (i *InvoiceChain) Photo(url string) *InvoiceChain {
	i.photo = url
	return i
}

// ReplyTo replies to a message
func (i *InvoiceChain) ReplyTo(id int64) *InvoiceChain {
	i.replyTo = id
	return i
}

// Thread sends into a topic
func (i *InvoiceChain) Thread(id int64) *InvoiceChain {
	i.thread = id
	return i
}

func (i *InvoiceChain) validate() error {
	switch {
	case n(i.title) < 1 || n(i.title) > 32:
		return errors.New("gobale: invoice title must be 1-32 characters")
	case n(i.desc) < 1 || n(i.desc) > 255:
		return errors.New("gobale: invoice description must be 1-255 characters")
	case len(i.payload) < 1 || len(i.payload) > 128:
		return errors.New("gobale: invoice payload must be 1-128 bytes")
	case i.token == "":
		return errors.New("gobale: invoice provider token is empty")
	case len(i.prices) == 0:
		return errors.New("gobale: invoice needs at least one price")
	}
	var total int64
	for _, p := range i.prices {
		total += p.Amount
	}
	if total <= 0 {
		return fmt.Errorf("gobale: invoice total must be positive, got %d", total)
	}
	return nil
}

func n(s string) int { return len([]rune(s)) }

func (i *InvoiceChain) params() map[string]any {
	p := map[string]any{
		"title": i.title, "description": i.desc, "payload": i.payload,
		"provider_token": i.token, "prices": i.prices,
	}
	return p
}

// Go sends the invoice message
func (i *InvoiceChain) Go() (*Message, error) {
	if err := i.validate(); err != nil {
		return nil, err
	}
	chat, err := resolveChat(i.p.chat)
	if err != nil {
		return nil, err
	}
	call := newCall[*Message](i.p.b, "sendInvoice").Context(i.p.ctx)
	for k, v := range i.params() {
		call.Param(k, v)
	}
	call.Param("chat_id", chat)
	if i.photo != "" {
		call.Param("photo_url", i.photo)
	}
	if i.replyTo != 0 {
		call.Param("reply_to_message_id", i.replyTo)
	}
	if i.thread != 0 {
		call.Param("message_thread_id", i.thread)
	}
	return call.Go()
}

// Link creates a payment id for Bale mini apps (openInvoice).
// Never confirm an order from the mini app callback or the invoiceClosed event: only the SuccessfulPayment update is proof.
func (i *InvoiceChain) Link() (string, error) {
	if err := i.validate(); err != nil {
		return "", err
	}
	call := newCall[string](i.p.b, "createInvoiceLink").Context(i.p.ctx)
	for k, v := range i.params() {
		call.Param(k, v)
	}
	return call.Go()
}

// Inquire checks the state of a transaction by id
func (p *PayChain) Inquire(transactionID string) *Call[*Transaction] {
	return newCall[*Transaction](p.b, "inquireTransaction").Context(p.ctx).Param("transaction_id", transactionID)
}

// Checkout returns the pre-checkout query of the current update
func (c *Ctx) Checkout() *PreCheckoutQuery { return c.Update.PreCheckoutQuery }

// CheckoutChain answers a pre-checkout query
type CheckoutChain struct {
	c   *Ctx
	ok  bool
	msg string
}

// PreCheckout opens the answer chain; reply within 10 seconds or the payment is cancelled
func (c *Ctx) PreCheckout() *CheckoutChain { return &CheckoutChain{c: c, ok: true} }

// OK approves the payment
func (p *CheckoutChain) OK() *CheckoutChain {
	p.ok, p.msg = true, ""
	return p
}

// Reject declines the payment and shows msg to the user
func (p *CheckoutChain) Reject(msg string) *CheckoutChain {
	p.ok, p.msg = false, msg
	return p
}

// Go sends the answer
func (p *CheckoutChain) Go() (bool, error) {
	q := p.c.Update.PreCheckoutQuery
	if q == nil {
		return false, errors.New("gobale: not a pre_checkout_query update")
	}
	if !p.ok && p.msg == "" {
		p.msg = "پرداخت امکان‌پذیر نیست"
	}
	call := newCall[bool](p.c.Bot, "answerPreCheckoutQuery").Context(p.c.ctx).
		Param("pre_checkout_query_id", q.ID).Param("ok", p.ok)
	if !p.ok {
		call.Param("error_message", p.msg)
	}
	return call.Go()
}
