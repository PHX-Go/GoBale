// Package signed protects callback data against tampering, replay and use by other users
package signed

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Verification errors
var (
	ErrFormat   = errors.New("signed: malformed data")
	ErrSig      = errors.New("signed: signature mismatch")
	ErrExpired  = errors.New("signed: data has expired")
	ErrUsed     = errors.New("signed: data was already used")
	ErrTooLong  = errors.New("signed: signed data exceeds 64 bytes")
	ErrBadParts = errors.New("signed: parts must not contain ':'")
)

// Signer signs and verifies callback data
type Signer struct {
	key       []byte
	ttl       time.Duration
	bindUser  bool
	once      bool
	onceStore gobale.OnceStore

	mu   sync.Mutex
	used map[string]int64 // signature -> expiry (unix), in-memory fallback for Once()
}

// New creates a signer; keep the secret private and stable across restarts
func New(secret string) *Signer {
	return &Signer{key: []byte(secret), ttl: time.Hour, bindUser: true, used: map[string]int64{}}
}

// TTL sets how long signed data stays valid (default 1 hour, 0 means forever)
func (s *Signer) TTL(d time.Duration) *Signer { s.ttl = d; return s }

// BindUser makes the data valid only for the user it was signed for (default on)
func (s *Signer) BindUser(on bool) *Signer { s.bindUser = on; return s }

// Once makes each signed value usable a single time
func (s *Signer) Once() *Signer { s.once = true; return s }

// Store sets a Store for Once(); when it implements gobale.OnceStore (such as redisstore),
// one-time tracking survives restarts and works across multiple bot instances.
func (s *Signer) Store(st gobale.Store) *Signer {
	if os, ok := st.(gobale.OnceStore); ok {
		s.onceStore = os
	}
	return s
}

func (s *Signer) mac(user int64, payload, exp string) string {
	m := hmac.New(sha256.New, s.key)
	uid := int64(0)
	if s.bindUser {
		uid = user
	}
	fmt.Fprintf(m, "%d|%s|%s", uid, payload, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:10]
}

// Sign builds "part:part:exp:sig" for a user; the result must fit Bale's 64 byte callback limit
func (s *Signer) Sign(user int64, parts ...any) (string, error) {
	strs := make([]string, len(parts))
	for i, p := range parts {
		strs[i] = fmt.Sprint(p)
		if strings.Contains(strs[i], ":") {
			return "", ErrBadParts
		}
	}
	payload := strings.Join(strs, ":")
	exp := "0"
	if s.ttl > 0 {
		exp = strconv.FormatInt(time.Now().Add(s.ttl).UnixMilli(), 36)
	}
	out := payload + ":" + exp + ":" + s.mac(user, payload, exp)
	if len(out) > 64 {
		return "", fmt.Errorf("%w (%d bytes)", ErrTooLong, len(out))
	}
	return out, nil
}

// MustSign is Sign that panics, handy while building keyboards
func (s *Signer) MustSign(user int64, parts ...any) string {
	d, err := s.Sign(user, parts...)
	if err != nil {
		panic(err)
	}
	return d
}

// Verify checks data for a user and returns the original parts
func (s *Signer) Verify(user int64, data string) ([]string, error) {
	return s.verify(context.Background(), s.onceStore, user, data)
}

// VerifyContext checks data for a user with ctx and returns the original parts
func (s *Signer) VerifyContext(ctx context.Context, user int64, data string) ([]string, error) {
	return s.verify(ctx, s.onceStore, user, data)
}

func (s *Signer) verify(ctx context.Context, os gobale.OnceStore, user int64, data string) ([]string, error) {
	segs := strings.Split(data, ":")
	if len(segs) < 3 {
		return nil, ErrFormat
	}
	sig, exp, parts := segs[len(segs)-1], segs[len(segs)-2], segs[:len(segs)-2]
	payload := strings.Join(parts, ":")
	if subtle.ConstantTimeCompare([]byte(sig), []byte(s.mac(user, payload, exp))) != 1 {
		return nil, ErrSig
	}
	var expAt int64
	if exp != "0" {
		v, err := strconv.ParseInt(exp, 36, 64)
		if err != nil {
			return nil, ErrFormat
		}
		if time.Now().UnixMilli() > v {
			return nil, ErrExpired
		}
		expAt = v
	}
	if s.once {
		if os != nil {
			ttl := s.ttl
			if expAt > 0 {
				rem := time.Until(time.UnixMilli(expAt))
				if rem <= 0 {
					return nil, ErrExpired
				}
				ttl = rem
			}
			if ttl <= 0 {
				ttl = 24 * time.Hour
			}
			created, err := os.SetOnce(ctx, "signed:"+sig+":"+exp, ttl)
			if err != nil {
				return nil, err
			}
			if !created {
				return nil, ErrUsed
			}
			return parts, nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, seen := s.used[sig]; seen {
			return nil, ErrUsed
		}
		if len(s.used) > 4096 {
			now := time.Now().UnixMilli()
			for k, e := range s.used {
				if e != 0 && e < now {
					delete(s.used, k)
				}
			}
		}
		s.used[sig] = expAt
	}
	return parts, nil
}

// On registers a callback route for prefix; fn receives the verified parts after the prefix.
// Invalid, expired or reused data shows an alert and fn is not called.
func (s *Signer) On(bot *gobale.Bot, prefix string, fn func(c *gobale.Ctx, args []string)) {
	os := s.onceStore
	if os == nil {
		os, _ = bot.Store().(gobale.OnceStore)
	}
	bot.On().Callback(prefix + ":*").Do(func(c *gobale.Ctx) {
		parts, err := s.verify(c.Context(), os, c.UserID(), c.CallbackData())
		if err != nil || len(parts) == 0 || parts[0] != prefix {
			msg := "این دکمه معتبر نیست."
			switch err {
			case ErrExpired:
				msg = "این دکمه منقضی شده است."
			case ErrUsed:
				msg = "این دکمه قبلاً استفاده شده است."
			}
			_ = c.Alert(msg)
			return
		}
		fn(c, parts[1:])
	})
}
