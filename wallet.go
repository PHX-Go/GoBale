package gobale

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MinRefund is the smallest partial refund Bale accepts, in IRR
const MinRefund int64 = 1000

// Refund is the result of refundTransaction
type Refund struct {
	ID     FlexString `json:"id"`
	UserID int64      `json:"user_id"`
	Amount int64      `json:"amount"`
}

// WalletRecord is one line of getWalletTransactions
type WalletRecord struct {
	Amount          int64 `json:"amount"`
	TransactionType int   `json:"transaction_type"` // for example 178 charge, 184 transfer, 187 withdrawal
	Date            int64 `json:"date"`             // Unix milliseconds
	CreditDebit     int   `json:"creditDebit"`      // 1 deposit, 0 (or absent) withdrawal
	ApprovalCode    int64 `json:"approval_code"`
}

// WalletRecords is one page of wallet history
type WalletRecords struct {
	Records []WalletRecord `json:"records"`
}

// WalletBalance is the result of getWalletBalance
type WalletBalance struct {
	Balance             int64  `json:"balance"`
	Currency            string `json:"currency"`
	IBAN                string `json:"iban"`
	DailyCashoutEnabled bool   `json:"daily_cashout_enabled"`
}

// Settlement is the accepted settlement request; success does not mean the money has arrived
type Settlement struct {
	ReferenceID FlexString `json:"reference_id"`
	Amount      int64      `json:"amount"`
	FeeAmount   int64      `json:"fee_amount"`
	Currency    string     `json:"currency"`
	IBAN        string     `json:"iban"`
}

// Settlement statuses returned by inquireSettlement
const (
	SettlementPending = "pending"
	SettlementSettled = "settled"
	SettlementFailed  = "failed"
)

// SettlementStatus is the result of inquireSettlement
type SettlementStatus struct {
	Status          string     `json:"status"`
	ReferenceID     FlexString `json:"reference_id"`
	Amount          int64      `json:"amount"`
	Currency        string     `json:"currency"`
	CreatedAtUnixMS int64      `json:"created_at_unix_ms"`
}

// DailyCashout is the result of setDailyCashout
type DailyCashout struct {
	Enabled bool `json:"enabled"`
}

// FlexString decodes an id that may arrive as a JSON string or number
type FlexString string

// UnmarshalJSON implements json.Unmarshaler
func (f *FlexString) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = FlexString(n)
	return nil
}

// Refund returns all (amount 0) or part of a payment to the payer. transactionID is
// SuccessfulPayment.TelegramPaymentChargeID. Every call is a new refund: if no response arrives,
// check Inquire before calling again.
func (p *PayChain) Refund(userID int64, transactionID string, amount int64) *Call[*Refund] {
	if userID <= 0 || transactionID == "" {
		return failCall[*Refund](p.b, errors.New("gobale: refund needs a user id and a transaction id"))
	}
	if amount != 0 && amount < MinRefund {
		return failCall[*Refund](p.b, fmt.Errorf("gobale: refund amount must be 0 (full) or at least %d IRR", MinRefund))
	}
	c := newCall[*Refund](p.b, "refundTransaction").Context(p.ctx).Param("user_id", userID).Param("transaction_id", transactionID)
	if amount != 0 {
		c.Param("amount", amount)
	}
	return c
}

// RefundStar refunds a whole payment through the Telegram compatible refundStarPayment
func (p *PayChain) RefundStar(userID int64, chargeID string) *Call[bool] {
	if userID <= 0 || chargeID == "" {
		return failCall[bool](p.b, errors.New("gobale: refund needs a user id and a charge id"))
	}
	return newCall[bool](p.b, "refundStarPayment").Context(p.ctx).Param("user_id", userID).Param("telegram_payment_charge_id", chargeID)
}

// WalletChain groups the wallet methods of one provider token
type WalletChain struct {
	b     *Bot
	ctx   context.Context
	token string
}

// Wallet opens the wallet chain. Balance, Settle, InquireSettlement and DailyCashout work only with the
// bot's own new commercial wallet.
func (b *Bot) Wallet(providerToken string) *WalletChain {
	return &WalletChain{b: b, ctx: b.workCtx, token: providerToken}
}

// Context sets the request context
func (w *WalletChain) Context(ctx context.Context) *WalletChain {
	if ctx != nil {
		w.ctx = ctx
	}
	return w
}

func walletCall[T any](w *WalletChain, method string) *Call[T] {
	if strings.TrimSpace(w.token) == "" {
		return failCall[T](w.b, errors.New("gobale: wallet provider token is empty"))
	}
	return newCall[T](w.b, method).Context(w.ctx).Param("provider_token", w.token)
}

// Balance calls getWalletBalance
func (w *WalletChain) Balance() *Call[*WalletBalance] {
	return walletCall[*WalletBalance](w, "getWalletBalance")
}

// Settle pays the whole withdrawable balance to the registered IBAN. requestID must be a fresh UUID
// (see NewRequestID): store it first, and after a lost response call InquireSettlement with it.
func (w *WalletChain) Settle(requestID string) *Call[*Settlement] {
	if requestID == "" {
		return failCall[*Settlement](w.b, errors.New("gobale: settlement needs a request id"))
	}
	return walletCall[*Settlement](w, "settlement").Param("request_id", requestID)
}

// InquireSettlement calls inquireSettlement
func (w *WalletChain) InquireSettlement(requestID string) *Call[*SettlementStatus] {
	if requestID == "" {
		return failCall[*SettlementStatus](w.b, errors.New("gobale: settlement needs a request id"))
	}
	return walletCall[*SettlementStatus](w, "inquireSettlement").Param("request_id", requestID)
}

// DailyCashout turns the automatic daily settlement on or off
func (w *WalletChain) DailyCashout(enabled bool) *Call[*DailyCashout] {
	return walletCall[*DailyCashout](w, "setDailyCashout").Param("enabled", enabled)
}

// NewRequestID returns a random UUID (version 4) for Settle
func NewRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// WalletHistoryChain builds getWalletTransactions
type WalletHistoryChain struct {
	w          *WalletChain
	page, size int
	from, to   time.Time
}

// Transactions opens the wallet history query
func (w *WalletChain) Transactions() *WalletHistoryChain { return &WalletHistoryChain{w: w} }

// Page selects the page (1-100, default 1)
func (h *WalletHistoryChain) Page(n int) *WalletHistoryChain { h.page = n; return h }

// Size sets the page size (1-100, default 50)
func (h *WalletHistoryChain) Size(n int) *WalletHistoryChain { h.size = n; return h }

// Between limits the time range; both ends are required
func (h *WalletHistoryChain) Between(from, to time.Time) *WalletHistoryChain {
	h.from, h.to = from, to
	return h
}

// Go runs the query
func (h *WalletHistoryChain) Go() (*WalletRecords, error) {
	if h.page < 0 || h.page > 100 || h.size < 0 || h.size > 100 {
		return nil, errors.New("gobale: wallet page and size must be 1-100")
	}
	if h.from.IsZero() != h.to.IsZero() {
		return nil, errors.New("gobale: Between() needs both ends")
	}
	c := walletCall[*WalletRecords](h.w, "getWalletTransactions")
	if h.page > 0 {
		c.Param("page_number", h.page)
	}
	if h.size > 0 {
		c.Param("page_size", h.size)
	}
	if !h.from.IsZero() {
		c.Param("from_date", h.from.UnixMilli()).Param("to_date", h.to.UnixMilli())
	}
	return c.Go()
}
