// V0.undeclared-idle-persist (#540, V0.persist-runtime-state, V0.164):
// each thread's idle baseline outlives a fyrd restart, so undeclared heavy work
// already running at start is measured against the real baseline instead of
// becoming the baseline.
package learn

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

type countingKV struct {
	m      kv
	writes int
}

func (c *countingKV) GetKV(k string) (string, error) { return c.m.GetKV(k) }
func (c *countingKV) SetKV(k, v string) error {
	c.writes++
	return c.m.SetKV(k, v)
}

func newPersistSim(t *testing.T, db *countingKV) *sim {
	t.Helper()
	s := newSim(t)
	s.d = &Detector{KV: db}
	s.d.OnEnd = func(e Episode) { s.ends = append(s.ends, e) }
	return s
}

func restartSim(s *sim, db *countingKV) {
	s.d = &Detector{KV: db}
	s.d.OnEnd = func(e Episode) { s.ends = append(s.ends, e) }
}

// V0.undeclared-idle-persist: undeclared memory-heavy work already running
// across a fyrd restart is measured against the persisted idle baseline and
// flagged, rather than becoming the new baseline.
func TestIdleBaselineSurvivesRestartAndFlagsHeavyWork(t *testing.T) {
	db := &countingKV{m: kv{}}
	s := newPersistSim(t, db)
	s.seed("t_a", 0.9*gb)
	s.run("t_a", 90, 0.03, 0.9*gb)
	if got := s.d.Idle("t_a"); got.Mem != uint64(0.9*gb) {
		t.Fatalf("before restart idle %+v", got)
	}

	// Undeclared memory-heavy work begins (2.4 GB, low CPU).
	s.run("t_a", 15, 0.1, 2.4*gb)

	// fyrd restarts while the heavy work is running.
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	// First tick after restart has no CPU delta yet (CPU: nil).
	s.seed("t_a", 2.4*gb)
	if got := s.d.Idle("t_a"); got.Mem != uint64(0.9*gb) {
		t.Fatalf("after restart idle became %+v, want 0.9 GB", got)
	}
	if s.flag("t_a") != nil {
		t.Fatal("flagged before the window filled")
	}

	// Sustained heavy memory across the window flags against the real baseline.
	// Because the tick-0 reading at restart is already 2.4 GB and window() allows
	// slack of 1.5*ProbeEvery (7.5 s), it is still unflagged at 35 s and flags by 45 s.
	s.run("t_a", 35, 0.1, 2.4*gb)
	if s.flag("t_a") != nil {
		t.Fatal("flagged at 35 s")
	}
	s.run("t_a", 10, 0.1, 2.4*gb)
	f := s.flag("t_a")
	if f == nil || !f.OverMem || !f.MemOver {
		t.Fatalf("not flagged after restart: %+v", f)
	}
	if f.Mem < uint64(1.4*gb) || f.Mem > uint64(1.6*gb) {
		t.Fatalf("flagged mem above idle = %d, want ~1.5 GB", f.Mem)
	}

	// A second restart while the same heavy work still runs keeps the real baseline
	// and lets FlagNow act immediately under critical stall.
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_a", 2.4*gb)
	if got := s.d.FlagNow(s.now); got != "t_a" {
		t.Fatalf("FlagNow right after restart = %q, want t_a", got)
	}
	if got := s.d.Idle("t_a"); got.Mem != uint64(0.9*gb) {
		t.Fatalf("after second restart idle = %+v, want 0.9 GB", got)
	}
}

