package cgroup

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.compose-persist: detached compose projects keep their thread ownership,
// memory reservation, and hourly notice cadence across a fyrd restart.
func TestComposeProjectsSurviveRestart(t *testing.T) {
	fs := t.TempDir()
	write(t, filepath.Join(fs, "docker", "aaa", "memory.current"), "3G")
	now := boot
	db := kv{}
	ps := "aaa\tacme-dev\n"
	docker := func() *Docker {
		return &Docker{FS: fs, Now: func() time.Time { return now }, PS: func() (string, error) { return ps, nil }}
	}
	c := resource.Capacity{CPU: 8, Memory: 12 << 30}

	s := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s.Bash("t_a", "docker compose -p acme-dev up -d")
	s.Tick(nil, nil)
	if n := s.Notice("t_a", c); !strings.Contains(n, "compose project acme-dev") {
		t.Fatalf("initial notice %q", n)
	}

	// Simulate fyrd restart with containers still running.
	now = now.Add(5 * time.Minute)
	s2 := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s2.Tick(nil, nil)
	got := s2.Of("t_a")
	if len(got) != 1 || got[0].Name != "compose acme-dev" || got[0].Containers != 3<<30 {
		t.Fatalf("after restart: %+v", got)
	}
	ex := s2.Extras(func(string) string { return "Shop" })
	if len(ex) != 1 || ex[0].Owner != "t_a" || ex[0].Need.Mem < 3<<30 || !ex[0].Service {
		t.Fatalf("extras after restart: %+v", ex)
	}
	if n := s2.Notice("t_a", c); n != "" {
		t.Fatalf("notice repeated before serviceNoticeEvery: %q", n)
	}
	now = now.Add(serviceNoticeEvery)
	if n := s2.Notice("t_a", c); !strings.Contains(n, "compose project acme-dev") {
		t.Fatalf("notice after serviceNoticeEvery: %q", n)
	}

	// Stopping the project removes it from KV too.
	s2.Bash("t_a", "docker compose -p acme-dev down")
	s3 := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s3.Tick(nil, nil)
	if len(s3.Of("t_a")) != 0 {
		t.Fatalf("still tracked after down + restart: %+v", s3.Of("t_a"))
	}
}

// V0.compose-persist: a Bash compose command arriving after a restart before
// the first Tick loads persisted projects instead of overwriting them.
func TestComposeBashBeforeTickPreservesPersisted(t *testing.T) {
	fs := t.TempDir()
	write(t, filepath.Join(fs, "docker", "aaa", "memory.current"), "2G")
	write(t, filepath.Join(fs, "docker", "bbb", "memory.current"), "2G")
	now := boot
	db := kv{}
	ps := "aaa\tacme-dev\nbbb\tbeta-dev\n"
	docker := func() *Docker {
		return &Docker{FS: fs, Now: func() time.Time { return now }, PS: func() (string, error) { return ps, nil }}
	}

	s := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s.Bash("t_a", "docker compose -p acme-dev up -d")

	// Restart: t_b starts a project before s2.Tick runs.
	now = now.Add(time.Minute)
	s2 := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s2.Bash("t_b", "docker compose -p beta-dev up -d")
	s2.Tick(nil, nil)
	if len(s2.Of("t_a")) != 1 || s2.Of("t_a")[0].Project != "acme-dev" {
		t.Fatalf("t_a lost after Bash before Tick: %+v", s2.Of("t_a"))
	}
	if len(s2.Of("t_b")) != 1 || s2.Of("t_b")[0].Project != "beta-dev" {
		t.Fatalf("t_b missing: %+v", s2.Of("t_b"))
	}
}
