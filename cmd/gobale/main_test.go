package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot() string {
	wd, _ := os.Getwd()
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestGeneratedProjectsBuildAndTestOffline(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not found")
	}
	if testing.Short() {
		t.Skip("slow")
	}
	for name := range templates {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "my-"+name)
			var out, errb bytes.Buffer
			if code := run([]string{"new", dir, "-template", name, "-module", "example.com/my" + name, "-replace", repoRoot()}, &out, &errb); code != 0 {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
				cmd := exec.Command("go", args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOTOOLCHAIN=local")
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go %s failed:\n%s", strings.Join(args, " "), b)
				}
			}
		})
	}
}

func TestCLIValidation(t *testing.T) {
	var out, errb bytes.Buffer
	if run(nil, &out, &errb) != 2 || !strings.Contains(errb.String(), "templates:") {
		t.Fatal("usage")
	}
	dir := filepath.Join(t.TempDir(), "x")
	if run([]string{"new", dir, "-template", "nope"}, &out, &errb) != 2 {
		t.Fatal("unknown template")
	}
	if run([]string{"new", filepath.Join(t.TempDir(), "bad name!")}, &out, &errb) != 2 {
		t.Fatal("invalid name")
	}
	if run([]string{"new", dir}, &out, &errb) != 0 {
		t.Fatalf("basic: %s", errb.String())
	}
	if run([]string{"new", dir}, &out, &errb) != 1 {
		t.Fatal("must refuse a non-empty directory")
	}
	// flags after the directory work too
	if run([]string{"new", filepath.Join(t.TempDir(), "y"), "-template", "shop"}, &out, &errb) != 0 {
		t.Fatal(errb.String())
	}
}
