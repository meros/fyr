package store

import (
	"path/filepath"
	"testing"
	"time"
)

// V0.predb-on-format: new records keep the format; a new table, a new index
// or a new schema version changes it.
func TestSameFormat(t *testing.T) {
	s, _ := open(t)
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := s.SmokeCopy(path); err != nil {
		t.Fatal(err)
	}
	check := func(want bool, after string) {
		t.Helper()
		if got, err := s.SameFormat(path); err != nil || got != want {
			t.Fatalf("after %s: same %v (%v), want %v", after, got, err, want)
		}
	}
	check(true, "the copy")
	change := func(q string) {
		t.Helper()
		c, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err := c.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Write(func(tx *Tx) error { return tx.Append("t_1", "msg", 1, time.Now()) }); err != nil {
		t.Fatal(err)
	}
	change(`INSERT INTO kv(k,v) VALUES('a','b')`)
	check(true, "new records")
	change(`CREATE INDEX probe ON events(at)`)
	check(false, "a new index")
	change(`DROP INDEX probe`)
	check(true, "the index dropped")
	change(`UPDATE kv SET v='99' WHERE k='` + SchemaKey + `'`)
	check(false, "a new schema version")
	if _, err := s.SameFormat(filepath.Join(t.TempDir(), "none.db")); err == nil {
		t.Fatal("a missing file has a format")
	}
}
