package gobale

import (
	"context"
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

// Name labels the bot in logs (attribute bot=<name>), handy when several bots share one process
func (b *Builder) Name(name string) *Builder {
	b.name = name
	return b
}

// Name returns the bot label set with Builder.Name
func (b *Bot) Name() string { return b.name }

// FleetChain runs several bots in one process with shared shutdown
type FleetChain struct {
	bots   []*Bot
	parent context.Context
}

// Fleet groups bots: one Ctrl+C or context cancel shuts all of them down gracefully
//
//	err := gobale.Fleet(support, sales).Polling().Go()
func Fleet(bots ...*Bot) *FleetChain { return &FleetChain{bots: bots, parent: context.Background()} }

// Context sets a parent context
func (f *FleetChain) Context(ctx context.Context) *FleetChain {
	f.parent = ctx
	return f
}

// FleetPoll runs every bot with long polling
type FleetPoll struct {
	f        *FleetChain
	timeout  int
	limit    int
	drop     bool
	failFast bool
}

// Polling selects long polling for all bots
func (f *FleetChain) Polling() *FleetPoll { return &FleetPoll{f: f, timeout: 30, limit: 100} }

// Timeout sets the long poll seconds (default 30)
func (p *FleetPoll) Timeout(s int) *FleetPoll { p.timeout = s; return p }

// Limit sets the batch size (default 100)
func (p *FleetPoll) Limit(n int) *FleetPoll { p.limit = n; return p }

// DropPending ignores updates that arrived while offline
func (p *FleetPoll) DropPending() *FleetPoll { p.drop = true; return p }

// FailFast stops every bot as soon as one fails (default: the others keep running and errors are reported at the end)
func (p *FleetPoll) FailFast() *FleetPoll { p.failFast = true; return p }

// Go blocks until all bots stopped; the returned error joins the failures of individual bots
func (p *FleetPoll) Go() error {
	if err := p.f.check(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(p.f.parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make([]error, len(p.f.bots))
	var wg sync.WaitGroup
	for i, b := range p.f.bots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pc := b.Run().Context(ctx).Polling().Timeout(p.timeout).Limit(p.limit)
			if p.drop {
				pc.DropPending()
			}
			if err := pc.Go(); err != nil {
				errs[i] = errors.Join(errors.New("bot "+b.label()+": "), err)
				if p.failFast {
					cancel()
				}
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// check refuses empty fleets and bots that share a token (they would fight over the same updates)
func (f *FleetChain) check() error {
	if len(f.bots) == 0 {
		return errors.New("gobale: Fleet needs at least one bot")
	}
	seen := map[string]string{}
	for _, b := range f.bots {
		if other, dup := seen[b.tr.token]; dup {
			return errors.New("gobale: bots " + other + " and " + b.label() + " use the same token")
		}
		seen[b.tr.token] = b.label()
	}
	return nil
}

func (b *Bot) label() string {
	if b.name != "" {
		return b.name
	}
	return "unnamed"
}

// FleetWeb serves every bot from one HTTP server, each on its own secret path
type FleetWeb struct {
	f    *FleetChain
	addr string
	pub  string
	cert string
	key  string
}

// Webhook selects webhook delivery for all bots
func (f *FleetChain) Webhook() *FleetWeb { return &FleetWeb{f: f} }

// URL sets the public https base URL (every bot registers base + its own secret path)
func (w *FleetWeb) URL(u string) *FleetWeb { w.pub = u; return w }

// Addr sets the listen address (default :8080, or :443 with Cert)
func (w *FleetWeb) Addr(a string) *FleetWeb { w.addr = a; return w }

// Cert enables TLS in-process
func (w *FleetWeb) Cert(certFile, keyFile string) *FleetWeb {
	w.cert, w.key = certFile, keyFile
	return w
}

// Go registers all webhooks, serves until shutdown and then drains every bot
func (w *FleetWeb) Go() error {
	if err := w.f.check(); err != nil {
		return err
	}
	pu, err := url.Parse(w.pub)
	if err != nil || pu.Scheme != "https" {
		return errors.New("gobale: webhook URL must be https")
	}
	ctx, stop := signal.NotifyContext(w.f.parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	var started []*Bot
	defer func() {
		var wg sync.WaitGroup
		for _, b := range started {
			wg.Add(1)
			go func() { defer wg.Done(); b.shutdown(nil) }()
		}
		wg.Wait()
	}()
	for _, b := range w.f.bots {
		if err := b.start(ctx); err != nil {
			return errors.Join(errors.New("bot "+b.label()+": "), err)
		}
		started = append(started, b)
		full := *pu
		full.Path = strings.TrimRight(pu.Path, "/") + b.WebhookPath()
		if _, err := newCall[bool](b, "setWebhook").Context(ctx).Param("url", full.String()).Go(); err != nil {
			return errors.Join(errors.New("bot "+b.label()+": "), err)
		}
		mux.Handle(b.WebhookPath(), b.Handler())
	}
	addr := w.addr
	if addr == "" {
		addr = ":8080"
		if w.cert != "" {
			addr = ":443"
		}
	}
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
	sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(sc)
}
