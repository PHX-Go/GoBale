package gobale

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var tokenRe = regexp.MustCompile(`^\d+:[A-Za-z0-9_\-]+$`)

// Bot is the central object: transport, router, sessions and lifecycle
type Bot struct {
	tr      *transport
	log     *slog.Logger
	rt      *router
	exec    *executor
	store   Store
	owners  map[int64]bool
	safir   *Safir
	i18n    *I18n
	onError func(error, *Ctx)

	normDigits      bool
	onHandlerErr    func(*Ctx, error)
	errorText       string
	rec             *Recorder
	name            string
	replaying       atomic.Bool
	sep             string
	sepAuto         bool
	prefixes        []string
	autoCommands    bool
	shutdownTimeout time.Duration
	slow            time.Duration

	workCtx    context.Context
	cancelWork context.CancelFunc

	meMu sync.RWMutex
	me   *User

	adminCache sync.Map
	startHooks []func(*Bot)
	stopHooks  []func(*Bot)
	hookMu     sync.Mutex

	bg             tracker
	closing        atomic.Bool
	shutdownOnce   sync.Once
	timers         *timerSet
	seen           *dedupe
	keepTemp       bool
	handlerTimeout time.Duration
	adminStores    atomic.Uint32
	obs            Observer
}

// Builder configures a Bot with chained options and finishes with Go()
type Builder struct {
	token           string
	baseURL         string
	workers         int
	queue           int
	retries         int
	timeout         time.Duration
	shutdownTimeout time.Duration
	rate            float64
	proxy           string
	hc              *http.Client
	logger          *slog.Logger
	store           Store
	owners          []int64
	autoCommands    bool
	safirKey        string
	safirBotID      int64
	onError         func(error, *Ctx)
	i18n            *I18n
	normDigits      bool
	onHandlerErr    func(*Ctx, error)
	errorText       string
	rec             *Recorder
	chatRate        *chatLimiter
	name            string
	sepSet          bool
	sepText         string
	sepErr          error
	sepNoAuto       bool
	prefixes        []string
	logLevel        *slog.Level
	logJSON         bool
	quiet           bool
	slow            time.Duration
	keepTemp        bool
	handlerTimeout  time.Duration
	obs             Observer
	breaker         *breaker
}

// New starts the fluent bot construction
func New(token string) *Builder {
	return &Builder{
		token:           strings.TrimSpace(token),
		baseURL:         DefaultBaseURL,
		workers:         32,
		queue:           4096,
		retries:         3,
		timeout:         30 * time.Second,
		shutdownTimeout: 15 * time.Second,
		slow:            5 * time.Second,
	}
}

// Workers caps how many updates run concurrently (default 32)
func (b *Builder) Workers(n int) *Builder {
	if n > 0 {
		b.workers = n
	}
	return b
}

// Queue sets how many updates may wait before polling applies backpressure
func (b *Builder) Queue(n int) *Builder {
	if n > 0 {
		b.queue = n
	}
	return b
}

// BaseURL overrides the API host (tests, reverse proxies)
func (b *Builder) BaseURL(u string) *Builder {
	b.baseURL = strings.TrimRight(u, "/")
	return b
}

// Proxy routes API traffic through an HTTP proxy
func (b *Builder) Proxy(proxyURL string) *Builder {
	b.proxy = proxyURL
	return b
}

// HTTPClient supplies a custom client
func (b *Builder) HTTPClient(c *http.Client) *Builder {
	b.hc = c
	return b
}

// Timeout sets the per-request timeout (default 30s)
func (b *Builder) Timeout(d time.Duration) *Builder {
	b.timeout = d
	return b
}

// Retries sets how often 429 and transient errors are retried (default 3)
func (b *Builder) Retries(n int) *Builder {
	b.retries = max(n, 0)
	return b
}

// RateLimit caps outgoing requests per second globally (0 disables)
func (b *Builder) RateLimit(perSecond float64) *Builder {
	b.rate = perSecond
	return b
}

// Logger sets the structured logger (default slog.Default)
func (b *Builder) Logger(l *slog.Logger) *Builder {
	b.logger = l
	return b
}

// Store plugs a session store (default: in-memory)
func (b *Builder) Store(s Store) *Builder {
	b.store = s
	return b
}

// Owner registers bot owner ids used by Owner() guards and c.IsOwner(); non-positive ids are ignored
func (b *Builder) Owner(ids ...int64) *Builder {
	for _, id := range ids {
		if id > 0 {
			b.owners = append(b.owners, id)
		}
	}
	return b
}

// Admin is an alias of Owner kept for old code
func (b *Builder) Admin(id int64) *Builder { return b.Owner(id) }

// AutoCommands publishes commands declared with .Desc() through setMyCommands at startup
func (b *Builder) AutoCommands() *Builder {
	b.autoCommands = true
	return b
}

// Safir configures the Safir messaging service credentials
func (b *Builder) Safir(apiKey string, botID int64) *Builder {
	b.safirKey, b.safirBotID = apiKey, botID
	return b
}

// OnError installs a hook for handler panics and routing errors
func (b *Builder) OnError(fn func(error, *Ctx)) *Builder {
	b.onError = fn
	return b
}

