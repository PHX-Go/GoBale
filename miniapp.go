package gobale

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WebAppUser is the user block of mini app initData
type WebAppUser struct {
	ID              int64  `json:"id"`
	FirstName       string `json:"first_name"`
	Username        string `json:"username,omitempty"`
	AllowsWriteToPM bool   `json:"allows_write_to_pm,omitempty"`
	PhotoURL        string `json:"photo_url,omitempty"`
}

// InitData is verified data handed to a mini app on launch
type InitData struct {
	QueryID      string
	User         *WebAppUser
	ChatType     string // sender, private, group or channel (only for main mini app and direct links)
	ChatInstance string
	AuthDate     time.Time
	StartParam   string
	Raw          url.Values
}

// MiniAppChain validates initData sent by a mini app frontend
type MiniAppChain struct {
	b      *Bot
	data   string
	maxAge time.Duration
}

// MiniApp opens the mini app validation chain
func (b *Bot) MiniApp() *MiniAppChain { return &MiniAppChain{b: b, maxAge: 24 * time.Hour} }

// Verify sets the raw Bale.WebApp.initData string
func (m *MiniAppChain) Verify(initData string) *MiniAppChain {
	m.data = initData
	return m
}

// MaxAge sets how old initData may be, protecting against replays (default 24h, 0 disables)
func (m *MiniAppChain) MaxAge(d time.Duration) *MiniAppChain {
	m.maxAge = d
	return m
}

// Go checks the HMAC signature and expiry and returns the parsed data
func (m *MiniAppChain) Go() (*InitData, error) {
	vals, err := url.ParseQuery(m.data)
	if err != nil {
		return nil, ErrBadInitData
	}
	hash := vals.Get("hash")
	if hash == "" {
		return nil, ErrBadInitData
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + vals.Get(k)
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(m.b.tr.token))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(hash))) {
		return nil, ErrBadInitData
	}
	out := &InitData{
		QueryID:      vals.Get("query_id"),
		ChatType:     vals.Get("chat_type"),
		ChatInstance: vals.Get("chat_instance"),
		StartParam:   vals.Get("start_param"),
		Raw:          vals,
	}
	if ts, err := strconv.ParseInt(vals.Get("auth_date"), 10, 64); err == nil {
		out.AuthDate = time.Unix(ts, 0)
	}
	if m.maxAge > 0 && (out.AuthDate.IsZero() || time.Since(out.AuthDate) > m.maxAge) {
		return nil, ErrExpiredInitData
	}
	if raw := vals.Get("user"); raw != "" {
		var u WebAppUser
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			return nil, ErrBadInitData
		}
		out.User = &u
	}
	return out, nil
}

type miniAppKey struct{}

// Middleware protects an http.Handler: it reads "Authorization: bale <initData>" (or the X-Init-Data header)
func (m *MiniAppChain) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-Init-Data")
		if h := r.Header.Get("Authorization"); raw == "" && h != "" {
			if _, v, ok := strings.Cut(h, " "); ok {
				raw = v
			}
		}
		d, err := (&MiniAppChain{b: m.b, data: raw, maxAge: m.maxAge}).Go()
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), miniAppKey{}, d)))
	})
}

// MiniAppData returns the verified data stored by Middleware
func MiniAppData(ctx context.Context) *InitData {
	d, _ := ctx.Value(miniAppKey{}).(*InitData)
	return d
}

// VerifiedPhone returns the phone of a shared contact only when it belongs to the sender;
// never trust a phone number without this check
func (c *Ctx) VerifiedPhone() (string, bool) {
	if c.Message == nil || c.Message.Contact == nil || c.Message.From == nil {
		return "", false
	}
	if c.Message.Contact.UserID == 0 || c.Message.Contact.UserID != c.Message.From.ID {
		return "", false
	}
	return c.Message.Contact.PhoneNumber, true
}

// WebAppData returns the payload sent by a mini app through sendData
func (c *Ctx) WebAppData() string {
	if c.Message != nil && c.Message.WebAppData != nil {
		return c.Message.WebAppData.Data
	}
	return ""
}
