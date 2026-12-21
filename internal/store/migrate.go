package store

// The store's schema version (V0.versioned-store): the key-value table holds
// the schema version a store is at, and Open runs the migrations after it
// in order, each once. A migration and the version it reaches commit in one
// transaction, so a migration that fails leaves the version it started from
// and the next Open runs it again.

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"
)

// SchemaKey is the key of the schema version in the key-value table.
const SchemaKey = "store.schema"

// BaseVersion is the oldest schema version Open accepts, and the version a
// new store starts at (V0.store-squash). A store below it is refused.
const BaseVersion = 5

// UpgradeThrough names a build that migrates a store below BaseVersion:
// such a store opens there once, and then here.
const UpgradeThrough = "a Fyr release from 17 Dec 2026 to 21 Dec 2026 (build-877a0b2d9307 is one)"

// migration is one step of the schema: run changes the records in tx and
// stores what it changed. It must be safe to run on a store it already ran
// on, which happens only when the commit of its version failed.
type migration struct {
	name string
	run  func(tx *sql.Tx, now time.Time) error
}

// migrations is the schema after BaseVersion, in order: step i brings a
// store to version BaseVersion+i+1. A new step goes at the end, and a step
// is never changed or removed while a store may still be below it.
var migrations = []migration{}

// SchemaVersion is the version Open brings a store to.
func SchemaVersion() int { return BaseVersion + len(migrations) }

// migrate brings the store to SchemaVersion. A store without a version is
// new when it holds no records, and starts at BaseVersion; one with records
// was written before V0.versioned-store and is refused, as is a store below
// BaseVersion.
func (s *Store) migrate(now time.Time) error {
	v, err := schemaVersion(s.db)
	if err != nil {
		return err
	}
	if v > SchemaVersion() {
		// A newer build migrated this store and this one is older, as after
		// a rollback (deploy's launcher). Every step so far adds or repairs
		// records in the shape this build reads, so it opens as it is.
		log.Printf("store: schema %d is newer than this build's %d; opening it as it is", v, SchemaVersion())
		return nil
	}
	if v == 0 {
		empty, err := isEmpty(s.db)
		if err != nil {
			return err
		}
		if !empty {
			return tooOld(v)
		}
		if _, err := s.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO NOTHING`, SchemaKey, strconv.Itoa(BaseVersion)); err != nil {
			return err
		}
		if v, err = schemaVersion(s.db); err != nil {
			return err
		}
	}
	if v < BaseVersion {
		return tooOld(v)
	}
	for i := v - BaseVersion; i < len(migrations); i++ {
		if err := s.step(i, now); err != nil {
			return fmt.Errorf("store: migration %d (%s): %w", BaseVersion+i+1, migrations[i].name, err)
		}
	}
	return nil
}

// tooOld is the refusal of a store below BaseVersion: it says which build
// migrates it.
func tooOld(v int) error {
	return fmt.Errorf("store: this database is at schema %d, older than %d, the oldest this build opens. "+
		"Run %s on it once, which brings it to %d, then this build; or move fyr.db aside to start with an empty one",
		v, BaseVersion, UpgradeThrough, BaseVersion)
}

// isEmpty: the store holds no thread, view, change or project yet.
func isEmpty(q querier) (bool, error) {
	for _, table := range []string{"threads", "views", "changes", "projects"} {
		var n int
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM ` + table + `)`).Scan(&n); err != nil {
			return false, err
		}
		if n != 0 {
			return false, nil
		}
	}
	return true, nil
}

// step runs migration i and records version BaseVersion+i+1 in one
// transaction. It reads the version again inside it, so a second process
// opening the same file does not run the step twice.
func (s *Store) step(i int, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // a no-op after Commit
	v, err := schemaVersion(tx)
	if err != nil {
		return err
	}
	to := BaseVersion + i + 1
	if v >= to {
		return nil
	}
	if err := migrations[i].run(tx, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, SchemaKey, strconv.Itoa(to)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("store: schema %d: %s", to, migrations[i].name)
	return nil
}

type querier interface {
	Query(q string, args ...any) (*sql.Rows, error)
	QueryRow(q string, args ...any) *sql.Row
}

func schemaVersion(q querier) (int, error) {
	var raw string
	err := q.QueryRow(`SELECT v FROM kv WHERE k=?`, SchemaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("store: schema version %q is not a number", raw)
	}
	return v, nil
}
