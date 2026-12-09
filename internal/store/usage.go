package store

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/tokens"
	"strings"
	"time"
)

// V0.usage-ledger (decision 0041): the usage ledger is a measurement kept
// outside the one path (SPEC 3, "Outside the one path", item 4). One meter
// writes it; no reducer reads it.

const usageSchema = `
CREATE TABLE IF NOT EXISTS usage(
  id TEXT PRIMARY KEY, report TEXT NOT NULL, at TEXT NOT NULL, day TEXT NOT NULL,
  source TEXT NOT NULL, trigger TEXT NOT NULL, thread TEXT NOT NULL, project TEXT NOT NULL,
  provider TEXT NOT NULL, account TEXT NOT NULL, billing TEXT NOT NULL, adapter TEXT NOT NULL,
  session TEXT NOT NULL, model TEXT NOT NULL, effort TEXT NOT NULL, part TEXT NOT NULL,
  input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL,
  cache_write_5m INTEGER NOT NULL, cache_write_1h INTEGER NOT NULL, thinking INTEGER NOT NULL,
  web_search INTEGER NOT NULL, web_fetch INTEGER NOT NULL, fyr_version TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS usage_day ON usage(day);
CREATE INDEX IF NOT EXISTS usage_thread ON usage(thread, at);
CREATE INDEX IF NOT EXISTS usage_account_at ON usage(account, at);
CREATE TABLE IF NOT EXISTS usage_seen(report TEXT PRIMARY KEY, at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS usage_baseline(session TEXT PRIMARY KEY, data TEXT NOT NULL, at TEXT NOT NULL);
`

// UsageRow is one row of the ledger: one report, one model, one part.
type UsageRow struct {
	ID, Report                                                 string
	At                                                         time.Time
	Day                                                        string // the host's local day
	Source, Trigger, Thread, Project, Provider, Account        string
	Billing, Adapter, Session, Model, Effort, Part, FyrVersion string
	tokens.Count
}

// ErrUsageSeen: the report was recorded before (a replayed result).
var ErrUsageSeen = errors.New("usage report already recorded")

