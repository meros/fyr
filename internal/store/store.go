// Package store keeps Fyr's state in one SQLite file: an append-only event
// log, JSON projections of threads and per-user views, and command receipts.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	_ "modernc.org/sqlite"
)

type Store struct {
	db  *sql.DB // writer pool (MaxOpenConns=1, BEGIN IMMEDIATE)
	rdb *sql.DB // read-only WAL pool (mode=ro, MaxOpenConns=4); equals db for OpenMemory
	// slim are the threads the engine keeps as their row only: a write of one is refused, so a row can
	// never be stored over its full record. Under slimMu, a leaf lock.
	slimMu sync.Mutex
	slim   map[string]bool
}

// fixedRFC3339Nano is a fixed-width 30-character UTC timestamp layout whose
// lexicographic order matches chronological order to the nanosecond, allowing
// SQLite B-tree range scans without substr().
const fixedRFC3339Nano = "2006-01-02T15:04:05.000000000Z"

func formatUTC(t time.Time) string {
	return t.UTC().Format(fixedRFC3339Nano)
}

// DefaultRetention is how long receipts, completed effects, and usage_seen
// deduplication markers are kept before Prune removes them.
const DefaultRetention = 30 * 24 * time.Hour

// PruneResult counts rows deleted by Store.Prune.
type PruneResult struct {
	Receipts  int64
	Effects   int64
	UsageSeen int64
}

// ErrSlim refuses a write of a cold thread's row.
var ErrSlim = errors.New("store: refused to write a cold thread's row over its record")

// MarkSlim records that the engine keeps thread id as its row only, or (on
// false) its full record again. While marked, PutThread and PutThreadJSON
// refuse id.
func (s *Store) MarkSlim(id string, on bool) {
	s.slimMu.Lock()
	defer s.slimMu.Unlock()
	if !on {
		delete(s.slim, id)
		return
	}
	if s.slim == nil {
		s.slim = map[string]bool{}
	}
	s.slim[id] = true
}

func (s *Store) isSlim(id string) bool {
	s.slimMu.Lock()
	defer s.slimMu.Unlock()
	return s.slim[id]
}

// Event is one line of the log. Subject is the entity id.
type Event struct {
	Seq     int64           `json:"seq"`
	At      time.Time       `json:"at"`
	Subject string          `json:"subject"`
	Type    string          `json:"type"`
	Data    json.RawMessage `json:"data"`
}

const schema = `
CREATE TABLE IF NOT EXISTS events(
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL, subject TEXT NOT NULL, type TEXT NOT NULL, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_subject ON events(subject, seq);
CREATE TABLE IF NOT EXISTS threads(id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS views(user TEXT NOT NULL, entity TEXT NOT NULL, data TEXT NOT NULL, PRIMARY KEY(user, entity));
CREATE TABLE IF NOT EXISTS receipts(id TEXT PRIMARY KEY, at TEXT NOT NULL, result TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS receipts_at ON receipts(at);
CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS projects(id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS project_groups(id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS group_providers(group_id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS goals(id TEXT PRIMARY KEY, data TEXT NOT NULL); -- V0.goals-record
CREATE TABLE IF NOT EXISTS stacks(id TEXT PRIMARY KEY, data TEXT NOT NULL); -- V0.workspace-stacks-try-ship
CREATE TABLE IF NOT EXISTS live_slots(stack_id TEXT PRIMARY KEY, data TEXT NOT NULL); -- V0.workspace-stacks-try-ship
DROP TABLE IF EXISTS workspaces; -- V0.55: workspaces are gone (decision 0017)
CREATE TABLE IF NOT EXISTS providers(id TEXT PRIMARY KEY, pos INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS effects(id TEXT PRIMARY KEY, thread TEXT NOT NULL, state TEXT NOT NULL, data TEXT NOT NULL, result TEXT NOT NULL DEFAULT '', at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS effects_state ON effects(state, at);
CREATE TABLE IF NOT EXISTS changes(id TEXT PRIMARY KEY, data TEXT NOT NULL); -- #35: host change records
CREATE TABLE IF NOT EXISTS push_subs(endpoint TEXT PRIMARY KEY, user TEXT NOT NULL, device TEXT NOT NULL, sub TEXT NOT NULL, created TEXT NOT NULL);
`

