package gobale

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Recorder writes every update the bot handles as one JSON line, so real traffic can be replayed in tests or to reproduce bugs.
// Updates contain user data (names, texts, phone numbers): protect the file or scrub it with Redact.
type Recorder struct {
	mu     sync.Mutex
	w      io.Writer
	closer io.Closer
	redact func(*Update)
	n      atomic.Int64
	warned atomic.Bool
}

type recordLine struct {
	T int64   `json:"t"`
	U *Update `json:"u"`
}

// NewRecorder records to any writer
func NewRecorder(w io.Writer) *Recorder { return &Recorder{w: w} }

// NewFileRecorder appends to a file (created with owner-only permissions); Close it on shutdown, the bot does it for you
func NewFileRecorder(path string) (*Recorder, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Recorder{w: f, closer: f}, nil
}

// Redact scrubs a copy of each update before it is written; the live update is not modified
func (r *Recorder) Redact(fn func(*Update)) *Recorder {
	r.redact = fn
	return r
}

// Count returns how many updates were written
func (r *Recorder) Count() int64 { return r.n.Load() }

// Record writes one update
func (r *Recorder) Record(u *Update) error {
	if r.redact != nil {
		raw, err := json.Marshal(u)
		if err != nil {
			return err
		}
		cp := new(Update)
		if err := json.Unmarshal(raw, cp); err != nil {
			return err
		}
		r.redact(cp)
		u = cp
	}
	line, err := json.Marshal(recordLine{T: time.Now().UnixMilli(), U: u})
	if err != nil {
		return err
	}
	line = append(line, '\n')
	r.mu.Lock()
	_, err = r.w.Write(line)
	r.mu.Unlock()
	if err == nil {
		r.n.Add(1)
	}
	return err
}

// Close closes the underlying file, if any
func (r *Recorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closer != nil {
		c := r.closer
		r.closer = nil
		return c.Close()
	}
	return nil
}

// Recorder installs a recorder for all handled updates
func (b *Builder) Recorder(r *Recorder) *Builder {
	b.rec = r
	return b
}

func (b *Bot) record(u *Update) {
	if b.rec == nil || b.replaying.Load() {
		return
	}
	if err := b.rec.Record(u); err != nil && b.rec.warned.CompareAndSwap(false, true) {
		b.log.Warn("update recording failed (further failures are silent)", "err", err)
	}
}

// Replay feeds recorded updates through the handlers synchronously and in order; it returns how many were replayed.
// Replayed updates are not recorded again. API calls made by handlers still go to the configured Bale server.
func (b *Bot) Replay(r io.Reader) (int, error) {
	b.replaying.Store(true)
	defer b.replaying.Store(false)
	br := bufio.NewReader(r)
	n, lineNo := 0, 0
	for {
		raw, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(raw)) > 0 {
			lineNo++
			var rec recordLine
			if jerr := json.Unmarshal(raw, &rec); jerr != nil || rec.U == nil {
				return n, fmt.Errorf("gobale: replay line %d is not a recorded update: %v", lineNo, jerr)
			}
			b.Process(rec.U)
			n++
		}
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
}

// ReplayFile replays a recording file
func (b *Bot) ReplayFile(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return b.Replay(f)
}