// V0.undeclared-idle-persist: normal idle threads (including flat baselines of
// servers and gradually growing CLIs) keep their idle baseline across restarts
// and are never falsely flagged; CPU-heavy work at restart does not nudge the
// restored baseline on tick 1 when CPU is nil.
func TestIdleBaselineAcrossRestartDoesNotFalseFlagNormalThread(t *testing.T) {
	db := &countingKV{m: kv{}}
	s := newPersistSim(t, db)
	s.seed("t_srv", 2.4*gb)
	s.run("t_srv", 120, 0.05, 2.4*gb)

	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_srv", 2.4*gb)
	s.run("t_srv", 5*60, 0.05, 2.4*gb)
	if s.flag("t_srv") != nil || len(s.ends) != 0 {
		t.Fatalf("normal idle thread falsely flagged after restart: %+v %+v", s.flag("t_srv"), s.ends)
	}
	if got := s.d.Idle("t_srv"); got.Mem != uint64(2.4*gb) {
		t.Fatalf("idle = %+v, want 2.4 GB", got)
	}

	// Gradually growing CLI persists its updated idle level and does not false-flag.
	s.run("t_srv", 5*60, 0.05, 2.8*gb)
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_srv", 2.8*gb)
	s.run("t_srv", 5*60, 0.05, 2.8*gb)
	if s.flag("t_srv") != nil {
		t.Fatalf("grown idle CLI falsely flagged after restart: %+v", s.flag("t_srv"))
	}

	// CPU-heavy work at restart with slight memory bump (< memThr/2) must not
	// pollute idle on tick 1 when CPU is nil.
	s.seed("t_cpu", 0.9*gb)
	s.run("t_cpu", 90, 0.03, 0.9*gb)
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_cpu", 1.3*gb) // CPU is nil; memory rose 0.4 GB (< 0.56 GB)
	if got := s.d.Idle("t_cpu"); got.Mem != uint64(0.9*gb) {
		t.Fatalf("tick 1 with nil CPU nudged idle baseline to %+v", got)
	}
	s.run("t_cpu", 50, 2.0, 1.3*gb)
	if f := s.flag("t_cpu"); f == nil || !f.OverCPU {
		t.Fatalf("CPU-heavy thread not flagged after restart: %+v", f)
	}
}

// V0.undeclared-idle-persist: a thread running an admitted job across a restart
// keeps its real idle baseline instead of seeding from the admitted job's memory.
func TestIdleBaselineAcrossRestartAdmittedThreadPreservesBaseline(t *testing.T) {
	db := &countingKV{m: kv{}}
	s := newPersistSim(t, db)
	s.seed("t_a", 0.9*gb)
	s.run("t_a", 90, 0.03, 0.9*gb)
	s.adm["t_a"] = true
	s.run("t_a", 30, 2.0, 3.0*gb)

	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_a", 3.0*gb)
	s.run("t_a", 30, 2.0, 3.0*gb)
	if s.flag("t_a") != nil {
		t.Fatal("admitted thread was flagged")
	}
	if got := s.d.Idle("t_a"); got.Mem != uint64(0.9*gb) {
		t.Fatalf("admitted job overwrote idle baseline after restart: %+v", got)
	}
	// Once released while still holding 3.0 GB, it flags against 0.9 GB.
	delete(s.adm, "t_a")
	s.run("t_a", 45, 0.1, 3.0*gb)
	if f := s.flag("t_a"); f == nil || !f.MemOver {
		t.Fatalf("released heavy work not flagged against real baseline: %+v", f)
	}
}

