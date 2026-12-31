// Package redisstore persists GoBale sessions in Redis with no third-party dependency.
//
// Use the built-in minimal client:
//
//	conn := redisstore.Dial("127.0.0.1:6379", redisstore.Options{Password: "..."})
//	bot := gobale.New(token).Store(redisstore.New(conn, 24*time.Hour)).MustGo()
//
// or wrap go-redis / rueidis by implementing the three-method Client interface.
package redisstore

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Client is the tiny surface the store needs from any Redis library
type Client interface {
	// Get returns ok=false when the key does not exist
	Get(ctx context.Context, key string) (val string, ok bool, err error)
	// Set stores val; ttl <= 0 means no expiry
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// AtomicClient is an optional extension of Client enabling distributed locks (gobale.Locker)
// and atomic single-use keys (gobale.OnceStore). The built-in Conn implements it.
type AtomicClient interface {
	SetNX(ctx context.Context, key, val string, ttl time.Duration) (created bool, err error)
	DelIfMatch(ctx context.Context, key, val string) error
}

// MGetClient is an optional extension of Client for batch reads (used by LoadAll to avoid N+1 GET calls).
// The built-in Conn implements it.
type MGetClient interface {
	MGet(ctx context.Context, keys []string) (vals []string, found []bool, err error)
}

// Store implements gobale.Store on top of a Client
type Store struct {
	c      Client
	ttl    time.Duration
	prefix string
}

// New creates a store; sessions expire ttl after their last write (0 keeps them)
func New(c Client, ttl time.Duration) *Store { return &Store{c: c, ttl: ttl, prefix: "gobale:sess:"} }

// Prefix changes the key prefix (default "gobale:sess:")
func (s *Store) Prefix(p string) *Store {
	s.prefix = p
	return s
}

func (s *Store) key(k gobale.SessionKey) string { return s.prefix + k.String() }

// Load implements gobale.Store
func (s *Store) Load(ctx context.Context, key gobale.SessionKey) (*gobale.SessionData, error) {
	v, ok, err := s.c.Get(ctx, s.key(key))
	if err != nil || !ok {
		return nil, err
	}
	var d gobale.SessionData
	if err := json.Unmarshal([]byte(v), &d); err != nil {
		return nil, fmt.Errorf("redisstore: corrupt session %s: %w", key, err)
	}
	return &d, nil
}

// Save implements gobale.Store
func (s *Store) Save(ctx context.Context, key gobale.SessionKey, d *gobale.SessionData) error {
	c := *d
	c.Updated = time.Now()
	raw, err := json.Marshal(&c)
	if err != nil {
		return err
	}
	ttl := s.ttl
	if gobale.IsReserved(key.Chat) {
		ttl = 0
	}
	return s.c.Set(ctx, s.key(key), string(raw), ttl)
}

// Delete implements gobale.Store
func (s *Store) Delete(ctx context.Context, key gobale.SessionKey) error {
	return s.c.Del(ctx, s.key(key))
}

// SetOnce implements gobale.OnceStore when the underlying Client implements AtomicClient
func (s *Store) SetOnce(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ac, ok := s.c.(AtomicClient)
	if !ok {
		return false, errors.New("redisstore: client does not support atomic SetNX")
	}
	return ac.SetNX(ctx, s.prefix+"once:"+key, "1", ttl)
}

// Acquire implements gobale.Locker when the underlying Client implements AtomicClient
func (s *Store) Acquire(ctx context.Context, key string, ttl time.Duration) (func(), bool, error) {
	ac, ok := s.c.(AtomicClient)
	if !ok {
		return nil, false, errors.New("redisstore: client does not support atomic locks")
	}
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])
	fullKey := s.prefix + "lock:" + key
	created, err := ac.SetNX(ctx, fullKey, tok, ttl)
	if err != nil || !created {
		return nil, false, err
	}
	var once sync.Once
	unlock := func() {
		once.Do(func() {
			dctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = ac.DelIfMatch(dctx, fullKey, tok)
			cancel()
		})
	}
	return unlock, true, nil
}

// Scanner is the optional Client capability that enables Lister
type Scanner interface {
	// Scan returns every key matching a glob pattern
	Scan(ctx context.Context, pattern string) ([]string, error)
}