// ShutdownTimeout bounds how long in-flight handlers may finish on shutdown
func (b *Builder) ShutdownTimeout(d time.Duration) *Builder {
	b.shutdownTimeout = d
	return b
}

// Go validates the configuration and creates the bot
func (b *Builder) Go() (*Bot, error) {
	if b.token == "" {
		return nil, fmt.Errorf("%w: token is empty (set BOT_TOKEN in the environment or in a .env file and call gobale.LoadEnv())", ErrInvalidToken)
	}
	if !tokenRe.MatchString(b.token) {
		return nil, fmt.Errorf("%w: expected <digits>:<letters>, check for spaces, quotes or a truncated token", ErrInvalidToken)
	}
	if b.sepErr != nil {
		return nil, b.sepErr
	}
	sep := b.sepText
	if !b.sepSet {
		sep = strings.Repeat(DefaultSeparatorUnit, DefaultSeparatorCount)
	}
	prefixes, perr := validatePrefixes(b.prefixes)
	if perr != nil {
		return nil, perr
	}
	log := b.buildLogger()
	hc := b.hc
	if hc == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.MaxIdleConns = 100
		tr.MaxIdleConnsPerHost = 32
		tr.IdleConnTimeout = 90 * time.Second
		tr.TLSHandshakeTimeout = 10 * time.Second
		tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
		if b.proxy != "" {
			pu, err := url.Parse(b.proxy)
			if err != nil {
				return nil, err
			}
			tr.Proxy = http.ProxyURL(pu)
		}
		hc = &http.Client{Transport: tr}
	}
	store := b.store
	if store == nil {
		store = NewMemoryStore(24 * time.Hour)
	}
	if b.chatRate != nil {
		b.chatRate.log = log
		if b.chatRate.dist {
			b.chatRate.once, _ = store.(OnceStore)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	bot := &Bot{
		tr: &transport{
			token: b.token, base: b.baseURL, hc: hc, retries: b.retries,
			timeout: b.timeout, limiter: newRateLimiter(b.rate), log: log, obs: b.obs, brk: b.breaker, chatLim: b.chatRate,
		},
		log:             log,
		rt:              newRouter(),
		exec:            newExecutor(b.workers, b.queue, log),
		store:           store,
		owners:          map[int64]bool{},
		onError:         b.onError,
		i18n:            b.i18n,
		autoCommands:    b.autoCommands,
		shutdownTimeout: b.shutdownTimeout,
		slow:            b.slow,
		prefixes:        prefixes,
		sep:             sep,
		sepAuto:         !b.sepNoAuto,
		normDigits:      b.normDigits,
		onHandlerErr:    b.onHandlerErr,
		errorText:       b.errorText,
		rec:             b.rec,
		name:            b.name,
		timers:          &timerSet{m: map[uint64]*pendingTimer{}},
		seen:            newDedupe(2048),
		obs:             b.obs,
		keepTemp:        b.keepTemp,
		handlerTimeout:  b.handlerTimeout,
		workCtx:         ctx,
		cancelWork:      cancel,
	}
	for _, id := range b.owners {
		if id > 0 {
			bot.owners[id] = true
		}
	}
	if b.safirKey != "" {
		bot.safir = NewSafir(b.safirKey, b.safirBotID)
	}
	return bot, nil
}

// MustGo is Go that panics, handy in main()
func (b *Builder) MustGo() *Bot {
	bot, err := b.Go()
	if err != nil {
		panic(err)
	}
	return bot
}

// Logger returns the bot logger
func (b *Bot) Logger() *slog.Logger { return b.log }

// Token returns the bot token (never log it)
func (b *Bot) Token() string { return b.tr.token }

// IsOwner reports whether id was registered through Owner()
func (b *Bot) IsOwner(id int64) bool { return id > 0 && b.owners[id] }

// Username returns the bot username once known (after Run or Init)
func (b *Bot) Username() string {
	b.meMu.RLock()
	defer b.meMu.RUnlock()
	if b.me == nil {
		return ""
	}
	return b.me.Username
}

// Init fetches bot identity; it is called automatically by Run
func (b *Bot) Init(ctx context.Context) (*User, error) {
	b.meMu.RLock()
	me := b.me
	b.meMu.RUnlock()
	if me != nil {
		return me, nil
	}
	u, err := b.Me().Context(ctx).Go()
	if err != nil {
		return nil, err
	}
	b.meMu.Lock()
	b.me = u
	b.meMu.Unlock()
	return u, nil
}

// KeepTempOnStop leaves Temp() messages in the chat on shutdown instead of deleting them immediately
func (b *Builder) KeepTempOnStop() *Builder {
	b.keepTemp = true
	return b
}

// HandlerTimeout cancels c.Context() of an update after d (0 = no limit); API calls of a stuck handler then fail fast
func (b *Builder) HandlerTimeout(d time.Duration) *Builder {
	b.handlerTimeout = d
	return b
}

// NormalizeDigits makes incoming text use ASCII digits: c.Text(), command arguments, payload and flag values
// see "۱۲۳" as "123". The raw text stays available in c.Message.Text. Off by default because it also rewrites
// text users meant in Persian digits (names, dates).
func (b *Builder) NormalizeDigits() *Builder {
	b.normDigits = true
	return b
}