// V0.undeclared-idle-persist: ended threads are pruned from KV, expired entries
// are dropped, quiet drift writes are throttled, long-lived threads stay fresh,
// and KV entries are bounded.
func TestIdleBaselinePruningExpiryThrottleAndBound(t *testing.T) {
	db := &countingKV{m: kv{}}
	s := newPersistSim(t, db)
	s.seed("t_a", 0.9*gb)
	// Running a tick with only t_b means t_a's CLI ended -> t_a pruned immediately.
	s.seed("t_b", 0.9*gb)
	if raw := db.m["undeclared-idle"]; raw == "" {
		t.Fatal("expected persisted idle map in KV")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(db.m["undeclared-idle"]), &m); err != nil {
		t.Fatalf("bad JSON in KV: %v", err)
	}
	if _, ok := m["t_a"]; ok {
		t.Fatal("ended thread t_a was not pruned from KV")
	}
	if _, ok := m["t_b"]; !ok {
		t.Fatal("active thread t_b missing from KV")
	}

	// Because t_a was pruned when its CLI ended, a brand-new CLI for t_a starting
	// at 3.8 GB seeds fresh and is not falsely flagged.
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_a", 3.8*gb)
	s.run("t_a", 120, 0.1, 3.8*gb)
	if s.flag("t_a") != nil {
		t.Fatalf("new CLI after previous CLI ended was falsely flagged: %+v", s.flag("t_a"))
	}

	// t_b ended during the restart (never reappeared in readings) -> pruned after idleSpan.
	s.run("t_a", 10*60, 0.05, 3.8*gb)
	m = nil
	if err := json.Unmarshal([]byte(db.m["undeclared-idle"]), &m); err != nil {
		t.Fatalf("bad JSON in KV: %v", err)
	}
	if _, ok := m["t_b"]; ok {
		t.Fatal("thread t_b absent across restart was not pruned after idleSpan")
	}

	// Long-lived steady thread refreshes its KV stamp so it survives a restart > 24 h later.
	for range 25 {
		s.now = s.now.Add(time.Hour)
		c := 0.05
		s.d.Observe(s.now, DetectInput{Capacity: &s.cap, Config: s.cfg, Reads: []Reading{{Thread: "t_a", CPU: &c, Work: uint64(3.8 * gb)}}})
	}
	restartSim(s, db)
	s.now = s.now.Add(10 * time.Second)
	s.seed("t_a", 5.5*gb)
	if got := s.d.Idle("t_a"); got.Mem != uint64(3.8*gb) {
		t.Fatalf("long-lived thread expired before restart: idle %+v", got)
	}

	// An entry older than 24 h without observation expires on load.
	restartSim(s, db)
	s.now = s.now.Add(25 * time.Hour)
	s.seed("t_a", 5.5*gb)
	if got := s.d.Idle("t_a"); got.Mem != uint64(5.5*gb) {
		t.Fatalf("expired entry (> 24 h) was restored: idle %+v", got)
	}

	// Quiet drift writes are throttled (not written on every 5 s tick).
	db2 := &countingKV{m: kv{}}
	s2 := newPersistSim(t, db2)
	s2.seed("t_q", 0.9*gb)
	writesAfterSeed := db2.writes
	for i := 1; i <= 10; i++ { // 50 s of slightly drifting quiet readings
		s2.run("t_q", 5, 0.03, (0.9+float64(i)*0.001)*gb)
	}
	if db2.writes != writesAfterSeed {
		t.Fatalf("quiet drift wrote %d times inside 1 min throttle window", db2.writes-writesAfterSeed)
	}
	s2.run("t_q", 15, 0.03, 0.92*gb) // past 60 s -> flushes once
	if db2.writes != writesAfterSeed+1 {
		t.Fatalf("writes after 65 s = %d, want %d", db2.writes, writesAfterSeed+1)
	}

	// Bounded size: seeding > 200 threads caps KV at 200 entries.
	db3 := &countingKV{m: kv{}}
	s3 := newPersistSim(t, db3)
	reads := make([]Reading, 250)
	for i := range reads {
		reads[i] = Reading{Thread: fmt.Sprintf("t_%03d", i), Work: uint64(0.9 * gb)}
	}
	s3.d.Observe(s3.now, DetectInput{Capacity: &s3.cap, Config: s3.cfg, Reads: reads})
	m = nil
	if err := json.Unmarshal([]byte(db3.m["undeclared-idle"]), &m); err != nil {
		t.Fatalf("bad JSON in KV: %v", err)
	}
	if len(m) > 200 {
		t.Fatalf("KV grew to %d entries, want <= 200", len(m))
	}
}
