package gobale

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

type regexRoute struct {
	re       *regexp.Regexp
	handlers []Handler
}

type cbRoute struct {
	raw      string
	segs     []string
	wildcard bool
	handlers []Handler
}

type deepLinkRoute struct {
	raw      string
	patterns []string
	handlers []Handler
}

// router stores every registered route; resolution is read-mostly
type router struct {
	mu          sync.RWMutex
	global      []Handler
	cmds        map[string]*cmdRoute
	deepLinks   []deepLinkRoute
	texts       map[string][]Handler
	regexes     []regexRoute
	callbacks   map[string][]Handler
	cbPatterns  []cbRoute
	unknownCB   []Handler
	states      map[string][]Handler
	kinds       map[Kind][]Handler
	anyMsg      []Handler
	edited      []Handler
	preCheckout []Handler
	unknown     []Handler
	descs       []BotCommand
}

func newRouter() *router {
	return &router{
		cmds:      map[string]*cmdRoute{},
		texts:     map[string][]Handler{},
		callbacks: map[string][]Handler{},
		states:    map[string][]Handler{},
		kinds:     map[Kind][]Handler{},
	}
}

func (r *router) globals() []Handler {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Handler(nil), r.global...)
}

// resolve picks the handler chain of an update (global middlewares are added by the caller)
func (r *router) resolve(c *Ctx) []Handler {
	u := c.Update
	r.mu.RLock()
	defer r.mu.RUnlock()
	switch {
	case u.CallbackQuery != nil:
		return r.matchCallback(c, u.CallbackQuery.Data)
	case u.PreCheckoutQuery != nil:
		return r.preCheckout
	case u.EditedMessage != nil:
		return r.edited
	case u.Message != nil:
		return r.matchMessage(c)
	}
	return nil
}

func (r *router) matchCallback(c *Ctx, data string) []Handler {
	if h, ok := r.callbacks[data]; ok {
		return h
	}
	parts := strings.Split(data, ":")
	for _, p := range r.cbPatterns {
		if p.wildcard {
			if len(parts) < len(p.segs) {
				continue
			}
		} else if len(parts) != len(p.segs) {
			continue
		}
		params, list, ok := map[string]string{}, []string{}, true
		for i, seg := range p.segs {
			switch {
			case seg == "*":
				list = append(list, parts[i])
			case strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}"):
				params[seg[1:len(seg)-1]] = parts[i]
				list = append(list, parts[i])
			case seg != parts[i]:
				ok = false
			}
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		if p.wildcard && len(parts) > len(p.segs) {
			list = append(list, parts[len(p.segs):]...)
		}
		c.params, c.paramList = params, list
		return p.handlers
	}
	return r.unknownCB
}

func matchLinkPattern(pat, val string) (map[string]string, []string, bool) {
	if pat == "" {
		return nil, nil, val != ""
	}
	if !strings.ContainsAny(pat, "*{") {
		return nil, nil, pat == val
	}
	if strings.ContainsAny(pat, ":{") {
		segs := strings.Split(pat, ":")
		wild := false
		if strings.HasSuffix(pat, ":*") {
			wild = true
			segs = segs[:len(segs)-1]
		}
		parts := strings.Split(val, ":")
		if wild {
			if len(parts) < len(segs) {
				return nil, nil, false
			}
		} else if len(parts) != len(segs) {
			return nil, nil, false
		}
		params, list := map[string]string{}, []string{}
		for i, seg := range segs {
			switch {
			case seg == "*":
				list = append(list, parts[i])
			case strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}"):
				params[seg[1:len(seg)-1]] = parts[i]
				list = append(list, parts[i])
			case seg != parts[i]:
				return nil, nil, false
			}
		}
		if wild && len(parts) > len(segs) {
			list = append(list, parts[len(segs):]...)
		}
		return params, list, true
	}
	if strings.HasSuffix(pat, "*") {
		prefix := strings.TrimSuffix(pat, "*")
		if strings.HasPrefix(val, prefix) {
			return nil, []string{strings.TrimPrefix(val, prefix)}, true
		}
	}
	return nil, nil, false
}