// dsn is the SQLite URI of the database file at path with Fyr's writer pragmas
// (WAL mode, busy timeout, BEGIN IMMEDIATE transactions). The path is escaped: a '?' or '#' in it would otherwise end the file name
// and start the query.
func dsn(path string) string {
	u := url.URL{Scheme: "file", Path: path,
		RawQuery: "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"}
	return u.String()
}

// readDSN is the SQLite URI for the read-only WAL reader pool.
func readDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path,
		RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	return u.String()
}

func Open(path string) (*Store, error) {
	s, err := openDSN(dsn(path))
	if err != nil {
		return nil, err
	}
	rdb, err := sql.Open("sqlite", readDSN(path))
	if err != nil {
		s.db.Close()
		return nil, fmt.Errorf("read pool: %w", err)
	}
	rdb.SetMaxOpenConns(4)
	if err := rdb.Ping(); err != nil {
		rdb.Close()
		s.db.Close()
		return nil, fmt.Errorf("read pool ping: %w", err)
	}
	s.rdb = rdb
	return s, nil
}

// OpenMemory opens an in-memory SQLite store with the same schema as Open, for
// fast isolated tests that do not test disk persistence.
func OpenMemory() (*Store, error) {
	return openDSN("file::memory:?_pragma=foreign_keys(1)&_txlock=immediate")
}

