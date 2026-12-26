package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// V0.front-cache-split: the smoke test's copy has every record and the schema,
// and only the newest events; this build opens it and appends after them.
func TestSmokeCopyHoldsTheRecordsAndTheNewestEvents(t *testing.T) {
	s, _ := open(t)
	at := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	const n = smokeEvents + 50
	if _, err := s.Write(func(tx *Tx) error {
		for i := range n {
			if err := tx.Append("t_1", "msg", map[string]any{"i": i}, at); err != nil {
				return err
			}
		}
		return tx.PutThreadJSON("t_1", []byte(`{"id":"t_1"}`))
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := s.SetKV(fmt.Sprint("k", i), "v"); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "a?b#c.db")
	if err := s.SmokeCopy(path); err != nil {
		t.Fatal(err)
	}
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	objects := func(s *Store) (out string) {
		if err := s.db.QueryRow(`SELECT group_concat(sql, ';') FROM (SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY name)`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if a, b := objects(s), objects(c); a != b {
		t.Fatalf("schema differs:\n%s\n%s", a, b)
	}
	if v, err := c.GetKV("k2"); v != "v" || err != nil {
		t.Fatalf("kv %q %v", v, err)
	}
	if ts, err := c.Threads(); len(ts) != 1 || err != nil {
		t.Fatalf("threads %d %v", len(ts), err)
	}
	evs, err := c.EventsFor("t_1", 0, 2*n, false)
	if err != nil || len(evs) != smokeEvents || evs[len(evs)-1].Seq != n {
		t.Fatalf("%d events, %v", len(evs), err)
	}
	more, err := c.Write(func(tx *Tx) error { return tx.Append("t_1", "msg", 1, at) })
	if err != nil || more[0].Seq != n+1 {
		t.Fatalf("append after the copy: %v %v", more, err)
	}
	if evs, _ := s.EventsFor("t_1", 0, 2*n, false); len(evs) != n {
		t.Fatalf("the source has %d events, want %d", len(evs), n)
	}
}
