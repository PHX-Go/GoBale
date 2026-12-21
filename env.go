package gobale

import (
	"bufio"
	"log/slog"
	"os"
	"strings"
)

// LoadEnv reads KEY=VALUE files into the process environment (default ".env" in the working directory).
// Existing environment variables win, missing files are ignored, "#" starts a comment, quotes are stripped.
func LoadEnv(paths ...string) {
	if len(paths) == 0 {
		paths = []string{".env"}
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
				v = v[1 : len(v)-1]
			} else if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
			if _, exists := os.LookupEnv(k); !exists && k != "" {
				_ = os.Setenv(k, v)
			}
		}
		if err := sc.Err(); err != nil {
			slog.Warn("cannot read env file", "component", "gobale", "path", p, "err", err)
		}
		f.Close()
	}
}