func openDSN(uri string) (*Store, error) {
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; concurrent reads use the WAL reader pool
	if _, err := db.Exec(schema + usageSchema + overheadSchema + quotaSamplesSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	s := &Store{db: db, rdb: db}
	if err := s.migrate(time.Now()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	var rerr error
	if s.rdb != nil && s.rdb != s.db {
		rerr = s.rdb.Close()
	}
	werr := s.db.Close()
	return errors.Join(rerr, werr)
}

// Prune removes receipts, completed effects (state='done'), and usage_seen
// markers with timestamp strictly older than before. Open effects and usage
// ledger rows are untouched.
func (s *Store) Prune(before time.Time) (PruneResult, error) {
	cut := formatUTC(before)
	tx, err := s.db.Begin()
	if err != nil {
		return PruneResult{}, err
	}
	defer tx.Rollback()
	var res PruneResult
	r, err := tx.Exec(`DELETE FROM receipts WHERE at < ?`, cut)
	if err != nil {
		return PruneResult{}, err
	}
	res.Receipts, _ = r.RowsAffected()
	r, err = tx.Exec(`DELETE FROM effects WHERE state = ? AND at < ?`, EffectDone, cut)
	if err != nil {
		return PruneResult{}, err
	}
	res.Effects, _ = r.RowsAffected()
	r, err = tx.Exec(`DELETE FROM usage_seen WHERE at < ?`, cut)
	if err != nil {
		return PruneResult{}, err
	}
	res.UsageSeen, _ = r.RowsAffected()
	if err := tx.Commit(); err != nil {
		return PruneResult{}, err
	}
	return res, nil
}

// Tx is one atomic write: thread and view projections, events and a receipt.
type Tx struct {
	tx     *sql.Tx
	s      *Store
	Events []Event
}

func (s *Store) Write(fn func(*Tx) error) ([]Event, error) {
	sqlTx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	tx := &Tx{tx: sqlTx, s: s}
	if err := fn(tx); err != nil {
		sqlTx.Rollback()
		return nil, err
	}
	if err := sqlTx.Commit(); err != nil {
		return nil, err // nothing was written: no events to publish
	}
	return tx.Events, nil
}

func (tx *Tx) PutThread(t *core.Thread) error {
	if t.Slim() {
		return fmt.Errorf("thread %s: %w", t.ID, ErrSlim)
	}
	b, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("marshal thread %s: %w", t.ID, err)
	}
	return tx.PutThreadJSON(t.ID, b)
}

// PutThreadJSON stores a thread the caller already marshalled. It refuses
// a thread the engine keeps as its row only (MarkSlim).
func (tx *Tx) PutThreadJSON(id string, b []byte) error {
	if tx.s != nil && tx.s.isSlim(id) {
		return fmt.Errorf("thread %s: %w", id, ErrSlim)
	}
	_, err := tx.tx.Exec(`INSERT INTO threads(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, id, string(b))
	return err
}

// DeleteThread removes a thread, its views and its events. Used only to roll
// back a freshly imported thread whose target session could not start
// (decision 0039).
func (tx *Tx) DeleteThread(id string) error {
	for _, q := range []string{`DELETE FROM threads WHERE id=?`, `DELETE FROM views WHERE entity=?`, `DELETE FROM events WHERE subject=?`} {
		if _, err := tx.tx.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

// PutChange stores a host change record (#35).
func (tx *Tx) PutChange(c *core.Change) error {
	b, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal change %s: %w", c.ID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO changes(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, c.ID, string(b))
	return err
}

// DeleteChange removes a host change record.
func (tx *Tx) DeleteChange(id string) error {
	_, err := tx.tx.Exec(`DELETE FROM changes WHERE id=?`, id)
	return err
}

// Changes are the host change records.
func (s *Store) Changes() ([]*core.Change, error) {
	rows, err := s.rdb.Query(`SELECT data FROM changes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.Change
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		c := &core.Change{}
		if err := json.Unmarshal([]byte(d), c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (tx *Tx) PutView(v *core.View) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal view %s/%s: %w", v.User, v.Entity, err)
	}
	return tx.PutViewJSON(v.User, v.Entity, b)
}

// PutViewJSON stores a view the caller already marshalled.
func (tx *Tx) PutViewJSON(user, entity string, b []byte) error {
	_, err := tx.tx.Exec(`INSERT INTO views(user,entity,data) VALUES(?,?,?) ON CONFLICT(user,entity) DO UPDATE SET data=excluded.data`, user, entity, string(b))
	return err
}

func (tx *Tx) Append(subject, typ string, data any, at time.Time) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	r, err := tx.tx.Exec(`INSERT INTO events(at,subject,type,data) VALUES(?,?,?,?)`, formatUTC(at), subject, typ, string(b))
	if err != nil {
		return err
	}
	seq, _ := r.LastInsertId()
	tx.Events = append(tx.Events, Event{Seq: seq, At: at, Subject: subject, Type: typ, Data: b})
	return nil
}

func (tx *Tx) PutReceipt(id string, result any, at time.Time) error {
	b, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("marshal receipt %s: %w", id, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO receipts(id,at,result) VALUES(?,?,?)`, id, formatUTC(at), string(b))
	return err
}

// Effects that do work outside Fyr run at most once (decision 0020 (3)):
// the reduce that returns one stores it as pending in its transaction; the
// runner claims it (started) before the work, stores the result (finished),
// and the transaction that applies the result marks it done. A deploy hands
// its result to the next daemon (later).
const (
	EffectPending  = "new"
	EffectStarted  = "started"
	EffectFinished = "finished"
	EffectLater    = "later"
	EffectDone     = "done"
)

// StoredEffect is one effect row.
type StoredEffect struct {
	ID, Thread, State string
	Data, Result      json.RawMessage
}

// PutEffect stores a new effect as pending.
func (tx *Tx) PutEffect(id, thread string, data any, at time.Time) error {
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal effect %s: %w", id, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO effects(id,thread,state,data,at) VALUES(?,?,?,?,?)`, id, thread, EffectPending, string(b), formatUTC(at))
	return err
}

// EffectDone marks an effect's result as applied.
func (tx *Tx) EffectDone(id string) error {
	_, err := tx.tx.Exec(`UPDATE effects SET state=? WHERE id=?`, EffectDone, id)
	return err
}

// MoveEffect moves an effect from one state to another and reports whether
// it was in from: a claim that two runners cannot both win.
func (s *Store) MoveEffect(id, from, to string, result any) (bool, error) {
	res := ""
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return false, fmt.Errorf("marshal effect result %s: %w", id, err)
		}
		res = string(b)
	}
	r, err := s.db.Exec(`UPDATE effects SET state=?, result=CASE WHEN ?='' THEN result ELSE ? END WHERE id=? AND state=?`, to, res, res, id, from)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// OpenEffects are the effects not done, oldest first.
