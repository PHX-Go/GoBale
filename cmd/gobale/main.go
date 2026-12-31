// Command gobale scaffolds new bot projects:
//
//	go run github.com/PHX-Go/GoBale/v2/cmd/gobale new mybot -template shop
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"
)

type data struct {
	Module  string
	Name    string
	Replace string
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] != "new" {
		fmt.Fprintln(errw, "usage: gobale new <dir> [-template basic|support|shop] [-module path] [-replace localGoBalePath]")
		var names []string
		for n := range templates {
			names = append(names, n)
		}
		sort.Strings(names)
		fmt.Fprintln(errw, "templates:", strings.Join(names, ", "))
		return 2
	}
	// flags may come before or after the directory
	var dir string
	rest := args[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		dir, rest = rest[0], rest[1:]
	}
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(errw)
	tpl := fs.String("template", "basic", "project template")
	module := fs.String("module", "", "Go module path (default: the directory name)")
	replace := fs.String("replace", "", "local GoBale path for a replace directive (development)")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if dir == "" && fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	if dir == "" {
		fmt.Fprintln(errw, "gobale: project directory is required")
		return 2
	}
	files, ok := templates[*tpl]
	if !ok {
		fmt.Fprintf(errw, "gobale: unknown template %q\n", *tpl)
		return 2
	}
	name := filepath.Base(filepath.Clean(dir))
	if !nameRe.MatchString(name) {
		fmt.Fprintf(errw, "gobale: invalid project name %q\n", name)
		return 2
	}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			fmt.Fprintf(errw, "gobale: directory %s is not empty\n", dir)
			return 1
		}
	}
	d := data{Module: *module, Name: name, Replace: *replace}
	if d.Module == "" {
		d.Module = name
	}
	if d.Replace != "" {
		d.Replace = strconv.Quote(filepath.ToSlash(d.Replace))
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		t, err := template.New(p).Delims("[[", "]]").Parse(files[p])
		if err != nil {
			fmt.Fprintln(errw, "gobale: bad template", p, err)
			return 1
		}
		target := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fmt.Fprintln(errw, "gobale:", err)
			return 1
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(errw, "gobale:", err)
			return 1
		}
		err = t.Execute(f, d)
		f.Close()
		if err != nil {
			fmt.Fprintln(errw, "gobale:", err)
			return 1
		}
		fmt.Fprintln(out, "created", target)
	}
	fmt.Fprintf(out, "\nNext steps:\n  cd %s\n  cp .env.example .env   # put your BOT_TOKEN in it\n", dir)
	if d.Replace == "" {
		fmt.Fprintln(out, "  go get github.com/PHX-Go/GoBale/v2@latest && go mod tidy")
	}
	fmt.Fprintln(out, "  go run .")
	return 0
}
