package gobale

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// candidate is a command-looking prefix of a message; it becomes a command only when a route is registered for it
type candidate struct {
	prefix  string
	name    string
	payload string
}

// parseCandidate splits "<prefix>name[@bot] payload" without deciding whether the command exists
func (c *Ctx) parseCandidate() {
	if c.Callback != nil || c.Message == nil {
		return
	}
	text := strings.TrimSpace(c.Message.Content())
	if c.Bot.normDigits {
		text = ToEnDigits(text)
	}
	for _, p := range c.Bot.prefixes {
		if !strings.HasPrefix(text, p) || len(text) == len(p) {
			continue
		}
		rest := text[len(p):]
		head, payload := rest, ""
		if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
			head, payload = rest[:i], strings.TrimSpace(rest[i:])
		}
		name := head
		if n, target, ok := strings.Cut(head, "@"); ok {
			if me := c.Bot.Username(); me != "" && !strings.EqualFold(target, me) {
				return // addressed to another bot
			}
			name = n
		}
		if !validCmdName(name) {
			return
		}
		c.cand = &candidate{prefix: p, name: strings.ToLower(name), payload: payload}
		return
	}
}

// validCmdName accepts letters, digits and underscore only
func validCmdName(s string) bool {
	if s == "" || len([]rune(s)) > 32 {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

// startsWithLetter gates the Unknown() route so ".5" or "/123" are never reported as unknown commands
func (cd *candidate) startsWithLetter() bool {
	for _, r := range cd.name {
		return unicode.IsLetter(r)
	}
	return false
}

// cmdRoute is a registered command with its allowed prefixes
type cmdRoute struct {
	handlers []Handler
	prefixes []string
}

func (cr *cmdRoute) allows(prefix string) bool {
	if len(cr.prefixes) == 0 {
		return true
	}
	for _, p := range cr.prefixes {
		if p == prefix {
			return true
		}
	}
	return false
}

// Prefix returns the prefix the command was written with ("/" or a custom one such as ".")
func (c *Ctx) Prefix() string { return c.prefix }

// IsUnknownCmd reports that the message looks like a command nobody registered (only seen in Unknown() routes)
func (c *Ctx) IsUnknownCmd() bool { return c.unknown }

// Prefixes sets the accepted command prefixes (default "/"), e.g. Prefixes("/", ".")
func (b *Builder) Prefixes(p ...string) *Builder {
	b.prefixes = p
	return b
}

func validatePrefixes(p []string) ([]string, error) {
	if len(p) == 0 {
		return []string{"/"}, nil
	}
	seen := map[string]bool{}
	for _, x := range p {
		if x == "" || strings.IndexFunc(x, unicode.IsSpace) >= 0 || strings.ContainsAny(x, "@") {
			return nil, fmt.Errorf("gobale: invalid command prefix %q", x)
		}
		for _, r := range x {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
				return nil, fmt.Errorf("gobale: command prefix %q must not contain letters, digits or _", x)
			}
		}
		if seen[x] {
			return nil, fmt.Errorf("gobale: duplicate command prefix %q", x)
		}
		seen[x] = true
	}
	return p, nil
}

// ---- flags ----

type flagKind uint8

const (
	flagString flagKind = iota
	flagInt
	flagBool
)

type flagSpec struct {
	short, long string
	kind        flagKind
	def         any
	hasDef      bool
	required    bool
	help        string
}

func (f *flagSpec) label() string {
	switch {
	case f.short != "" && f.long != "":
		return "-" + f.short + "|--" + f.long
	case f.long != "":
		return "--" + f.long
	}
	return "-" + f.short
}

// FlagError describes a rejected flag usage
type FlagError struct {
	Flag   string
	Reason string
}

func (e *FlagError) Error() string { return fmt.Sprintf("flag %s: %s", e.Flag, e.Reason) }

// FlagBuilder declares one flag; it also carries every Route method so the chain can continue
type FlagBuilder struct {
	*Route
	spec *flagSpec
}

// Flag declares a flag of a command: short ("d" for -d) and/or long ("days" for --days), either may be empty.
// Only declared flags are parsed; any other "-x" or "--y" token stays an ordinary argument.
func (r *Route) Flag(short, long string) *FlagBuilder {
	if r.cmd == "" {
		panic("gobale: Flag() is only available on Cmd() routes")
	}
	if short == "" && long == "" {
		panic("gobale: Flag() needs a short or a long name")
	}
	if short != "" && len([]rune(short)) != 1 {
		panic(fmt.Sprintf("gobale: short flag %q must be one character", short))
	}
	if long != "" && len([]rune(long)) < 2 {
		panic(fmt.Sprintf("gobale: long flag %q must have at least two characters", long))
	}
	for _, n := range []string{short, long} {
		for _, r2 := range n {
			if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) && r2 != '-' && r2 != '_' {
				panic(fmt.Sprintf("gobale: invalid flag name %q", n))
			}
		}
	}
	for _, f := range r.flags {
		if (short != "" && f.short == short) || (long != "" && f.long == long) {
			panic(fmt.Sprintf("gobale: flag %s declared twice on /%s", f.label(), r.cmd))
		}
	}
	spec := &flagSpec{short: short, long: long, kind: flagString}
	r.flags = append(r.flags, spec)
	return &FlagBuilder{Route: r, spec: spec}
}