func (r *router) matchDeepLink(c *Ctx, cd *candidate) []Handler {
	if cd.name != "start" || cd.payload == "" || len(r.deepLinks) == 0 {
		return nil
	}
	if cr, ok := r.cmds["start"]; ok && !cr.allows(cd.prefix) {
		return nil
	}
	for _, dl := range r.deepLinks {
		if len(dl.patterns) == 0 {
			c.cmd, c.prefix, c.payload = cd.name, cd.prefix, cd.payload
			c.args = strings.Fields(cd.payload)
			return dl.handlers
		}
		for _, pat := range dl.patterns {
			if params, list, ok := matchLinkPattern(pat, cd.payload); ok {
				c.cmd, c.prefix, c.payload = cd.name, cd.prefix, cd.payload
				c.args = strings.Fields(cd.payload)
				c.params, c.paramList = params, list
				return dl.handlers
			}
		}
	}
	return nil
}

func (r *router) matchMessage(c *Ctx) []Handler {
	m := c.Message
	switch m.Kind() {
	case KindJoin, KindLeave, KindPayment, KindWebApp, KindTopic:
		if h, ok := r.kinds[m.Kind()]; ok {
			return h
		}
		return nil
	}
	if cd := c.cand; cd != nil {
		if h := r.matchDeepLink(c, cd); h != nil {
			return h
		}
		if cr, ok := r.cmds[cd.name]; ok && cr.allows(cd.prefix) {
			c.cmd, c.prefix, c.payload = cd.name, cd.prefix, cd.payload
			c.args = strings.Fields(cd.payload)
			return cr.handlers
		}
	}
	if len(r.states) > 0 {
		if st := c.Session().State(); st != "" {
			if h, ok := r.states[st]; ok {
				return h
			}
		}
	}
	// an unregistered command-looking text: report it to Unknown() only when outside an active FSM state
	if cd := c.cand; cd != nil && r.unknown != nil && cd.startsWithLetter() {
		c.cmd, c.prefix, c.payload, c.unknown = cd.name, cd.prefix, cd.payload, true
		c.args = strings.Fields(cd.payload)
		return r.unknown
	}
	// exact texts, then regexes; Persian and Arabic digits are tried as ASCII too so \d and "1" work for "۱"
	texts := c.matchTexts()
	for _, text := range texts {
		if h, ok := r.texts[text]; ok {
			return h
		}
	}
	for _, rr := range r.regexes {
		for _, text := range texts {
			if g := rr.re.FindStringSubmatch(text); g != nil {
				names := rr.re.SubexpNames()
				c.params, c.paramList = map[string]string{}, g[1:]
				for i, n := range names {
					if n != "" {
						c.params[n] = g[i]
					}
				}
				return rr.handlers
			}
		}
	}
	if h, ok := r.kinds[m.Kind()]; ok {
		return h
	}
	return r.anyMsg
}

// On is the entry point of the route registration dot system
type On struct {
	b     *Bot
	mw    []Handler
	group bool
}

// On opens the route registration chain
func (b *Bot) On() *On { return &On{b: b} }

// Use adds middlewares: global on the root chain, group-only on a Group
func (o *On) Use(h ...Handler) *On {
	if o.group {
		o.mw = append(o.mw, h...)
		return o
	}
	o.b.rt.mu.Lock()
	o.b.rt.global = append(o.b.rt.global, h...)
	o.b.rt.mu.Unlock()
	return o
}

// Group creates a sub chain whose routes all run behind the given middlewares
func (o *On) Group(mw ...Handler) *On {
	return &On{b: o.b, group: true, mw: append(append([]Handler(nil), o.mw...), mw...)}
}

