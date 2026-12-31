package gobale

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// UpdatesChain calls getUpdates once
type UpdatesChain struct {
	b       *Bot
	ctx     context.Context
	offset  int64
	limit   int
	timeout int
}

// Updates opens a manual getUpdates call
func (b *Bot) Updates() *UpdatesChain {
	return &UpdatesChain{b: b, ctx: b.workCtx, limit: 100}
}

// Offset acknowledges updates below the offset
func (u *UpdatesChain) Offset(o int64) *UpdatesChain { u.offset = o; return u }

// Limit caps the batch size (1-100)
func (u *UpdatesChain) Limit(n int) *UpdatesChain { u.limit = n; return u }

// Timeout enables long polling for the given seconds
func (u *UpdatesChain) Timeout(s int) *UpdatesChain { u.timeout = s; return u }

// Context sets the request context
func (u *UpdatesChain) Context(ctx context.Context) *UpdatesChain { u.ctx = ctx; return u }

// Go fetches updates
func (u *UpdatesChain) Go() ([]Update, error) {
	call := newCall[[]Update](u.b, "getUpdates").Context(u.ctx).Param("timeout", u.timeout).Param("limit", u.limit)
	if u.offset != 0 {
		call.Param("offset", u.offset)
	}
	return call.Go()
}

// WebhookInfo returns the current webhook status via getWebhookInfo
func (b *Bot) WebhookInfo() *Call[*WebhookInfo] {
	return newCall[*WebhookInfo](b, "getWebhookInfo")
}

// DeleteWebhook removes an active webhook via deleteWebhook
func (b *Bot) DeleteWebhook() *Call[bool] {
	return newCall[bool](b, "deleteWebhook")
}

// RunChain starts the bot with polling or a webhook
type RunChain struct {
	b      *Bot
	parent context.Context
}

// Run opens the start chain
func (b *Bot) Run() *RunChain { return &RunChain{b: b, parent: context.Background()} }

// Context sets a parent context; cancel it to stop the bot (SIGINT and SIGTERM always stop it)
func (r *RunChain) Context(ctx context.Context) *RunChain {
	r.parent = ctx
	return r
}

// Polling selects long polling
func (r *RunChain) Polling() *PollChain {
	return &PollChain{r: r, timeout: 30, limit: 100}
}

// Webhook selects webhook delivery
func (r *RunChain) Webhook() *WebChain { return &WebChain{r: r} }

// start prepares identity, command menu and hooks
func (b *Bot) start(ctx context.Context) error {
	me, err := b.Init(ctx)
	if err != nil {
		return err
	}
	b.log.Info("bot ready", "username", me.Username, "id", me.ID)
	if b.autoCommands {
		if cmds := b.commandList(); len(cmds) > 0 {
			if _, err := b.Commands().FromRoutes().Go(); err != nil {
				b.log.Warn("command sync failed", "err", err)
			}
		}
	}
	b.hookMu.Lock()
	hooks := append([]func(*Bot){}, b.startHooks...)
	b.hookMu.Unlock()
	for _, h := range hooks {
		h(b)
	}
	return nil
}

// PollChain configures long polling
type PollChain struct {
	r       *RunChain
	timeout int
	limit   int
	drop    bool
	safeAck bool
}

// AckAfterHandle confirms a batch to Bale only after its handlers have finished, so a crash redelivers it
// instead of losing it (handlers should be idempotent). The next batch waits for the slowest handler of the
// current one. Albums buffered by CollectMediaGroup are not covered.
func (p *PollChain) AckAfterHandle() *PollChain { p.safeAck = true; return p }

// Timeout sets the long poll seconds (default 30)
func (p *PollChain) Timeout(s int) *PollChain { p.timeout = s; return p }

// Limit sets the batch size (default 100)
func (p *PollChain) Limit(n int) *PollChain { p.limit = n; return p }

// DropPending ignores updates that arrived while the bot was offline
func (p *PollChain) DropPending() *PollChain { p.drop = true; return p }

