package gobale

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// SessionKey identifies one user inside one chat
type SessionKey struct{ Chat, User int64 }

func (k SessionKey) String() string { return fmt.Sprintf("%d:%d", k.Chat, k.User) }

// SessionData is the persisted part of a session
type SessionData struct {
	State   string         `json:"state,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	Updated time.Time      `json:"updated"`
}

func (d *SessionData) clone() *SessionData {
	c := &SessionData{State: d.State, Updated: d.Updated}
	if d.Data != nil {
		c.Data = make(map[string]any, len(d.Data))
		for k, v := range d.Data {
			c.Data[k] = v
		}
	}
	return c
}

// Store persists sessions; implement it to use Redis, SQL and so on
type Store interface {
	// Load returns nil, nil when the key has no session
	Load(ctx context.Context, key SessionKey) (*SessionData, error)
	Save(ctx context.Context, key SessionKey, d *SessionData) error
	Delete(ctx context.Context, key SessionKey) error
}

// MemoryStore keeps sessions in RAM with optional expiry
type MemoryStore struct {
	mu   sync.RWMutex
	m    map[SessionKey]*SessionData
	ttl  time.Duration
	stop chan struct{}
	once sync.Once
}

// NewMemoryStore creates a store, ttl <= 0 keeps sessions forever
func NewMemoryStore(ttl time.Duration) *MemoryStore {
	s := &MemoryStore{m: map[SessionKey]*SessionData{}, ttl: ttl, stop: make(chan struct{})}
	if ttl > 0 {
		go s.janitor()
	}
	return s
}

func (s *MemoryStore) janitor() {
	t := time.NewTicker(max(s.ttl/2, time.Minute))
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.mu.Lock()
			for k, d := range s.m {
				if !IsReserved(k.Chat) && time.Since(d.Updated) > s.ttl {
					delete(s.m, k)
				}
			}
			s.mu.Unlock()
		}
	}
}

// Load implements Store
func (s *MemoryStore) Load(_ context.Context, key SessionKey) (*SessionData, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d, ok := s.m[key]; ok {
		if s.ttl > 0 && !IsReserved(key.Chat) && time.Since(d.Updated) > s.ttl {
			return nil, nil
		}
		return d.clone(), nil
	}
	return nil, nil
}

// Save implements Store
func (s *MemoryStore) Save(_ context.Context, key SessionKey, d *SessionData) error {
	c := d.clone()
	c.Updated = time.Now()
	s.mu.Lock()
	s.m[key] = c
	s.mu.Unlock()
	return nil
}

// Delete implements Store
func (s *MemoryStore) Delete(_ context.Context, key SessionKey) error {
	s.mu.Lock()
	delete(s.m, key)
	s.mu.Unlock()
	return nil
}

// Len returns how many sessions are stored
func (s *MemoryStore) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.m)
}

// Close stops the janitor
func (s *MemoryStore) Close() error {
	s.once.Do(func() { close(s.stop) })
	return nil
}

// FileStore is a MemoryStore snapshotted to a JSON file
type FileStore struct {
	*MemoryStore
	path    string
	dirty   bool
	fmu     sync.Mutex
	flushMu sync.Mutex
	done    chan struct{}
	wg      sync.WaitGroup
	once    sync.Once
}

// NewFileStore loads path (if present) and flushes changes every few seconds
func NewFileStore(path string, ttl time.Duration) (*FileStore, error) {
	fs := &FileStore{MemoryStore: NewMemoryStore(ttl), path: path, done: make(chan struct{})}
	raw, err := os.ReadFile(path)
	if err == nil {
		var m map[string]*SessionData
		if err := json.Unmarshal(raw, &m); err != nil {
			_ = fs.MemoryStore.Close()
			return nil, fmt.Errorf("gobale: corrupt session file: %w", err)
		}
		for k, d := range m {
			var key SessionKey
			if _, err := fmt.Sscanf(k, "%d:%d", &key.Chat, &key.User); err == nil && d != nil {
				fs.m[key] = d
			}
		}
	} else if !os.IsNotExist(err) {
		_ = fs.MemoryStore.Close()
		return nil, err
	}
	fs.wg.Add(1)
	go fs.loop()
	return fs, nil
}

// Save implements Store and marks the snapshot dirty
func (f *FileStore) Save(ctx context.Context, key SessionKey, d *SessionData) error {
	_ = f.MemoryStore.Save(ctx, key, d)
	f.fmu.Lock()
	f.dirty = true
	f.fmu.Unlock()
	return nil
}

// Delete implements Store and marks the snapshot dirty
func (f *FileStore) Delete(ctx context.Context, key SessionKey) error {
	_ = f.MemoryStore.Delete(ctx, key)
	f.fmu.Lock()
	f.dirty = true
	f.fmu.Unlock()
	return nil
}

func (f *FileStore) loop() {
	defer f.wg.Done()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-f.done:
			return
		case <-t.C:
			_ = f.Flush()
		}
	}
}

// Flush writes the snapshot atomically when something changed
func (f *FileStore) Flush() error {
	f.flushMu.Lock()
	defer f.flushMu.Unlock()
	f.fmu.Lock()
	if !f.dirty {
		f.fmu.Unlock()
		return nil
	}
	f.dirty = false
	f.fmu.Unlock()

	markDirty := func() {
		f.fmu.Lock()
		f.dirty = true
		f.fmu.Unlock()
	}

	f.mu.RLock()
	m := make(map[string]*SessionData, len(f.m))
	for k, d := range f.m {
		m[k.String()] = d
	}
	raw, err := json.Marshal(m)
	f.mu.RUnlock()
	if err != nil {
		markDirty()
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		markDirty()
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		markDirty()
		return err
	}
	if err := os.Rename(tmp, f.path); err != nil {
		_ = os.Remove(tmp)
		markDirty()
		return err
	}
	return nil
}

// Close flushes and stops background work
func (f *FileStore) Close() error {
	f.once.Do(func() { close(f.done) })
	f.wg.Wait()
	_ = f.MemoryStore.Close()
	return f.Flush()
}

// Session is the lazily loaded, auto-saved session of the current user in the current chat
type Session struct {
	c      *Ctx
	key    SessionKey
	d      *SessionData
	loaded bool
	dirty  bool
}

func (s *Session) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	d, err := s.c.Bot.store.Load(s.c.ctx, s.key)
	if err != nil {
		s.c.Bot.log.Error("session load failed", "key", s.key.String(), "err", err)
	}
	if d == nil {
		d = &SessionData{}
	}
	if d.Data == nil {
		d.Data = map[string]any{}
	}
	s.d = d
}

// State returns the FSM state name
func (s *Session) State() string {
	s.load()
	return s.d.State
}

// SetState moves the FSM to a new state, "" clears it
func (s *Session) SetState(state string) *Session {
	s.load()
	s.d.State = state
	s.dirty = true
	return s
}

// Set stores a value
func (s *Session) Set(key string, val any) *Session {
	s.load()
	s.d.Data[key] = val
	s.dirty = true
	return s
}

// Get returns a stored value
func (s *Session) Get(key string) (any, bool) {
	s.load()
	v, ok := s.d.Data[key]
	return v, ok
}

// Has reports whether key exists
func (s *Session) Has(key string) bool {
	_, ok := s.Get(key)
	return ok
}

// Del removes a value
func (s *Session) Del(key string) *Session {
	s.load()
	delete(s.d.Data, key)
	s.dirty = true
	return s
}

// Clear wipes state and data
func (s *Session) Clear() *Session {
	s.load()
	s.d = &SessionData{Data: map[string]any{}}
	s.dirty = true
	return s
}

// String reads a string with an optional default
func (s *Session) String(key string, def ...string) string {
	if v, ok := s.Get(key); ok {
		if str, ok := v.(string); ok {
			return str
		}
		return fmt.Sprint(v)
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// Int64 reads a number tolerant of JSON round trips
func (s *Session) Int64(key string, def ...int64) int64 {
	if v, ok := s.Get(key); ok {
		if n, ok := toInt64(v); ok {
			return n
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// Int reads an int
func (s *Session) Int(key string, def ...int) int {
	if len(def) > 0 {
		return int(s.Int64(key, int64(def[0])))
	}
	return int(s.Int64(key))
}

// Bool reads a bool
func (s *Session) Bool(key string, def ...bool) bool {
	if v, ok := s.Get(key); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return false
}

// Float64 reads a float
func (s *Session) Float64(key string, def ...float64) float64 {
	if v, ok := s.Get(key); ok {
		switch n := v.(type) {
		case float64:
			return n
		case float32:
			return float64(n)
		case int:
			return float64(n)
		case int64:
			return float64(n)
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// SessionGet reads a typed value
func SessionGet[T any](s *Session, key string) (T, bool) {
	v, ok := s.Get(key)
	if !ok {
		var zero T
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

func (s *Session) flush() {
	if !s.loaded || !s.dirty {
		return
	}
	s.dirty = false
	var err error
	if s.d.State == "" && len(s.d.Data) == 0 {
		err = s.c.Bot.store.Delete(s.c.ctx, s.key)
	} else {
		err = s.c.Bot.store.Save(s.c.ctx, s.key, s.d)
	}
	if err != nil {
		s.c.Bot.log.Error("session save failed", "key", s.key.String(), "err", err)
	}
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case string:
		i, err := strconv.ParseInt(ToEnDigits(n), 10, 64)
		return i, err == nil
	}
	return 0, false
}