// Route is one pending registration; finish it with Do
type Route struct {
	o         *On
	reg       func([]Handler)
	guards    []func(*Ctx) bool
	cooldown  time.Duration
	cdAlert   string
	flags     []*flagSpec
	strict    bool
	onFlagErr func(*Ctx, *FlagError)
	prefixes  []string
	desc      string
	cmd       string
}

func (o *On) route(reg func(h []Handler)) *Route { return &Route{o: o, reg: reg} }

// Do finishes the route with its handlers
func (r *Route) Do(h ...Handler) *On {
	if len(h) == 0 {
		panic("gobale: Do() needs at least one handler")
	}
	var chain []Handler
	chain = append(chain, r.o.mw...)
	if r.cooldown > 0 {
		chain = append(chain, newCooldown(r.cooldown, r.cdAlert))
	}
	if len(r.guards) > 0 {
		guards := r.guards
		chain = append(chain, func(c *Ctx) {
			for _, g := range guards {
				if !g(c) {
					c.Abort()
					return
				}
			}
			c.Next()
		})
	}
	if len(r.flags) > 0 {
		chain = append(chain, flagMiddleware(r))
	}
	chain = append(chain, h...)
	r.o.b.rt.mu.Lock()
	r.reg(chain)
	if r.cmd != "" && r.desc != "" {
		r.o.b.rt.descs = append(r.o.b.rt.descs, BotCommand{Command: r.cmd, Description: r.desc})
	}
	r.o.b.rt.mu.Unlock()
	return r.o
}

// Desc documents a command for the Bale command menu (published with AutoCommands)
func (r *Route) Desc(text string) *Route {
	r.desc = text
	return r
}

// Guard aborts the route silently when fn returns false
func (r *Route) Guard(fn func(*Ctx) bool) *Route {
	r.guards = append(r.guards, fn)
	return r
}

// Cooldown limits how often one user may trigger the route; alert may contain %s for the remaining time
func (r *Route) Cooldown(d time.Duration, alert string) *Route {
	r.cooldown, r.cdAlert = d, alert
	return r
}

// Private restricts the route to private chats
func (r *Route) Private() *Route { return r.Guard(func(c *Ctx) bool { return c.IsPrivate() }) }

// Groups restricts the route to groups and channels
func (r *Route) Groups() *Route { return r.Guard(func(c *Ctx) bool { return !c.IsPrivate() }) }

// Admins restricts the route to chat administrators
func (r *Route) Admins() *Route { return r.Guard(func(c *Ctx) bool { return c.IsAdmin() }) }

// Owner restricts the route to bot owners
func (r *Route) Owner() *Route { return r.Guard(func(c *Ctx) bool { return c.IsOwner() }) }

// Cmd routes /command (aliases allowed, matching ignores case and @botname)
func (o *On) Cmd(names ...string) *Route {
	if len(names) == 0 {
		panic("gobale: Cmd() needs at least one command name")
	}
	rt := o.route(nil)
	for i := range names {
		n := strings.ToLower(strings.TrimPrefix(names[i], "/"))
		if !validCmdName(n) {
			panic(fmt.Sprintf("gobale: invalid command name %q (letters, digits and _ only, without prefix)", names[i]))
		}
		names[i] = n
	}
	if len(names) > 0 {
		rt.cmd = names[0]
	}
	rt.reg = func(h []Handler) {
		for _, n := range names {
			o.b.dupWarn("command", n, o.b.rt.cmds[n] != nil)
			o.b.rt.cmds[n] = &cmdRoute{handlers: h, prefixes: rt.prefixes}
		}
	}
	return rt
}

// DeepLink routes /start <param> deep links; without patterns it matches any non-empty start parameter.
// Supports exact ("ref42"), prefix wildcard ("ref_*" or "ref:*") and named segments ("order:{id}").
func (o *On) DeepLink(patterns ...string) *Route {
	key := "*"
	if len(patterns) > 0 {
		key = strings.Join(patterns, "|")
	}
	return o.route(func(h []Handler) {
		dup := false
		for _, dl := range o.b.rt.deepLinks {
			if dl.raw == key {
				dup = true
				break
			}
		}
		o.b.dupWarnFirst("deep_link", key, dup)
		o.b.rt.deepLinks = append(o.b.rt.deepLinks, deepLinkRoute{raw: key, patterns: patterns, handlers: h})
	})
}

