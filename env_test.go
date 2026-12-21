package gobale

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	_ = os.WriteFile(p, []byte("\ufeff# c\nGB_A=1\nexport GB_B=\"x y\"\nGB_C='z' \nGB_D=v # note\nGB_E=keep\n"), 0o600)
	t.Setenv("GB_E", "real")
	for _, k := range []string{"GB_A", "GB_B", "GB_C", "GB_D"} {
		os.Unsetenv(k)
	}
	LoadEnv(p, "missing.env")
	got := []string{os.Getenv("GB_A"), os.Getenv("GB_B"), os.Getenv("GB_C"), os.Getenv("GB_D"), os.Getenv("GB_E")}
	want := []string{"1", "x y", "z", "v", "real"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %q != %q", i, got[i], want[i])
		}
	}
}