func (s *Store) OpenEffects() ([]StoredEffect, error) {
	rows, err := s.rdb.Query(`SELECT id,thread,state,data,result FROM effects WHERE state<>? ORDER BY at, rowid`, EffectDone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredEffect
	for rows.Next() {
		var e StoredEffect
		var d, r string
		if err := rows.Scan(&e.ID, &e.Thread, &e.State, &d, &r); err != nil {
			return nil, err
		}
		e.Data, e.Result = json.RawMessage(d), json.RawMessage(r)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Receipt returns the stored result of a command id, or nil when it is new.
func (s *Store) Receipt(id string) (json.RawMessage, error) {
	var r string
	err := s.rdb.QueryRow(`SELECT result FROM receipts WHERE id=?`, id).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return json.RawMessage(r), err
}

func (s *Store) Threads() ([]*core.Thread, error) {
	rows, err := s.rdb.Query(`SELECT data FROM threads`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.Thread
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		t := &core.Thread{}
		if err := json.Unmarshal([]byte(d), t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Thread reads one thread as Threads does, or nil when the store has none
// (a cold thread's full record).
func (s *Store) Thread(id string) (*core.Thread, error) {
	var d string
	switch err := s.rdb.QueryRow(`SELECT data FROM threads WHERE id=?`, id).Scan(&d); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	t := &core.Thread{}
	if err := json.Unmarshal([]byte(d), t); err != nil {
		return nil, err
	}
	return t, nil
}

// View reads one user's view of an entity as Views does, or nil when the
// store has none.
func (s *Store) View(user, entity string) (*core.View, error) {
	var d string
	switch err := s.rdb.QueryRow(`SELECT data FROM views WHERE user=? AND entity=?`, user, entity).Scan(&d); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	v := &core.View{}
	if err := json.Unmarshal([]byte(d), v); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *Store) Views(user string) (map[string]*core.View, error) {
	rows, err := s.rdb.Query(`SELECT data FROM views WHERE user=?`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*core.View{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		v := &core.View{}
		if err := json.Unmarshal([]byte(d), v); err != nil {
			return nil, err
		}
		out[v.Entity] = v
	}
	return out, rows.Err()
}

// EventsFor returns the events of one subject after seq, oldest first, at
// most limit. With tail set it returns the newest limit events instead.
func (s *Store) EventsFor(subject string, after int64, limit int, tail bool) ([]Event, error) {
	q := `SELECT seq,at,subject,type,data FROM events WHERE subject=? AND seq>? ORDER BY seq LIMIT ?`
	if tail {
		q = `SELECT * FROM (SELECT seq,at,subject,type,data FROM events WHERE subject=? AND seq>? ORDER BY seq DESC LIMIT ?) ORDER BY seq`
	}
	rows, err := s.rdb.Query(q, subject, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at, d string
		if err := rows.Scan(&e.Seq, &at, &e.Subject, &e.Type, &d); err != nil {
			return nil, err
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		e.Data = json.RawMessage(d)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsBefore returns the newest limit events of a subject with seq < before, oldest first.
func (s *Store) EventsBefore(subject string, before int64, limit int) ([]Event, error) {
	rows, err := s.rdb.Query(`SELECT * FROM (SELECT seq,at,subject,type,data FROM events WHERE subject=? AND seq<? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, subject, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at, d string
		if err := rows.Scan(&e.Seq, &at, &e.Subject, &e.Type, &d); err != nil {
			return nil, err
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		e.Data = json.RawMessage(d)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetKV(k string) (string, error) {
	var v string
	err := s.rdb.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetKV stores a value; an empty value deletes the key.
func (s *Store) SetKV(k, v string) error {
	if v == "" {
		_, err := s.db.Exec(`DELETE FROM kv WHERE k=?`, k)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

// Snapshot writes a consistent copy of the database to path (VACUUM INTO)
// using the read-only WAL pool so snapshots do not block concurrent writes.
func (s *Store) Snapshot(path string) error {
	_, err := s.rdb.Exec(`VACUUM INTO ?`, path)
	return err
}

// smokeEvents is how many of the newest events a SmokeCopy holds.
const smokeEvents = 5000

// SmokeCopy writes a consistent copy of the database to the new file path
// for a build's smoke test: the whole schema and every record, but only the
// newest smokeEvents events. The event log is nearly all of a large database
// and the smoke test does not read it, so a full copy only wore the disk
// (V0.front-cache-split). It is not a backup: Snapshot is.
func (s *Store) SmokeCopy(path string) error {
	var n int
	var name, src string
	if err := s.rdb.QueryRow(`PRAGMA database_list`).Scan(&n, &name, &src); err != nil {
		return err
	}
	if src == "" {
		return s.Snapshot(path) // in memory
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=journal_mode(OFF)&_pragma=synchronous(OFF)&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // ATTACH holds for one connection
	if _, err := db.Exec(`ATTACH ? AS src`, readDSN(src)); err != nil {
		return err
	}
	tx, err := db.Begin() // one read of src: every table as of the same commit
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT type, name, sql FROM src.sqlite_master
		WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY type <> 'table'`)
	if err != nil {
		return err
	}
	type object struct{ typ, name, sql string }
	var all []object
	for rows.Next() {
		var o object
		if err := rows.Scan(&o.typ, &o.name, &o.sql); err != nil {
			rows.Close()
			return err
		}
		all = append(all, o)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, o := range all { // the tables come first, filled before their indexes
		if _, err := tx.Exec(o.sql); err != nil {
			return fmt.Errorf("copy %s: %w", o.name, err)
		}
		if o.typ != "table" {
			continue
		}
		q := `"` + strings.ReplaceAll(o.name, `"`, `""`) + `"`
		copyRows := `INSERT INTO main.` + q + ` SELECT * FROM src.` + q
		if o.name == "events" {
			copyRows += fmt.Sprintf(` WHERE seq > (SELECT COALESCE(MAX(seq), 0) FROM src.events) - %d`, smokeEvents)
		}
		if _, err := tx.Exec(copyRows); err != nil {
			return fmt.Errorf("copy %s: %w", o.name, err)
		}
	}
	return tx.Commit()
}

// SameFormat says whether the database file at path has this store's format:
// the same schema version, tables and indexes. A new build's smoke test
// leaves a SmokeCopy as that build changes it, so this tells before a switch
// whether the build will change the format (V0.predb-on-format).
func (s *Store) SameFormat(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		return false, err
	}
	db, err := sql.Open("sqlite", readDSN(path))
	if err != nil {
		return false, err
	}
	defer db.Close()
	theirs, err := format(db)
	if err != nil {
		return false, err
	}
	ours, err := format(s.rdb)
	return err == nil && ours == theirs, err
}

func format(q querier) (string, error) {
	v, err := schemaVersion(q)
	if err != nil {
		return "", err
	}
	rows, err := q.Query(`SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type, name`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	out := fmt.Sprintf("schema %d\n", v)
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return "", err
		}
		out += x + "\n"
	}
	return out, rows.Err()
}

// PushSub is one stored Web Push subscription.
type PushSub struct {
	Endpoint, User, Device string
	Sub                    json.RawMessage
}

// PutPushSub stores or replaces a subscription by its endpoint.
func (s *Store) PutPushSub(user, endpoint, device string, sub []byte) error {
	_, err := s.db.Exec(`INSERT INTO push_subs(endpoint,user,device,sub,created) VALUES(?,?,?,?,?)
ON CONFLICT(endpoint) DO UPDATE SET user=excluded.user, device=excluded.device, sub=excluded.sub`,
		endpoint, user, device, string(sub), time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) DeletePushSub(endpoint string) error {
	_, err := s.db.Exec(`DELETE FROM push_subs WHERE endpoint=?`, endpoint)
	return err
}

func (s *Store) PushSubs(user string) ([]PushSub, error) {
	rows, err := s.rdb.Query(`SELECT endpoint,user,device,sub FROM push_subs WHERE user=? ORDER BY created`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSub
	for rows.Next() {
		var p PushSub
		var sub string
		if err := rows.Scan(&p.Endpoint, &p.User, &p.Device, &sub); err != nil {
			return nil, err
		}
		p.Sub = json.RawMessage(sub)
		out = append(out, p)
	}
	return out, rows.Err()
}

// PushSubData is the stored subscription JSON of endpoint.
func (s *Store) PushSubData(endpoint string) ([]byte, bool, error) {
	var sub string
	err := s.rdb.QueryRow(`SELECT sub FROM push_subs WHERE endpoint=?`, endpoint).Scan(&sub)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return []byte(sub), err == nil, err
}

// SetPushSubData replaces the stored subscription JSON of endpoint.
func (s *Store) SetPushSubData(endpoint string, sub []byte) error {
	_, err := s.db.Exec(`UPDATE push_subs SET sub=? WHERE endpoint=?`, string(sub), endpoint)
	return err
}

func (s *Store) HasPushSub(endpoint string) (bool, error) {
	var n int
	err := s.rdb.QueryRow(`SELECT COUNT(*) FROM push_subs WHERE endpoint=?`, endpoint).Scan(&n)
	return n > 0, err
}

func (tx *Tx) PutProject(p *core.Project) error {
	b, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("marshal project %s: %w", p.ID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO projects(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, p.ID, string(b))
	return err
}

func (s *Store) Projects() ([]*core.Project, error) {
	rows, err := s.rdb.Query(`SELECT data FROM projects`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.Project
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		p := &core.Project{}
		if err := json.Unmarshal([]byte(d), p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (tx *Tx) DeleteProject(id string) error {
	_, err := tx.tx.Exec(`DELETE FROM projects WHERE id=?`, id)
	return err
}

// PutGoal stores or replaces a goal.
func (tx *Tx) PutGoal(g *core.Goal) error {
	b, err := json.Marshal(g)
	if err != nil {
		return fmt.Errorf("marshal goal %s: %w", g.ID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO goals(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, g.ID, string(b))
	return err
}

// DeleteGoal removes a goal.
func (tx *Tx) DeleteGoal(id string) error {
	_, err := tx.tx.Exec(`DELETE FROM goals WHERE id=?`, id)
	return err
}

// Goals returns every stored goal.
func (s *Store) Goals() ([]*core.Goal, error) {
	var out []*core.Goal
	err := rowsOf(s.rdb, `SELECT data FROM goals`, func(d string) error {
		g := &core.Goal{}
		out = append(out, g)
		return json.Unmarshal([]byte(d), g)
	})
	return out, err
}

// PutStack stores or replaces a stack (decision 0054).
func (tx *Tx) PutStack(st *core.Stack) error {
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("marshal stack %s: %w", st.ID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO stacks(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, st.ID, string(b))
	return err
}

// DeleteStack removes a stack.
func (tx *Tx) DeleteStack(id string) error {
	_, err := tx.tx.Exec(`DELETE FROM stacks WHERE id=?`, id)
	return err
}

// Stacks returns every stored stack.
func (s *Store) Stacks() ([]*core.Stack, error) {
	var out []*core.Stack
	err := rowsOf(s.rdb, `SELECT data FROM stacks`, func(d string) error {
		st := &core.Stack{}
		out = append(out, st)
		return json.Unmarshal([]byte(d), st)
	})
	return out, err
}

// PutLiveSlot stores or replaces a host live slot keyed by stack_id (decision 0054).
func (tx *Tx) PutLiveSlot(slot *core.HostLiveSlot) error {
	b, err := json.Marshal(slot)
	if err != nil {
		return fmt.Errorf("marshal live slot %s: %w", slot.StackID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO live_slots(stack_id,data) VALUES(?,?) ON CONFLICT(stack_id) DO UPDATE SET data=excluded.data`, slot.StackID, string(b))
	return err
}

// DeleteLiveSlot removes a host live slot by stack_id.
func (tx *Tx) DeleteLiveSlot(stackID string) error {
	_, err := tx.tx.Exec(`DELETE FROM live_slots WHERE stack_id=?`, stackID)
	return err
}

// LiveSlots returns every stored host live slot.
func (s *Store) LiveSlots() ([]*core.HostLiveSlot, error) {
	var out []*core.HostLiveSlot
	err := rowsOf(s.rdb, `SELECT data FROM live_slots`, func(d string) error {
		slot := &core.HostLiveSlot{}
		out = append(out, slot)
		return json.Unmarshal([]byte(d), slot)
	})
	return out, err
}

// PutProjectGroup stores or replaces a replicated project group (including
// tombstones, decision 0047).
func (tx *Tx) PutProjectGroup(g *core.ProjectGroup) error {
	b, err := json.Marshal(g)
	if err != nil {
		return fmt.Errorf("marshal project group %s: %w", g.ID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO project_groups(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, g.ID, string(b))
	return err
}

// DeleteProjectGroup removes a pruned project group tombstone.
func (tx *Tx) DeleteProjectGroup(id string) error {
	_, err := tx.tx.Exec(`DELETE FROM project_groups WHERE id=?`, id)
	return err
}

// ProjectGroups returns all stored project groups (live and tombstones).
func (s *Store) ProjectGroups() ([]*core.ProjectGroup, error) {
	rows, err := s.rdb.Query(`SELECT data FROM project_groups`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.ProjectGroup
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		g := &core.ProjectGroup{}
		if err := json.Unmarshal([]byte(d), g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// PutGroupProvider stores or clears a host-local provider policy for groupID
// (decision 0047). A nil or empty policy deletes the row.
func (tx *Tx) PutGroupProvider(groupID string, pol *core.ProviderPolicy) error {
	if pol == nil || pol.IsEmpty() {
		return tx.DeleteGroupProvider(groupID)
	}
	b, err := json.Marshal(pol)
	if err != nil {
		return fmt.Errorf("marshal group provider %s: %w", groupID, err)
	}
	_, err = tx.tx.Exec(`INSERT INTO group_providers(group_id,data) VALUES(?,?) ON CONFLICT(group_id) DO UPDATE SET data=excluded.data`, groupID, string(b))
	return err
}

// DeleteGroupProvider removes a host-local group provider policy.
func (tx *Tx) DeleteGroupProvider(groupID string) error {
	_, err := tx.tx.Exec(`DELETE FROM group_providers WHERE group_id=?`, groupID)
	return err
}

// GroupProviders returns this host's host-local group provider policies keyed
// by group id (decision 0047).
func (s *Store) GroupProviders() (map[string]*core.ProviderPolicy, error) {
	rows, err := s.rdb.Query(`SELECT group_id, data FROM group_providers`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*core.ProviderPolicy{}
	for rows.Next() {
		var id, d string
		if err := rows.Scan(&id, &d); err != nil {
			return nil, err
		}
		pol := &core.ProviderPolicy{}
		if err := json.Unmarshal([]byte(d), pol); err != nil {
			return nil, err
		}
		out[id] = pol
	}
	return out, rows.Err()
}

// StoredProvider is one row of the providers table read inside a transaction.
type StoredProvider struct {
	ID   string
	Pos  int
	Data []byte
}

// Providers reads all provider rows inside tx in position order.
func (tx *Tx) Providers() ([]StoredProvider, error) {
	rows, err := tx.tx.Query(`SELECT id, pos, data FROM providers ORDER BY pos, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredProvider
	for rows.Next() {
		var sp StoredProvider
		var d string
		if err := rows.Scan(&sp.ID, &sp.Pos, &d); err != nil {
			return nil, err
		}
		sp.Data = []byte(d)
		out = append(out, sp)
	}
	return out, rows.Err()
}

// PutProvider stores a provider's JSON inside tx.
func (tx *Tx) PutProvider(id string, pos int, data []byte) error {
	_, err := tx.tx.Exec(`INSERT INTO providers(id,pos,data) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET pos=excluded.pos, data=excluded.data`, id, pos, string(data))
	return err
}

// PutProvider stores a provider's settings as JSON at a position. The caller passes data without secrets; the table is additive.
func (s *Store) PutProvider(id string, pos int, data []byte) error {
	_, err := s.db.Exec(`INSERT INTO providers(id,pos,data) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET pos=excluded.pos, data=excluded.data`, id, pos, string(data))
	return err
}

// Providers returns the stored providers' JSON in position order.
func (s *Store) Providers() ([][]byte, error) {
	rows, err := s.rdb.Query(`SELECT data FROM providers ORDER BY pos, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, []byte(d))
	}
	return out, rows.Err()
}

func (s *Store) DeleteProvider(id string) error {
	_, err := s.db.Exec(`DELETE FROM providers WHERE id=?`, id)
	return err
}

// rowsOf calls fn with each row's data column of the query.
func rowsOf(q querier, query string, fn func(data string) error) error {
	rows, err := q.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return err
		}
		if err := fn(d); err != nil {
			return err
		}
	}
	return rows.Err()
}
