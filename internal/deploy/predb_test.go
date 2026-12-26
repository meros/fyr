package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// V0.predb-on-format: an update keeps a full copy of the database only when
// the new build changes its format, or when that cannot be told.
func TestUpdateKeepsAFullCopyOnlyWhenTheFormatChanges(t *testing.T) {
	for _, c := range []struct {
		name  string
		smoke func(copy string) // what the new build does to its copy
		want  bool
	}{
		{"same format", func(string) {}, false},
		{"new format", func(p string) { os.WriteFile(p, []byte("db2"), 0o600) }, true},
		{"unknown", func(p string) { os.Remove(p) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, w := install(t, false)
			run := d.Run
			d.Run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
				if len(args) > 3 && args[1] == "selftest" {
					c.smoke(filepath.Join(args[3], "fyr.db"))
				}
				return run(ctx, dir, args...)
			}
			w.Step(context.Background())
			next := target(d.Data, "next")
			for end := time.Now().Add(5 * time.Second); next == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				next = target(d.Data, "next")
			}
			if next == "" {
				t.Fatal("not switched")
			}
			_, err := os.Stat(filepath.Join(d.Data, "builds", next, "pre.db"))
			if got := err == nil; got != c.want {
				t.Fatalf("full copy kept: %v, want %v", got, c.want)
			}
		})
	}
}