// List implements gobale.Lister when the client can scan keys (the built-in Conn can)
func (s *Store) List(ctx context.Context, chat int64) ([]int64, error) {
	sc, ok := s.c.(Scanner)
	if !ok {
		return nil, errors.New("redisstore: client does not support key scanning")
	}
	pre := s.prefix + strconv.FormatInt(chat, 10) + ":"
	keys, err := sc.Scan(ctx, pre+"*")
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(keys))
	for _, k := range keys {
		if id, err := strconv.ParseInt(strings.TrimPrefix(k, pre), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

// LoadAll implements gobale.BatchLoader when the client implements Scanner; it uses MGET in chunks
// when the client also implements MGetClient (the built-in Conn does) and falls back to Get otherwise.
func (s *Store) LoadAll(ctx context.Context, chat int64) (map[int64]*gobale.SessionData, error) {
	sc, ok := s.c.(Scanner)
	if !ok {
		return nil, errors.New("redisstore: client does not support key scanning")
	}
	pre := s.prefix + strconv.FormatInt(chat, 10) + ":"
	keys, err := sc.Scan(ctx, pre+"*")
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(keys))
	validKeys := make([]string, 0, len(keys))
	for _, k := range keys {
		if id, err := strconv.ParseInt(strings.TrimPrefix(k, pre), 10, 64); err == nil {
			ids = append(ids, id)
			validKeys = append(validKeys, k)
		}
	}
	out := make(map[int64]*gobale.SessionData, len(ids))
	if len(validKeys) == 0 {
		return out, nil
	}
	if mg, ok := s.c.(MGetClient); ok {
		const chunkSize = 500
		for i := 0; i < len(validKeys); i += chunkSize {
			end := min(i+chunkSize, len(validKeys))
			vals, found, err := mg.MGet(ctx, validKeys[i:end])
			if err != nil {
				return nil, err
			}
			for j := range vals {
				if !found[j] {
					continue
				}
				var d gobale.SessionData
				if err := json.Unmarshal([]byte(vals[j]), &d); err != nil {
					return nil, fmt.Errorf("redisstore: corrupt session %d:%d: %w", chat, ids[i+j], err)
				}
				out[ids[i+j]] = &d
			}
		}
		return out, nil
	}
	for i, k := range validKeys {
		v, ok, err := s.c.Get(ctx, k)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		var d gobale.SessionData
		if err := json.Unmarshal([]byte(v), &d); err != nil {
			return nil, fmt.Errorf("redisstore: corrupt session %d:%d: %w", chat, ids[i], err)
		}
		out[ids[i]] = &d
	}
	return out, nil
}

// Options configures the built-in client
type Options struct {
	Password    string
	Username    string
	DB          int
	TLS         *tls.Config
	DialTimeout time.Duration
	IOTimeout   time.Duration
}

// Conn is a minimal, goroutine-safe RESP2 client with automatic reconnect
type Conn struct {
	addr string
	opt  Options
	mu   sync.Mutex
	nc   net.Conn
	br   *bufio.Reader
}

// Dial prepares a client; the connection is opened lazily and re-opened after failures
func Dial(addr string, opt Options) *Conn {
	if opt.DialTimeout == 0 {
		opt.DialTimeout = 5 * time.Second
	}
	if opt.IOTimeout == 0 {
		opt.IOTimeout = 5 * time.Second
	}
	return &Conn{addr: addr, opt: opt}
}

// Close drops the connection
func (c *Conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.drop()
}

func (c *Conn) drop() error {
	if c.nc == nil {
		return nil
	}
	err := c.nc.Close()
	c.nc, c.br = nil, nil
	return err
}

func (c *Conn) connect(ctx context.Context) error {
	d := net.Dialer{Timeout: c.opt.DialTimeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return err
	}
	if c.opt.TLS != nil {
		nc = tls.Client(nc, c.opt.TLS)
	}
	c.nc, c.br = nc, bufio.NewReader(nc)
	if c.opt.Password != "" {
		args := []any{"AUTH"}
		if c.opt.Username != "" {
			args = append(args, c.opt.Username)
		}
		args = append(args, c.opt.Password)
		if _, err := c.roundTrip(ctx, args...); err != nil {
			c.drop()
			return err
		}
	}
	if c.opt.DB != 0 {
		if _, err := c.roundTrip(ctx, "SELECT", c.opt.DB); err != nil {
			c.drop()
			return err
		}
	}
	return nil
}

// Do runs one command and returns the decoded reply (string, int64, nil or []any)
func (c *Conn) Do(ctx context.Context, args ...any) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if c.nc == nil {
			if err := c.connect(ctx); err != nil {
				lastErr = err
				continue
			}
		}
		v, err := c.roundTrip(ctx, args...)
		if err == nil {
			return v, nil
		}
		var re redisError
		if errors.As(err, &re) {
			return nil, err
		}
		// network failure: drop the connection and retry once on a fresh one
		c.drop()
		lastErr = err
	}
	return nil, lastErr
}