// Str makes the flag take a text value (default kind)
func (f *FlagBuilder) Str() *FlagBuilder { f.spec.kind = flagString; return f }

// Int makes the flag take an integer value; Persian and Arabic digits are accepted
func (f *FlagBuilder) Int() *FlagBuilder { f.spec.kind = flagInt; return f }

// Bool makes the flag a switch: present means true, or --name=false
func (f *FlagBuilder) Bool() *FlagBuilder { f.spec.kind = flagBool; return f }

// Default sets the value used when the flag is absent; the type must match the flag kind
func (f *FlagBuilder) Default(v any) *FlagBuilder {
	switch f.spec.kind {
	case flagString:
		if _, ok := v.(string); !ok {
			panic(fmt.Sprintf("gobale: default of %s must be a string", f.spec.label()))
		}
	case flagInt:
		switch n := v.(type) {
		case int:
			v = int64(n)
		case int64:
		default:
			panic(fmt.Sprintf("gobale: default of %s must be an integer", f.spec.label()))
		}
	case flagBool:
		if _, ok := v.(bool); !ok {
			panic(fmt.Sprintf("gobale: default of %s must be a bool", f.spec.label()))
		}
	}
	f.spec.def, f.spec.hasDef = v, true
	return f
}

// Required makes the flag mandatory
func (f *FlagBuilder) Required() *FlagBuilder { f.spec.required = true; return f }

// Help documents the flag in the generated usage text
func (f *FlagBuilder) Help(text string) *FlagBuilder { f.spec.help = text; return f }

// StrictFlags rejects undeclared flag-looking tokens (like --foo or -x) instead of keeping them as arguments
func (r *Route) StrictFlags() *Route { r.strict = true; return r }

// OnFlagError replaces the default usage reply sent when flags are invalid
func (r *Route) OnFlagError(fn func(*Ctx, *FlagError)) *Route { r.onFlagErr = fn; return r }

// Prefix restricts the command to the given prefixes (for example "." only)
func (r *Route) Prefix(p ...string) *Route { r.prefixes = p; return r }

// Usage returns the generated usage line and flag help of the command
func (r *Route) usageText() string {
	prefix := "/"
	if len(r.prefixes) > 0 {
		prefix = r.prefixes[0]
	}
	var sb strings.Builder
	sb.WriteString(prefix)
	sb.WriteString(r.cmd)
	for _, f := range r.flags {
		part := f.label()
		switch f.kind {
		case flagInt:
			part += " عدد"
		case flagString:
			part += " متن"
		}
		if f.required {
			sb.WriteString(" ")
			sb.WriteString(part)
		} else {
			sb.WriteString(" [")
			sb.WriteString(part)
			sb.WriteString("]")
		}
	}
	for _, f := range r.flags {
		if f.help != "" {
			sb.WriteString("\n")
			sb.WriteString(f.label())
			sb.WriteString(" : ")
			sb.WriteString(f.help)
		}
	}
	return sb.String()
}

func flagMiddleware(rt *Route) Handler {
	specs := append([]*flagSpec(nil), rt.flags...)
	strict, onErr, usage := rt.strict, rt.onFlagErr, rt.usageText()
	return func(c *Ctx) {
		pos, vals, set, ferr := parseFlags(splitArgs(c.payload), specs, strict)
		if ferr != nil {
			if onErr != nil {
				onErr(c, ferr)
			} else {
				_, _ = c.Reply().Text("⚠️ " + ferr.Flag + ": " + ferr.Reason + "\n\nاستفاده:\n" + usage).Go()
			}
			c.Abort()
			return
		}
		c.args, c.flags, c.flagSet = pos, vals, set
		c.Next()
	}
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(ToEnDigits(s), 64)
	return err == nil
}