// RecordUsage writes one report in one transaction: it refuses a report id
// it has seen, reads the session's baseline, lets fold make the rows and
// the next baseline, and stores both. session "" keeps no baseline.
func (s *Store) RecordUsage(report, session string, at time.Time, fold func(base []byte) ([]UsageRow, []byte, error)) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO usage_seen(report,at) VALUES(?,?) ON CONFLICT(report) DO NOTHING`, report, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUsageSeen
	}
	var base []byte
	if session != "" {
		var b string
		switch err := tx.QueryRow(`SELECT data FROM usage_baseline WHERE session=?`, session).Scan(&b); {
		case err == nil:
			base = []byte(b)
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
	}
	rows, next, err := fold(base)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := tx.Exec(`INSERT INTO usage(id,report,at,day,source,trigger,thread,project,provider,account,billing,adapter,session,model,effort,part,
			input,output,cache_read,cache_write_5m,cache_write_1h,thinking,web_search,web_fetch,fyr_version)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.ID, r.Report, r.At.UTC().Format(time.RFC3339Nano), r.Day, r.Source, r.Trigger, r.Thread, r.Project, r.Provider, r.Account,
			r.Billing, r.Adapter, r.Session, r.Model, r.Effort, r.Part,
			r.Input, r.Output, r.CacheRead, r.CacheWrite5m, r.CacheWrite1h, r.Thinking, r.WebSearch, r.WebFetch, r.FyrVersion); err != nil {
			return err
		}
	}
	if session != "" && next != nil {
		if _, err := tx.Exec(`INSERT INTO usage_baseline(session,data,at) VALUES(?,?,?) ON CONFLICT(session) DO UPDATE SET data=excluded.data, at=excluded.at`,
			session, string(next), at.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UsageBaseline reads a session's baseline; nil when it has none.
func (s *Store) UsageBaseline(session string) ([]byte, error) {
	var b string
	err := s.db.QueryRow(`SELECT data FROM usage_baseline WHERE session=?`, session).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return []byte(b), err
}

// SeedUsageBaseline gives a new session its parent's baseline (a fork that
// starts from the parent's counts); a session that has one keeps it.
func (s *Store) SeedUsageBaseline(session string, data []byte, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO usage_baseline(session,data,at) VALUES(?,?,?) ON CONFLICT(session) DO NOTHING`,
		session, string(data), at.UTC().Format(time.RFC3339Nano))
	return err
}

// UsageColumns are the ledger's group keys, by the name the API uses.
var UsageColumns = map[string]string{
	"day": "day", "source": "source", "trigger": "trigger", "thread": "thread", "project": "project",
	"provider": "provider", "account": "account", "billing": "billing", "adapter": "adapter",
	"model": "model", "effort": "effort", "part": "part", "session": "session",
	// V0.usage-page: the UTC hour of a row ("2026-11-23T17"), for the status home's hourly bars; at is stored in
	// UTC RFC 3339, so its first 13 characters are that hour, and a client turns it into its own local hour.
	"hour": "substr(at, 1, 13)",
}

// UsageFilter narrows a rollup: a day range (inclusive, "" for open) and
// column = value pairs, by API name.
type UsageFilter struct {
	From, To string
	Where    map[string]string
}

// UsageGroup is one rollup row: the group's key values, by API name, and
// its sums. Weighted is the quota-equivalent token sum (input 1×, output 5×,
// cache write 1.25×/2×, cache read 0.1×, scaled by model tier).
type UsageGroup struct {
	Key      map[string]string `json:"key"`
	Reports  int64             `json:"reports"`
	Weighted float64           `json:"weighted,omitempty"`
	tokens.Count
}

// weightedSQL mirrors usage.WeightedModel so rollups carry model- and
// kind-weighted token units regardless of grouping.
const weightedSQL = `SUM((input + 5.0 * output + 1.25 * cache_write_5m + 2.0 * cache_write_1h + 0.1 * cache_read) * CASE
	WHEN lower(model) LIKE '%opus%' THEN 1.67
	WHEN lower(model) LIKE '%haiku%' OR lower(model) LIKE '%flash%' OR lower(model) LIKE '%mini%' THEN 0.33
	ELSE 1.0
END)`

// UsageRollup sums the ledger by the given keys (API names).
func (s *Store) UsageRollup(group []string, f UsageFilter) ([]UsageGroup, error) {
	var cols []string
	for _, g := range group {
		c, ok := UsageColumns[g]
		if !ok {
			return nil, fmt.Errorf("unknown usage group %q", g)
		}
		cols = append(cols, c)
	}
	var where []string
	var args []any
	if f.From != "" {
		where, args = append(where, "day >= ?"), append(args, f.From)
	}
	if f.To != "" {
		where, args = append(where, "day <= ?"), append(args, f.To)
	}
	for k, v := range f.Where {
		c, ok := UsageColumns[k]
		if !ok {
			return nil, fmt.Errorf("unknown usage filter %q", k)
		}
		where, args = append(where, c+" = ?"), append(args, v)
	}
	sel := `COUNT(DISTINCT report), SUM(input), SUM(output), SUM(cache_read), SUM(cache_write_5m), SUM(cache_write_1h), SUM(thinking), SUM(web_search), SUM(web_fetch), ` + weightedSQL
	q := "SELECT "
	if len(cols) > 0 {
		q += strings.Join(cols, ", ") + ", "
	}
	q += sel + " FROM usage"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	if len(cols) > 0 {
		q += " GROUP BY " + strings.Join(cols, ", ")
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageGroup
	for rows.Next() {
		keys := make([]string, len(cols))
		var g UsageGroup
		dst := make([]any, 0, len(cols)+10)
		for i := range keys {
			dst = append(dst, &keys[i])
		}
		var sums [8]sql.NullInt64
		var weighted sql.NullFloat64
		dst = append(dst, &g.Reports)
		for i := range sums {
			dst = append(dst, &sums[i])
		}
		dst = append(dst, &weighted)
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		g.Count = tokens.Count{Input: sums[0].Int64, Output: sums[1].Int64, CacheRead: sums[2].Int64, CacheWrite5m: sums[3].Int64,
			CacheWrite1h: sums[4].Int64, Thinking: sums[5].Int64, WebSearch: sums[6].Int64, WebFetch: sums[7].Int64}
		g.Weighted = weighted.Float64
		if g.Reports == 0 && len(cols) == 0 {
			continue // no rows: no group
		}
		g.Key = map[string]string{}
		for i, k := range group {
			g.Key[k] = keys[i]
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// V0.usage-overhead (decision 0041, phase 4): Fyr's overhead inside agent
// turns, kept apart from the measured ledger so a better method can
// recompute it. usage_overhead holds a turn's estimated tokens by part
// (resident: Fyr's tool calls, tool results and notices still in the
// context; forced: the turns the Stop hook forced to keep the view) and
// kind; usage_static the turn's main-agent requests and how many found
// the cache cold, by the static key (Fyr's prompt, tools and disallowed
// tools); usage_calibration the tokens a key adds to each request, measured
// once per key and model.
const overheadSchema = `
CREATE TABLE IF NOT EXISTS usage_overhead(report TEXT NOT NULL, part TEXT NOT NULL, kind TEXT NOT NULL, tokens INTEGER NOT NULL,
  method TEXT NOT NULL, PRIMARY KEY(report, part, kind));
CREATE TABLE IF NOT EXISTS usage_static(report TEXT PRIMARY KEY, key TEXT NOT NULL, model TEXT NOT NULL, requests INTEGER NOT NULL, cold INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS usage_calibration(key TEXT NOT NULL, model TEXT NOT NULL, tokens INTEGER NOT NULL, at TEXT NOT NULL, PRIMARY KEY(key, model));
`

// OverheadRow is one part and kind of a turn's overhead.
type OverheadRow struct {
	Part, Kind, Method string
	Tokens             int64
}

// StaticFacts are a turn's main-agent requests for the fixed-context
// overhead: the key's calibrated tokens times the requests.
type StaticFacts struct {
	Key, Model     string
	Requests, Cold int64
}

// RecordOverhead keeps a turn's overhead beside its report; written again,
// it changes nothing.
func (s *Store) RecordOverhead(report string, rows []OverheadRow, st *StaticFacts) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if r.Tokens == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO usage_overhead(report,part,kind,tokens,method) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`,
			report, r.Part, r.Kind, r.Tokens, r.Method); err != nil {
			return err
		}
	}
	if st != nil && st.Requests > 0 {
		if _, err := tx.Exec(`INSERT INTO usage_static(report,key,model,requests,cold) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`,
			report, st.Key, st.Model, st.Requests, st.Cold); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Calibration reads the tokens a static key adds to each request on a
// model; ok is false before it was measured.
func (s *Store) Calibration(key, model string) (int64, bool, error) {
	var n int64
	err := s.db.QueryRow(`SELECT tokens FROM usage_calibration WHERE key=? AND model=?`, key, model).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return n, err == nil, err
}

// PutCalibration keeps a measured key.
func (s *Store) PutCalibration(key, model string, tokens int64, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO usage_calibration(key,model,tokens,at) VALUES(?,?,?,?) ON CONFLICT(key,model) DO UPDATE SET tokens=excluded.tokens, at=excluded.at`,
		key, model, tokens, at.UTC().Format(time.RFC3339Nano))
	return err
}

// OverheadSum is the overhead over a filter: tokens by part and kind, and
// the requests whose fixed context is not calibrated yet.
type OverheadSum struct {
	Parts        map[string]map[string]int64 `json:"parts"`
	Uncalibrated int64                       `json:"uncalibrated"`
}

// reports is the subquery that gives each report its dimensions, so the
// overhead filters like the ledger.
const reports = `(SELECT report, MIN(day) AS day, MIN(source) AS source, MIN(trigger) AS trigger, MIN(thread) AS thread,
  MIN(project) AS project, MIN(provider) AS provider, MIN(account) AS account, MIN(billing) AS billing, MIN(adapter) AS adapter,
  MIN(session) AS session, MIN(effort) AS effort FROM usage GROUP BY report)`

// UsageOverhead sums the overhead of the turns in a filter (day range and
// key = value; model and part are not keys of a turn and are refused).
func (s *Store) UsageOverhead(f UsageFilter) (OverheadSum, error) {
	where, args := []string{"1=1"}, []any{}
	if f.From != "" {
		where, args = append(where, "u.day >= ?"), append(args, f.From)
	}
	if f.To != "" {
		where, args = append(where, "u.day <= ?"), append(args, f.To)
	}
	for k, v := range f.Where {
		c, ok := UsageColumns[k]
		if !ok || k == "model" || k == "part" || k == "hour" {
			return OverheadSum{}, fmt.Errorf("the overhead cannot be filtered by %q", k)
		}
		where, args = append(where, "u."+c+" = ?"), append(args, v)
	}
	w := strings.Join(where, " AND ")
	out := OverheadSum{Parts: map[string]map[string]int64{}}
	add := func(part, kind string, n int64) {
		if n == 0 {
			return
		}
		if out.Parts[part] == nil {
			out.Parts[part] = map[string]int64{}
		}
		out.Parts[part][kind] += n
	}
	rows, err := s.db.Query(`SELECT o.part, o.kind, SUM(o.tokens) FROM usage_overhead o JOIN `+reports+` u USING(report) WHERE `+w+` GROUP BY o.part, o.kind`, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var p, k string
		var n int64
		if err := rows.Scan(&p, &k, &n); err != nil {
			rows.Close()
			return out, err
		}
		add(p, k, n)
	}
	rows.Close()
	// The fixed context: each request reads the key's tokens from the cache,
	// or writes them when the cache was cold.
	var warm, cold, unc sql.NullInt64
	err = s.db.QueryRow(`SELECT SUM(CASE WHEN c.tokens IS NULL THEN 0 ELSE (st.requests - st.cold) * c.tokens END),
		SUM(CASE WHEN c.tokens IS NULL THEN 0 ELSE st.cold * c.tokens END),
		SUM(CASE WHEN c.tokens IS NULL THEN st.requests ELSE 0 END)
		FROM usage_static st JOIN `+reports+` u USING(report) LEFT JOIN usage_calibration c ON c.key = st.key AND c.model = st.model WHERE `+w, args...).Scan(&warm, &cold, &unc)
	if err != nil {
		return out, err
	}
	add("static", "cacheRead", warm.Int64)
	add("static", "cacheWrite", cold.Int64)
	out.Uncalibrated = unc.Int64
	return out, nil
}

// V0.usage-quota: quota_samples keeps historical provider quota readings per
// (account, window) so Fyr can calibrate tokens-per-quota across cycles and
// reject intervals with external usage.
const quotaSamplesSchema = `
CREATE TABLE IF NOT EXISTS quota_samples(
  account TEXT NOT NULL,
  window TEXT NOT NULL,
  at TEXT NOT NULL,
  used_pct REAL NOT NULL,
  resets_at TEXT NOT NULL,
  PRIMARY KEY(account, window, at)
);
CREATE INDEX IF NOT EXISTS quota_samples_acct ON quota_samples(account, window, at);
`

// QuotaSample is one recorded quota reading for an account window.
type QuotaSample struct {
	Account  string
	Window   string
	At       time.Time
	UsedPct  float64
	ResetsAt time.Time
}

// UsageAccountRow is one ledger row for an account, used for exact time-window
// attribution against quota windows and sample intervals.
type UsageAccountRow struct {
	At     time.Time
	Report string
	Model  string
	tokens.Count
}

const (
	quotaSampleKeep        = 30 * 24 * time.Hour
	quotaSampleMinInterval = 30 * time.Minute
	quotaSampleMinDeltaPct = 0.5
)

// RecordQuotaSample stores a quota reading when it adds signal (first reading,
// reset time moved, utilization changed by >= 0.5 %, or >= 30 min since the
// previous sample), and prunes samples older than 30 days.
func (s *Store) RecordQuotaSample(q QuotaSample) error {
	if q.Account == "" || q.Window == "" || q.At.IsZero() {
		return nil
	}
	at := q.At.UTC()
	var resets string
	if !q.ResetsAt.IsZero() {
		resets = q.ResetsAt.UTC().Format(time.RFC3339)
	}
	var prevAtStr, prevResets string
	var prevPct float64
	err := s.db.QueryRow(`SELECT at, used_pct, resets_at FROM quota_samples WHERE account = ? AND window = ? ORDER BY at DESC LIMIT 1`,
		q.Account, q.Window).Scan(&prevAtStr, &prevPct, &prevResets)
	if err == nil {
		prevAt, parseErr := time.Parse(time.RFC3339Nano, prevAtStr)
		delta := q.UsedPct - prevPct
		if delta < 0 {
			delta = -delta
		}
		if parseErr == nil && prevResets == resets && delta < quotaSampleMinDeltaPct && at.Sub(prevAt) < quotaSampleMinInterval {
			return nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := s.db.Exec(`INSERT INTO quota_samples(account, window, at, used_pct, resets_at) VALUES(?,?,?,?,?) ON CONFLICT(account, window, at) DO UPDATE SET used_pct=excluded.used_pct, resets_at=excluded.resets_at`,
		q.Account, q.Window, at.Format(time.RFC3339Nano), q.UsedPct, resets); err != nil {
		return err
	}
	cut := at.Add(-quotaSampleKeep).Format("2006-01-02T15:04:05")
	_, err = s.db.Exec(`DELETE FROM quota_samples WHERE account = ? AND window = ? AND substr(at, 1, 19) < ?`, q.Account, q.Window, cut)
	return err
}

// QuotaSamples returns stored quota samples for account since the given time,
// ordered by window and timestamp.
func (s *Store) QuotaSamples(account string, since time.Time) ([]QuotaSample, error) {
	cut := since.UTC().Add(-time.Second).Format("2006-01-02T15:04:05")
	rows, err := s.db.Query(`SELECT window, at, used_pct, resets_at FROM quota_samples WHERE account = ? AND substr(at, 1, 19) >= ? ORDER BY window, at`,
		account, cut)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QuotaSample
	for rows.Next() {
		var win, atStr, resStr string
		var pct float64
		if err := rows.Scan(&win, &atStr, &pct, &resStr); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, atStr)
		if err != nil || at.Before(since) {
			continue
		}
		var res time.Time
		if resStr != "" {
			res, _ = time.Parse(time.RFC3339Nano, resStr)
		}
		out = append(out, QuotaSample{Account: account, Window: win, At: at, UsedPct: pct, ResetsAt: res})
	}
	return out, rows.Err()
}

// UsageAccountRows returns ledger rows for account with at >= since (exact UTC
// comparison), ordered by timestamp. Used to attribute tokens to exact quota
// windows and sample intervals in one query per account.
func (s *Store) UsageAccountRows(account string, since time.Time) ([]UsageAccountRow, error) {
	cut := since.UTC().Add(-time.Second).Format("2006-01-02T15:04:05")
	rows, err := s.db.Query(`SELECT at, report, model, input, output, cache_read, cache_write_5m, cache_write_1h, thinking
		FROM usage WHERE account = ? AND substr(at, 1, 19) >= ? ORDER BY at`, account, cut)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageAccountRow
	for rows.Next() {
		var atStr string
		var r UsageAccountRow
		if err := rows.Scan(&atStr, &r.Report, &r.Model, &r.Input, &r.Output, &r.CacheRead, &r.CacheWrite5m, &r.CacheWrite1h, &r.Thinking); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, atStr)
		if err != nil || at.Before(since) {
			continue
		}
		r.At = at
		out = append(out, r)
	}
	return out, rows.Err()
}