type redisError string

func (e redisError) Error() string { return "redis: " + string(e) }

func (c *Conn) roundTrip(ctx context.Context, args ...any) (any, error) {
	deadline := time.Now().Add(c.opt.IOTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.nc.SetDeadline(deadline)
	if _, err := c.nc.Write(encode(args)); err != nil {
		return nil, err
	}
	return readReply(c.br)
}

func encode(args []any) []byte {
	b := []byte("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		s := fmt.Sprint(a)
		b = append(b, "$"+strconv.Itoa(len(s))+"\r\n"...)
		b = append(b, s...)
		b = append(b, "\r\n"...)
	}
	return b
}

func readReply(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 {
		return nil, io.ErrUnexpectedEOF
	}
	body := line[1 : len(line)-2]
	switch line[0] {
	case '+':
		return body, nil
	case '-':
		return nil, redisError(body)
	case ':':
		return strconv.ParseInt(body, 10, 64)
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			if out[i], err = readReply(r); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("redis: unexpected reply %q", line)
}

// Get implements Client
func (c *Conn) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := c.Do(ctx, "GET", key)
	if err != nil || v == nil {
		return "", false, err
	}
	s, _ := v.(string)
	return s, true, nil
}

// MGet implements MGetClient
func (c *Conn) MGet(ctx context.Context, keys []string) ([]string, []bool, error) {
	if len(keys) == 0 {
		return nil, nil, nil
	}
	args := make([]any, 0, len(keys)+1)
	args = append(args, "MGET")
	for _, k := range keys {
		args = append(args, k)
	}
	v, err := c.Do(ctx, args...)
	if err != nil {
		return nil, nil, err
	}
	arr, ok := v.([]any)
	if !ok || len(arr) != len(keys) {
		return nil, nil, fmt.Errorf("redis: unexpected MGET reply %v", v)
	}
	vals := make([]string, len(keys))
	found := make([]bool, len(keys))
	for i, item := range arr {
		if s, ok := item.(string); ok {
			vals[i] = s
			found[i] = true
		}
	}
	return vals, found, nil
}

// Set implements Client
func (c *Conn) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	if ttl > 0 {
		_, err := c.Do(ctx, "SET", key, val, "PX", max(ttl.Milliseconds(), int64(1)))
		return err
	}
	_, err := c.Do(ctx, "SET", key, val)
	return err
}

// SetNX implements AtomicClient
func (c *Conn) SetNX(ctx context.Context, key, val string, ttl time.Duration) (bool, error) {
	var v any
	var err error
	if ttl > 0 {
		v, err = c.Do(ctx, "SET", key, val, "PX", max(ttl.Milliseconds(), int64(1)), "NX")
	} else {
		v, err = c.Do(ctx, "SET", key, val, "NX")
	}
	if err != nil {
		return false, err
	}
	return v != nil, nil
}

// Del implements Client
func (c *Conn) Del(ctx context.Context, key string) error {
	_, err := c.Do(ctx, "DEL", key)
	return err
}

// DelIfMatch implements AtomicClient
func (c *Conn) DelIfMatch(ctx context.Context, key, val string) error {
	const script = "if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) else return 0 end"
	_, err := c.Do(ctx, "EVAL", script, 1, key, val)
	return err
}

// Scan implements Scanner with a SCAN loop
func (c *Conn) Scan(ctx context.Context, pattern string) ([]string, error) {
	var out []string
	cursor := "0"
	for {
		v, err := c.Do(ctx, "SCAN", cursor, "MATCH", pattern, "COUNT", 500)
		if err != nil {
			return nil, err
		}
		arr, ok := v.([]any)
		if !ok || len(arr) != 2 {
			return nil, fmt.Errorf("redis: unexpected SCAN reply %v", v)
		}
		cursor, _ = arr[0].(string)
		if keys, ok := arr[1].([]any); ok {
			for _, k := range keys {
				if ks, ok := k.(string); ok {
					out = append(out, ks)
				}
			}
		}
		if cursor == "0" || cursor == "" {
			return out, nil
		}
	}
}
