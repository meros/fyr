package store

import (
	"path/filepath"
	"testing"
)

// V0.app-session-at-start: only the open that made the database is fresh.
func TestFreshIsTheFirstOpenOnly(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "fyr.db")
	for i, want := range []bool{true, false} {
		s, err := Open(p)
		if err != nil {
			t.Fatal(err)
		}
		if s.Fresh() != want {
			t.Errorf("open %d: fresh %v", i+1, s.Fresh())
		}
		s.Close()
	}
}