// Text routes an exact message text, ideal for reply keyboard buttons
func (o *On) Text(texts ...string) *Route {
	return o.route(func(h []Handler) {
		for _, t := range texts {
			t = strings.TrimSpace(t)
			o.b.dupWarn("text", t, o.b.rt.texts[t] != nil)
			o.b.rt.texts[t] = h
		}
	})
}

// Regex routes texts matching a pattern; groups are available through c.ParamAt and named groups through c.Param
func (o *On) Regex(pattern string) *Route {
	re := regexp.MustCompile(pattern)
	return o.route(func(h []Handler) {
		dup := false
		for _, rr := range o.b.rt.regexes {
			if rr.re.String() == pattern {
				dup = true
				break
			}
		}
		o.b.dupWarnFirst("regex", pattern, dup)
		o.b.rt.regexes = append(o.b.rt.regexes, regexRoute{re: re, handlers: h})
	})
}

// Callback routes inline button data: "menu", "page:*" or "buy:{id}"
func (o *On) Callback(pattern string) *Route {
	return o.route(func(h []Handler) {
		if !strings.ContainsAny(pattern, "*{") {
			o.b.dupWarn("callback", pattern, o.b.rt.callbacks[pattern] != nil)
			o.b.rt.callbacks[pattern] = h
			return
		}
		segs := strings.Split(pattern, ":")
		wild := false
		if strings.HasSuffix(pattern, ":*") {
			wild = true
			segs = segs[:len(segs)-1]
		}
		dup := false
		for _, p := range o.b.rt.cbPatterns {
			if p.raw == pattern {
				dup = true
				break
			}
		}
		o.b.dupWarnFirst("callback", pattern, dup)
		o.b.rt.cbPatterns = append(o.b.rt.cbPatterns, cbRoute{raw: pattern, segs: segs, wildcard: wild, handlers: h})
	})
}

// UnknownCallback routes inline button presses whose callback_data matched no Callback() route
func (o *On) UnknownCallback() *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("unknown_callback", "UnknownCallback()", o.b.rt.unknownCB != nil)
		o.b.rt.unknownCB = h
	})
}

// State routes messages sent while the user is in an FSM state
func (o *On) State(state string) *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("state", state, o.b.rt.states[state] != nil)
		o.b.rt.states[state] = h
	})
}

// Unknown routes messages that look like a command (right prefix, starts with a letter) but are not registered
func (o *On) Unknown() *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("unknown", "Unknown()", o.b.rt.unknown != nil)
		o.b.rt.unknown = h
	})
}

// Msg routes any message nothing else matched
func (o *On) Msg() *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("msg", "Msg()", o.b.rt.anyMsg != nil)
		o.b.rt.anyMsg = h
	})
}

// Edit routes edited messages
func (o *On) Edit() *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("edit", "Edit()", o.b.rt.edited != nil)
		o.b.rt.edited = h
	})
}

// Kind routes messages of one content kind
func (o *On) Kind(k Kind) *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("kind", string(k), o.b.rt.kinds[k] != nil)
		o.b.rt.kinds[k] = h
	})
}

// Photo routes photo messages
func (o *On) Photo() *Route { return o.Kind(KindPhoto) }

// Video routes video messages
func (o *On) Video() *Route { return o.Kind(KindVideo) }

// Audio routes music messages
func (o *On) Audio() *Route { return o.Kind(KindAudio) }

// Voice routes voice notes
func (o *On) Voice() *Route { return o.Kind(KindVoice) }

// Document routes file messages
func (o *On) Document() *Route { return o.Kind(KindDocument) }