// parseFlags separates declared flags from positional arguments
func parseFlags(toks []string, specs []*flagSpec, strict bool) (pos []string, vals map[string]any, set map[string]bool, ferr *FlagError) {
	vals, set = map[string]any{}, map[string]bool{}
	byShort, byLong := map[string]*flagSpec{}, map[string]*flagSpec{}
	for _, s := range specs {
		if s.short != "" {
			byShort[s.short] = s
		}
		if s.long != "" {
			byLong[s.long] = s
		}
	}
	// find returns the declared spec of a token and whether the token merely looks like a flag
	find := func(tok string) (spec *flagSpec, inline string, hasInline, looks bool) {
		switch {
		case strings.HasPrefix(tok, "--") && len(tok) > 2:
			name, val, has := strings.Cut(tok[2:], "=")
			return byLong[name], val, has, true
		case strings.HasPrefix(tok, "-") && len(tok) >= 2 && !isNumber(tok):
			name, val, has := strings.Cut(tok[1:], "=")
			if len([]rune(name)) == 1 {
				return byShort[name], val, has, true
			}
			return nil, "", false, true
		}
		return nil, "", false, false
	}
	store := func(s *flagSpec, v any) {
		for _, k := range []string{s.short, s.long} {
			if k != "" {
				vals[k], set[k] = v, true
			}
		}
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "--" {
			pos = append(pos, toks[i+1:]...)
			break
		}
		spec, inline, hasInline, looks := find(t)
		if spec == nil {
			if looks && strict {
				return nil, nil, nil, &FlagError{Flag: t, Reason: "پرچم ناشناخته"}
			}
			pos = append(pos, t)
			continue
		}
		if spec.kind == flagBool {
			v := true
			if hasInline {
				switch strings.ToLower(inline) {
				case "true", "1", "yes", "on":
				case "false", "0", "no", "off":
					v = false
				default:
					return nil, nil, nil, &FlagError{Flag: spec.label(), Reason: "مقدار بولی نامعتبر"}
				}
			}
			store(spec, v)
			continue
		}
		var raw string
		switch {
		case hasInline:
			raw = inline
		case i+1 < len(toks):
			if next, _, _, _ := find(toks[i+1]); next != nil {
				return nil, nil, nil, &FlagError{Flag: spec.label(), Reason: "مقدار لازم است"}
			}
			i++
			raw = toks[i]
		default:
			return nil, nil, nil, &FlagError{Flag: spec.label(), Reason: "مقدار لازم است"}
		}
		if spec.kind == flagInt {
			n, err := strconv.ParseInt(ToEnDigits(raw), 10, 64)
			if err != nil {
				return nil, nil, nil, &FlagError{Flag: spec.label(), Reason: "باید عدد صحیح باشد"}
			}
			store(spec, n)
		} else {
			store(spec, raw)
		}
	}
	for _, s := range specs {
		if k := firstNonEmpty(s.long, s.short); !set[k] {
			if s.required {
				return nil, nil, nil, &FlagError{Flag: s.label(), Reason: "الزامی است"}
			}
			if s.hasDef {
				store(s, s.def)
				// defaults are not "set by the user"
				for _, n := range []string{s.short, s.long} {
					if n != "" {
						delete(set, n)
					}
				}
			}
		}
	}
	return pos, vals, set, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// splitArgs splits on whitespace and keeps "quoted text", 'quoted' and «quoted» together
func splitArgs(s string) []string {
	closers := map[rune]rune{'"': '"', '\'': '\'', '«': '»', '“': '”'}
	var out []string
	var cur strings.Builder
	var closer rune
	started := false
	flush := func() {
		if started {
			out = append(out, cur.String())
			cur.Reset()
			started = false
		}
	}
	for _, r := range s {
		switch {
		case closer != 0:
			if r == closer {
				closer = 0
			} else {
				cur.WriteRune(r)
			}
		case closers[r] != 0 && (!started || strings.HasSuffix(cur.String(), "=")):
			// a quote opens a value at token start or right after "="
			closer, started = closers[r], true
		case unicode.IsSpace(r):
			flush()
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	flush()
	return out
}

// Has reports whether the user passed the flag (by short or long name)
func (c *Ctx) Has(name string) bool { return c.flagSet[name] }

// FlagString returns a text flag (or its default)
func (c *Ctx) FlagString(name string, def ...string) string {
	if v, ok := c.flags[name].(string); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// FlagInt returns an integer flag (or its default)
func (c *Ctx) FlagInt(name string, def ...int) int {
	if v, ok := c.flags[name].(int64); ok {
		return int(v)
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// FlagBool returns a switch flag
func (c *Ctx) FlagBool(name string) bool {
	v, _ := c.flags[name].(bool)
	return v
}
