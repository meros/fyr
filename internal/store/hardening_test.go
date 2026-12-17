package store

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/tokens"
)

func indexExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func explainPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	return strings.Join(lines, "\n")
}

// TestMigration5IndexesAndTimestamps verifies upgrading a v4 store:
// - creates usage_report, effects_state, receipts_at, usage_seen_at
// - drops redundant quota_samples_acct
// - normalizes variable-width RFC3339Nano timestamps to fixed-width UTC
// - verifies B-tree index usage via EXPLAIN QUERY PLAN.
func TestMigration5IndexesAndTimestamps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	// Construct a pre-migration-5 database (v4): includes legacy quota_samples_acct,
	// omits usage_report/effects_state/receipts_at/usage_seen_at, and stores
	// variable-width RFC3339Nano timestamps (where ".5Z" sorts BEFORE "Z"!).
	if _, err := db.Exec(`
		CREATE TABLE events(seq INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, subject TEXT NOT NULL, type TEXT NOT NULL, data TEXT NOT NULL);
		CREATE INDEX events_subject ON events(subject, seq);
		CREATE TABLE threads(id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE views(user TEXT NOT NULL, entity TEXT NOT NULL, data TEXT NOT NULL, PRIMARY KEY(user, entity));
		CREATE TABLE receipts(id TEXT PRIMARY KEY, at TEXT NOT NULL, result TEXT NOT NULL);
		CREATE TABLE kv(k TEXT PRIMARY KEY, v TEXT NOT NULL);
		CREATE TABLE projects(id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE project_groups(id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE group_providers(group_id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE providers(id TEXT PRIMARY KEY, pos INTEGER NOT NULL, data TEXT NOT NULL);
		CREATE TABLE effects(id TEXT PRIMARY KEY, thread TEXT NOT NULL, state TEXT NOT NULL, data TEXT NOT NULL, result TEXT NOT NULL DEFAULT '', at TEXT NOT NULL);
		CREATE TABLE changes(id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE push_subs(endpoint TEXT PRIMARY KEY, user TEXT NOT NULL, device TEXT NOT NULL, sub TEXT NOT NULL, created TEXT NOT NULL);
		CREATE TABLE usage(
		  id TEXT PRIMARY KEY, report TEXT NOT NULL, at TEXT NOT NULL, day TEXT NOT NULL,
		  source TEXT NOT NULL, trigger TEXT NOT NULL, thread TEXT NOT NULL, project TEXT NOT NULL,
		  provider TEXT NOT NULL, account TEXT NOT NULL, billing TEXT NOT NULL, adapter TEXT NOT NULL,
		  session TEXT NOT NULL, model TEXT NOT NULL, effort TEXT NOT NULL, part TEXT NOT NULL,
		  input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL,
		  cache_write_5m INTEGER NOT NULL, cache_write_1h INTEGER NOT NULL, thinking INTEGER NOT NULL,
		  web_search INTEGER NOT NULL, web_fetch INTEGER NOT NULL, fyr_version TEXT NOT NULL);
		CREATE INDEX usage_day ON usage(day);
		CREATE INDEX usage_thread ON usage(thread, at);
		CREATE INDEX usage_account_at ON usage(account, at);
		CREATE TABLE usage_seen(report TEXT PRIMARY KEY, at TEXT NOT NULL);
		CREATE TABLE usage_baseline(session TEXT PRIMARY KEY, data TEXT NOT NULL, at TEXT NOT NULL);
		CREATE TABLE usage_overhead(report TEXT NOT NULL, part TEXT NOT NULL, kind TEXT NOT NULL, tokens INTEGER NOT NULL, method TEXT NOT NULL, PRIMARY KEY(report, part, kind));
		CREATE TABLE usage_static(report TEXT PRIMARY KEY, key TEXT NOT NULL, model TEXT NOT NULL, requests INTEGER NOT NULL, cold INTEGER NOT NULL);
		CREATE TABLE usage_calibration(key TEXT NOT NULL, model TEXT NOT NULL, tokens INTEGER NOT NULL, at TEXT NOT NULL, PRIMARY KEY(key, model));
		CREATE TABLE quota_samples(account TEXT NOT NULL, window TEXT NOT NULL, at TEXT NOT NULL, used_pct REAL NOT NULL, resets_at TEXT NOT NULL, PRIMARY KEY(account, window, at));
		CREATE INDEX quota_samples_acct ON quota_samples(account, window, at);
		INSERT INTO kv(k,v) VALUES('store.schema','4');
	`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	// Seed variable-width timestamps: whole second ("Z"), fractional (".5Z"), and non-UTC offset ("+02:00").
	seedStmts := []string{
		`INSERT INTO usage(id,report,at,day,source,trigger,thread,project,provider,account,billing,adapter,session,model,effort,part,input,output,cache_read,cache_write_5m,cache_write_1h,thinking,web_search,web_fetch,fyr_version)
		 VALUES('u1','r1','2026-11-15T10:00:00Z','2026-11-15','agent','turn','t1','p1','claude','acct-1','sub','claude','s1','sonnet','','main',10,5,0,0,0,0,0,0,'v0')`,
		`INSERT INTO usage(id,report,at,day,source,trigger,thread,project,provider,account,billing,adapter,session,model,effort,part,input,output,cache_read,cache_write_5m,cache_write_1h,thinking,web_search,web_fetch,fyr_version)
		 VALUES('u2','r2','2026-11-15T10:00:00.5Z','2026-11-15','agent','turn','t1','p1','claude','acct-1','sub','claude','s1','sonnet','','main',20,10,0,0,0,0,0,0,'v0')`,
		`INSERT INTO usage(id,report,at,day,source,trigger,thread,project,provider,account,billing,adapter,session,model,effort,part,input,output,cache_read,cache_write_5m,cache_write_1h,thinking,web_search,web_fetch,fyr_version)
		 VALUES('u3','r3','2026-11-15T12:00:01+02:00','2026-11-15','agent','turn','t1','p1','claude','acct-1','sub','claude','s1','sonnet','','main',30,15,0,0,0,0,0,0,'v0')`,
		`INSERT INTO quota_samples(account,window,at,used_pct,resets_at) VALUES('acct-1','5h','2026-11-15T10:00:00Z',10.0,'2026-11-15T15:00:00Z')`,
		`INSERT INTO quota_samples(account,window,at,used_pct,resets_at) VALUES('acct-1','5h','2026-11-15T10:00:00.5Z',12.0,'2026-11-15T15:00:00Z')`,
		`INSERT INTO receipts(id,at,result) VALUES('cmd1','2026-11-15T10:00:00Z','{"ok":true}')`,
		`INSERT INTO effects(id,thread,state,data,result,at) VALUES('fx1','t1','done','{}','','2026-11-15T10:00:00Z')`,
		`INSERT INTO usage_seen(report,at) VALUES('r1','2026-11-15T10:00:00Z')`,
	}
	for _, stmt := range seedStmts {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	db.Close()

	// Open with current Store — runs migration 5.
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if v := version(t, s); v != SchemaVersion() {
		t.Fatalf("schema version = %d, want %d", v, SchemaVersion())
	}
	for _, want := range []string{"usage_report", "effects_state", "receipts_at", "usage_seen_at"} {
		if !indexExists(t, s.db, want) {
			t.Fatalf("expected index %s to exist after migration", want)
		}
	}
	if indexExists(t, s.db, "quota_samples_acct") {
		t.Fatalf("expected redundant index quota_samples_acct to be dropped")
	}

	// Verify exact sub-second chronological ordering and range scans after normalization.
	since := time.Date(2026, 11, 15, 10, 0, 0, 250_000_000, time.UTC) // 10:00:00.250Z
	urows, err := s.UsageAccountRows("acct-1", since)
	if err != nil {
		t.Fatal(err)
	}
	if len(urows) != 2 || urows[0].Report != "r2" || urows[1].Report != "r3" {
		t.Fatalf("UsageAccountRows since .250Z = %+v, want [r2, r3]", urows)
	}
	qrows, err := s.QuotaSamples("acct-1", since)
	if err != nil {
		t.Fatal(err)
	}
	if len(qrows) != 1 || qrows[0].UsedPct != 12.0 {
		t.Fatalf("QuotaSamples since .250Z = %+v, want single 12.0%% sample", qrows)
	}

	// Verify EXPLAIN QUERY PLAN uses B-tree indexes (no substr() full scans).
	if plan := explainPlan(t, s.rdb, `SELECT at, report, model, input, output, cache_read, cache_write_5m, cache_write_1h, thinking FROM usage WHERE account = ? AND at >= ? ORDER BY at`, "acct-1", formatUTC(since)); !strings.Contains(plan, "usage_account_at") {
		t.Fatalf("UsageAccountRows query plan did not use usage_account_at:\n%s", plan)
	}
	if plan := explainPlan(t, s.rdb, `SELECT id,thread,state,data,result FROM effects WHERE state=? ORDER BY at`, EffectDone); !strings.Contains(plan, "effects_state") {
		t.Fatalf("effects query plan did not use effects_state:\n%s", plan)
	}
	if plan := explainPlan(t, s.rdb, `SELECT report FROM usage WHERE report=?`, "r1"); !strings.Contains(plan, "usage_report") {
		t.Fatalf("usage report query plan did not use usage_report:\n%s", plan)
	}
	if plan := explainPlan(t, s.db, `DELETE FROM quota_samples WHERE account = ? AND window = ? AND at < ?`, "acct-1", "5h", formatUTC(since)); !strings.Contains(plan, "sqlite_autoindex_quota_samples") {
		t.Fatalf("quota_samples prune plan did not use PRIMARY KEY index:\n%s", plan)
	}
}

func TestWALReaderWriterPoolAndSnapshot(t *testing.T) {
	s, _ := open(t)
	if s.rdb == s.db {
		t.Fatal("file-backed store should have distinct reader and writer pools")
	}
	// Verify read pool rejects writes (mode=ro).
	if _, err := s.rdb.Exec(`INSERT INTO kv(k,v) VALUES('ro_test','bad')`); err == nil {
		t.Fatal("expected read-only pool to reject write")
	}

	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if err := s.RecordUsage("r_init", "sess1", base, func([]byte) ([]UsageRow, []byte, error) {
		return []UsageRow{{
			ID: "u_init", Report: "r_init", At: base, Day: "2026-12-01",
			Account: "acct-a", Model: "sonnet", Count: tokens.Count{Input: 100, Output: 50},
		}}, []byte("{}"), nil
	}); err != nil {
		t.Fatal(err)
	}

	// Concurrent writers and readers across WAL pools under -race.
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 20 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ts := base.Add(time.Duration(i+1) * time.Minute)
			if _, err := s.Write(func(tx *Tx) error {
				return tx.Append("t_1", "msg", map[string]any{"i": i}, ts)
			}); err != nil {
				errs <- fmt.Errorf("write %d: %w", i, err)
				return
			}
			if err := s.RecordQuotaSample(QuotaSample{
				Account: "acct-a", Window: "5h", At: ts, UsedPct: float64(i * 2), ResetsAt: base.Add(5 * time.Hour),
			}); err != nil {
				errs <- fmt.Errorf("quota %d: %w", i, err)
			}
		}(i)
	}
	for i := range 20 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := s.EventsFor("t_1", 0, 50, false); err != nil {
				errs <- fmt.Errorf("events %d: %w", i, err)
			}
			if _, err := s.UsageRollup([]string{"account"}, UsageFilter{}); err != nil {
				errs <- fmt.Errorf("rollup %d: %w", i, err)
			}
			if _, err := s.UsageOverhead(UsageFilter{}); err != nil {
				errs <- fmt.Errorf("overhead %d: %w", i, err)
			}
			if _, err := s.QuotaSamples("acct-a", base); err != nil {
				errs <- fmt.Errorf("samples %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// Verify Snapshot via read pool produces a valid, readable database copy.
	snapPath := filepath.Join(t.TempDir(), "snap.db")
	if err := s.Snapshot(snapPath); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	snap, err := Open(snapPath)
	if err != nil {
		t.Fatalf("Open snapshot: %v", err)
	}
	defer snap.Close()
	evs, err := snap.EventsFor("t_1", 0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 20 {
		t.Fatalf("snapshot has %d events, want 20", len(evs))
	}
}

func TestStorePruneRetention(t *testing.T) {
	s, _ := open(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	old := now.Add(-45 * 24 * time.Hour)
	recent := now.Add(-5 * 24 * time.Hour)
	cutoff := now.Add(-DefaultRetention)

	if _, err := s.Write(func(tx *Tx) error {
		if err := tx.PutReceipt("r_old", map[string]any{"ok": true}, old); err != nil {
			return err
		}
		if err := tx.PutReceipt("r_new", map[string]any{"ok": true}, recent); err != nil {
			return err
		}
		if err := tx.PutEffect("fx_old_done", "t1", map[string]any{"k": 1}, old); err != nil {
			return err
		}
		if err := tx.EffectDone("fx_old_done"); err != nil {
			return err
		}
		if err := tx.PutEffect("fx_old_open", "t1", map[string]any{"k": 2}, old); err != nil {
			return err
		}
		if err := tx.PutEffect("fx_new_done", "t1", map[string]any{"k": 3}, recent); err != nil {
			return err
		}
		return tx.EffectDone("fx_new_done")
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordUsage("rep_old", "", old, func([]byte) ([]UsageRow, []byte, error) {
		return []UsageRow{{ID: "u1", Report: "rep_old", At: old, Day: "2026-11-02", Account: "a", Model: "sonnet", Count: tokens.Count{Input: 10}}}, nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordUsage("rep_new", "", recent, func([]byte) ([]UsageRow, []byte, error) {
		return []UsageRow{{ID: "u2", Report: "rep_new", At: recent, Day: "2026-12-12", Account: "a", Model: "sonnet", Count: tokens.Count{Input: 20}}}, nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Prune(cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if got.Receipts != 1 || got.Effects != 1 || got.UsageSeen != 1 {
		t.Fatalf("Prune counts = %+v, want {Receipts:1 Effects:1 UsageSeen:1}", got)
	}

	if r, err := s.Receipt("r_old"); err != nil || r != nil {
		t.Fatalf("r_old still exists: %s %v", r, err)
	}
	if r, err := s.Receipt("r_new"); err != nil || r == nil {
		t.Fatalf("r_new missing: %s %v", r, err)
	}
	openFx, err := s.OpenEffects()
	if err != nil || len(openFx) != 1 || openFx[0].ID != "fx_old_open" {
		t.Fatalf("open effects after prune = %+v, %v", openFx, err)
	}
	// Ledger rows themselves must stay intact after usage_seen pruning.
	rollup, err := s.UsageRollup(nil, UsageFilter{})
	if err != nil || len(rollup) != 1 || rollup[0].Input != 30 {
		t.Fatalf("usage ledger altered by Prune: %+v, %v", rollup, err)
	}
}

func TestStoreMarshalErrorsPropagated(t *testing.T) {
	s, _ := open(t)
	bad := map[string]any{"bad": math.NaN()}
	if _, err := s.Write(func(tx *Tx) error { return tx.PutReceipt("c_bad", bad, at) }); err == nil {
		t.Fatal("PutReceipt silently ignored json.Marshal error")
	}
	if _, err := s.Write(func(tx *Tx) error { return tx.PutEffect("fx_bad", "t1", bad, at) }); err == nil {
		t.Fatal("PutEffect silently ignored json.Marshal error")
	}
	if _, err := s.MoveEffect("fx_1", EffectPending, EffectFinished, bad); err == nil {
		t.Fatal("MoveEffect silently ignored json.Marshal error")
	}
	badThread := &core.Thread{
		ID:        "t_bad",
		Decisions: []core.Decision{{ID: "d1", Input: math.NaN()}},
	}
	if _, err := s.Write(func(tx *Tx) error { return tx.PutThread(badThread) }); err == nil {
		t.Fatal("PutThread silently ignored json.Marshal error")
	}
}