// Animation routes gifs
func (o *On) Animation() *Route { return o.Kind(KindAnimation) }

// Sticker routes stickers
func (o *On) Sticker() *Route { return o.Kind(KindSticker) }

// Contact routes shared contacts
func (o *On) Contact() *Route { return o.Kind(KindContact) }

// Location routes shared locations
func (o *On) Location() *Route { return o.Kind(KindLocation) }

// Join routes new member service messages
func (o *On) Join() *Route { return o.Kind(KindJoin) }

// Leave routes member left service messages
func (o *On) Leave() *Route { return o.Kind(KindLeave) }

// TopicCreated routes new topic service messages in private chats
func (o *On) TopicCreated() *Route { return o.Kind(KindTopic) }

// Payment routes successful payment receipts
func (o *On) Payment() *Route { return o.Kind(KindPayment) }

// WebApp routes data sent by mini apps through sendData
func (o *On) WebApp() *Route { return o.Kind(KindWebApp) }

// PreCheckout routes wallet pre-checkout queries; answer within 10 seconds
func (o *On) PreCheckout() *Route {
	return o.route(func(h []Handler) {
		o.b.dupWarn("pre_checkout", "PreCheckout()", o.b.rt.preCheckout != nil)
		o.b.rt.preCheckout = h
	})
}

// LifecycleChain registers start and stop hooks
type LifecycleChain struct {
	o    *On
	stop bool
}

// Start opens the startup hook registration
func (o *On) Start() *LifecycleChain { return &LifecycleChain{o: o} }

// Stop opens the shutdown hook registration
func (o *On) Stop() *LifecycleChain { return &LifecycleChain{o: o, stop: true} }

// Do registers the hook
func (l *LifecycleChain) Do(fn func(*Bot)) *On {
	l.o.b.hookMu.Lock()
	if l.stop {
		l.o.b.stopHooks = append(l.o.b.stopHooks, fn)
	} else {
		l.o.b.startHooks = append(l.o.b.startHooks, fn)
	}
	l.o.b.hookMu.Unlock()
	return l.o
}

// commandList returns documented commands in registration order
func (b *Bot) commandList() []BotCommand {
	b.rt.mu.RLock()
	defer b.rt.mu.RUnlock()
	return append([]BotCommand(nil), b.rt.descs...)
}

// newCooldown builds a per-route, per-user cooldown middleware
func newCooldown(d time.Duration, alert string) Handler {
	var mu sync.Mutex
	last := map[int64]time.Time{}
	return func(c *Ctx) {
		uid := c.UserID()
		now := time.Now()
		mu.Lock()
		if len(last) > 2048 {
			for k, t := range last {
				if now.Sub(t) > d {
					delete(last, k)
				}
			}
		}
		prev, seen := last[uid]
		if seen && now.Sub(prev) < d {
			mu.Unlock()
			if alert != "" {
				rem := (d - now.Sub(prev)).Round(time.Second)
				msg := alert
				if strings.Contains(alert, "%") {
					msg = fmt.Sprintf(alert, rem)
				}
				if c.Callback != nil {
					_ = c.Answer().Text(msg).Go()
				} else {
					_, _ = c.Send().Text(msg).Temp(5 * time.Second).Go()
				}
			}
			c.Abort()
			return
		}
		last[uid] = now
		mu.Unlock()
		c.Next()
	}
}

// dupWarn logs a route registered twice; the later registration replaces the earlier one
func (b *Bot) dupWarn(kind, key string, exists bool) {
	if exists {
		b.log.Warn("route registered twice, the later one wins", "kind", kind, "key", key)
	}
}

// dupWarnFirst logs a slice-scanned route registered twice; the earlier registration wins
func (b *Bot) dupWarnFirst(kind, key string, exists bool) {
	if exists {
		b.log.Warn("route registered twice, the earlier one wins", "kind", kind, "key", key)
	}
}