// Go blocks until SIGINT, SIGTERM, context cancel or a fatal error
func (p *PollChain) Go() error {
	b := p.r.b
	ctx, stop := signal.NotifyContext(p.r.parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := b.start(ctx); err != nil {
		return err
	}
	var offset int64 // next update id to request
	var queued int64 // id after the last queued update; equals offset unless AckAfterHandle is waiting
	defer func() {
		b.shutdown(func(actx context.Context) {
			// ack runs only after a full drain, so everything queued has finished
			offset = max(offset, queued)
			if offset == 0 {
				return
			}
			// acknowledge everything that was queued and has finished, so a restart does not replay it
			if _, err := b.Updates().Context(actx).Offset(offset).Limit(1).Go(); err != nil {
				b.log.Warn("final update acknowledgement failed", "err", err)
			}
		})
	}()
	b.log.Info("polling started", "timeout_s", p.timeout, "limit", p.limit)
	// a registered webhook would block getUpdates
	_, _ = b.DeleteWebhook().Context(ctx).Go()

	if p.drop {
		if ups, err := b.Updates().Context(ctx).Offset(-1).Limit(1).Go(); err == nil && len(ups) > 0 {
			offset = ups[len(ups)-1].UpdateID + 1
		}
	}
	fails := 0
	for ctx.Err() == nil {
		ups, err := b.Updates().Context(ctx).Offset(offset).Limit(p.limit).Timeout(p.timeout).Go()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if ae, ok := IsAPIError(err); ok && (ae.Code == 401 || ae.Code == 404) {
				return err
			}
			fails++
			wait := min(time.Second<<min(fails, 5), 30*time.Second)
			b.log.Warn("polling failed", "err", err, "retry_in", wait)
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			continue
		}
		fails = 0
		var batch sync.WaitGroup
		for i := range ups {
			u := ups[i]
			var done func()
			if p.safeAck {
				batch.Add(1)
				done = batch.Done
			}
			if !b.enqueueDone(ctx, &u, done) {
				if done != nil {
					done()
				}
				break // shutting down: this update stays unacknowledged and is redelivered
			}
			queued = max(queued, u.UpdateID+1)
		}
		if p.safeAck && !waitGroup(ctx, &batch) {
			break
		}
		offset = max(offset, queued)
	}
	// a second Ctrl+C now terminates immediately instead of waiting for the drain
	stop()
	b.log.Info("shutdown requested, press Ctrl+C again to force quit")
	return nil
}

// waitGroup waits for wg and reports false when ctx ends first
func waitGroup(ctx context.Context, wg *sync.WaitGroup) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// Handler returns an http.Handler accepting Bale webhook posts; mount it on your own server
func (b *Bot) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var u Update
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&u); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		// a bounded wait turns saturation or shutdown into 503 so Bale retries instead of losing the update
		qctx, cancel := context.WithTimeout(b.workCtx, 5*time.Second)
		defer cancel()
		if !b.enqueue(qctx, &u) {
			http.Error(w, "busy or shutting down", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// WebhookPath returns the secret path derived from the token
func (b *Bot) WebhookPath() string {
	h := sha256.Sum256([]byte("gobale:" + b.tr.token))
	return "/" + hex.EncodeToString(h[:12])
}

// WebChain configures webhook delivery
type WebChain struct {
	r    *RunChain
	addr string
	pub  string
	path string
	cert string
	key  string
}

// Addr sets the listen address (default :8080, or :443 with Cert)
func (w *WebChain) Addr(a string) *WebChain { w.addr = a; return w }

// URL sets the public https base URL registered at Bale (ports 443 and 88 are supported)
func (w *WebChain) URL(u string) *WebChain { w.pub = u; return w }

// Path overrides the secret default path
func (w *WebChain) Path(p string) *WebChain { w.path = p; return w }

// Cert enables TLS termination in-process
func (w *WebChain) Cert(certFile, keyFile string) *WebChain {
	w.cert, w.key = certFile, keyFile
	return w
}

// Go registers the webhook and serves until shutdown
func (w *WebChain) Go() error {
	b := w.r.b
	if w.pub == "" {
		return errors.New("gobale: webhook needs a public URL")
	}
	ctx, stop := signal.NotifyContext(w.r.parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := b.start(ctx); err != nil {
		return err
	}
	defer b.shutdown(nil)

	path := w.path
	if path == "" {
		path = b.WebhookPath()
	}
	pu, err := url.Parse(w.pub)
	if err != nil || pu.Scheme != "https" {
		return errors.New("gobale: webhook URL must be https")
	}
	pu.Path = strings.TrimRight(pu.Path, "/") + path
	if _, err := newCall[bool](b, "setWebhook").Context(ctx).Param("url", pu.String()).Go(); err != nil {
		return err
	}
	b.log.Info("webhook registered", "host", pu.Host)
	addr := w.addr
	if addr == "" {
		addr = ":8080"
		if w.cert != "" {
			addr = ":443"
		}
	}
	mux := http.NewServeMux()
	mux.Handle(path, b.Handler())
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() {
		if w.cert != "" {
			errc <- srv.ListenAndServeTLS(w.cert, w.key)
		} else {
			errc <- srv.ListenAndServe()
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	stop()
	b.log.Info("shutdown requested, press Ctrl+C again to force quit")
	sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(sc)
}
