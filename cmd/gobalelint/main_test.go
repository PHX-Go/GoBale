package main

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLint(t *testing.T) {
	src := `package x
func h(c *Ctx) {
	c.Reply().Text("a")                                     // bad (1)
	c.Reply().Text("a").Go()                                // ok
	c.Chat().Ban(1)                                         // bad (2)
	c.Chat().Ban(1).Go()                                    // ok
	c.Edit().Text("a").Buttons("a", "b")                    // bad (3)
	bot.On().Cmd("x").Do(func(c *Ctx) {})                   // ok
	bot.On().Cmd("y").DoE(func(c *Ctx) error { return nil }) // ok
	bot.On().Cmd("x")                                       // bad (4)
	bot.Profile().Name("x")                                 // bad (5)
	bot.Profile().Name("x").Go()                            // ok
	gobale.Fleet(a, b).Polling()                            // bad (6)
	bot.Safir().Upload(f)                                   // ok
	bot.Safir().To(p).Text("hi")                            // bad (7)
	s := c.Send().Text("a")                                 // ok (assigned)
	_ = s
	fmt.Println("x")                                        // ok
	c.Typing()                                              // ok
}`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := lintSource(fset, f)
	if len(got) != 7 {
		t.Fatalf("want 7 findings, got %d: %+v", len(got), got)
	}
}

func TestTypedLintCatchesChainVarsAndAvoidsFalsePositives(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not found")
	}
	if testing.Short() {
		t.Skip("slow")
	}

	wd, _ := os.Getwd()
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	dir := t.TempDir()

	gomod := "module example.com/linttest\n\ngo 1.26\n\nrequire github.com/PHX-Go/GoBale/v2 v2.0.0\n\nreplace github.com/PHX-Go/GoBale/v2 => " +
		strconv.Quote(filepath.ToSlash(root)) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}

	src := `package main

import gobale "github.com/PHX-Go/GoBale/v2"

type unrelated struct{}
func (u unrelated) Send() unrelated   { return u }
func (u unrelated) Text(string) int   { return 1 }

func runChecks(bot *gobale.Bot, c *gobale.Ctx) *gobale.SendChain {
	// 1. unexecuted expression chain
	c.Reply().Text("forgot go")

	// 2. chain variable mutated but never terminated with .Go()
	s := c.Send().Text("var forgot")
	s.Buttons("ok", "ok")

	// 3. unexecuted generic Call[bool]
	bot.Profile().Name("forgot")

	// valid cases
	okVar := c.Send().Text("var ok")
	okVar.Buttons("a", "a")
	_, _ = okVar.Go()

	bot.On().Cmd("x").DoE(func(c *gobale.Ctx) error { return nil })

	// unrelated type with Send().Text() must not trigger a false positive
	var u unrelated
	u.Send().Text("x")

	// returned chain is consumed by the caller
	ret := c.Send().Text("returned")
	return ret
}

func main() { _ = runChecks(nil, nil) }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Chdir(dir)

	findings, err := lintPackagesTyped([]string{"./..."})
	if err != nil {
		t.Fatalf("lintPackagesTyped failed: %v", err)
	}
	if len(findings) != 3 {
		t.Fatalf("want 3 typed findings, got %d: %+v", len(findings), findings)
	}
	joined := findings[0].Text + "\n" + findings[1].Text + "\n" + findings[2].Text
	if !strings.Contains(joined, "SendChain") || !strings.Contains(joined, "variable s") || !strings.Contains(joined, "Call") {
		t.Fatalf("unexpected findings:\n%s", joined)
	}
}
