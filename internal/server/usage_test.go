package server

import (
	"context"
	"encoding/json"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/tokens"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/usage"
)

// V0.usage-page: GET /api/usage sums the ledger by the asked keys over a
// day range and names what it counts; a bad key is a 400.
func TestUsageEndpoint(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := usage.New(st, "test", time.UTC)
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	for i, prov := range []string{"acme", "acme", "lab"} {
		r := tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-big": {Input: 1, Output: 10, CacheRead: 100}}}
		if _, err := m.Record(string(rune('a'+i)), usage.Dims{At: at.Add(time.Duration(i) * 24 * time.Hour), Provider: prov, Account: "a_" + prov, MainModel: "claude-big"}, r); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{Engine: engine.New(st), Usage: func(q usage.Query) (usage.View, error) {
		return m.Answer(q, usage.Lookup{Providers: func() map[string]string { return map[string]string{"acme": "Claude", "lab": "Lab"} },
			AccountOf: func(p string) (string, string) { return "a_" + p, "subscription" }})
	}}
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	var v usage.View
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/usage?group=provider,account&from=2026-11-20&to=2026-11-21", "", nil, "").Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Groups) != 1 || v.Groups[0].Key["provider"] != "acme" || v.Groups[0].Output != 20 || v.Groups[0].Reports != 2 {
		t.Fatalf("groups %+v", v.Groups)
	}
	if v.Names.Provider["acme"] != "Claude" || v.Names.Account["a_acme"] != "Claude" {
		t.Fatalf("names %+v", v.Names)
	}
	for _, bad := range []string{"?group=nope", "?from=yesterday", "?secret=1"} {
		if r := do(t, "GET", hs.URL+"/api/usage"+bad, "", nil, ""); r.StatusCode != 400 {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
}

// V0.usage-overhead: GET /api/usage/overhead takes the range and filters of
// /api/usage, and no groups.
func TestUsageOverheadEndpoint(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{Engine: engine.New(st), UsageOverhead: func(q usage.Query) (store.OverheadSum, error) {
		return store.OverheadSum{Parts: map[string]map[string]int64{"static": {"cacheRead": 9}}, Uncalibrated: int64(len(q.Where))}, nil
	}}
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	var o store.OverheadSum
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/usage/overhead?from=2026-11-01&project=p_1", "", nil, "").Body).Decode(&o); err != nil {
		t.Fatal(err)
	}
	if o.Parts["static"]["cacheRead"] != 9 || o.Uncalibrated != 1 {
		t.Fatalf("%+v", o)
	}
	if r := do(t, "GET", hs.URL+"/api/usage/overhead?group=model", "", nil, ""); r.StatusCode != 400 {
		t.Errorf("a group: %d", r.StatusCode)
	}
}

// V0.usage-quota: GET /api/usage/quota returns each account's live quota
// windows, pacing and calibrated tokens-per-quota estimates.
func TestUsageQuotaEndpoint(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := usage.New(st, "test", time.UTC)
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	if _, err := m.Record("q1", usage.Dims{At: now.Add(-30 * time.Minute), Source: usage.SourceTurn, Provider: "claude", Account: "a_1", MainModel: "claude-opus-5-5"},
		tokens.Report{Scope: tokens.PerTurn, Models: map[string]tokens.Count{"claude-opus-5-5": {Input: 1000, Output: 5000, CacheRead: 500_000}}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{Engine: engine.New(st), UsageQuota: func(ctx context.Context) (usage.QuotaView, error) {
		return m.QuotaEstimate(now, []quota.Status{{
			Profile:   "claude",
			Kind:      quota.KindAnthropic,
			Windows:   []quota.Window{{Name: "5 h", UsedPct: 25, ResetsAt: &reset}},
			UpdatedAt: &now,
		}}, usage.Lookup{
			Providers: func() map[string]string { return map[string]string{"claude": "Claude"} },
			AccountOf: func(string) (string, string) { return "a_1", "subscription" },
		})
	}}
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	var v usage.QuotaView
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/usage/quota", "", nil, "").Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if len(v.Accounts) != 1 || len(v.Accounts[0].Windows) != 1 || v.Accounts[0].Windows[0].EstWindowTokens <= 0 {
		t.Fatalf("unexpected usageQuota: %+v", v)
	}
}
