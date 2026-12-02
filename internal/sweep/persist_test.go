package sweep

import (
	"testing"
	"time"
)

// V0.persist-runtime-state: a repository's hourly PR-head fetch is not
// repeated because fyrd restarted.
func TestPullFetchTimesSurviveRestart(t *testing.T) {
	t.Parallel()
	now := time.Now()
	db := &memKV{}
	tp := &Temps{KV: db, Now: func() time.Time { return now }}
	tp.loadFetchedLocked(now)
	tp.fetched = map[string]time.Time{"/src/acme/.git": now.Add(-10 * time.Minute), "/src/old/.git": now.Add(-2 * pullFetchEvery)}
	tp.saveFetchedLocked(now)

	tp2 := &Temps{KV: db, Now: func() time.Time { return now }}
	tp2.loadFetchedLocked(now)
	if !tp2.fetched["/src/acme/.git"].Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("after restart %v", tp2.fetched)
	}
	if _, ok := tp2.fetched["/src/old/.git"]; ok {
		t.Fatal("a fetch older than pullFetchEvery came back")
	}
}
