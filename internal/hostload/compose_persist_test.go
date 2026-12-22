package hostload

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/services"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

// V0.compose-persist: detached compose projects keep their thread ownership,
// memory reservation, and hourly notice cadence across a fyrd restart.
func TestComposeProjectsSurviveRestart(t *testing.T) {
	t.Parallel()
	fs := t.TempDir()
	write(t, filepath.Join(fs, "docker", "aaa", "memory.current"), "3G")
	now := boot
	db := kv{}
	ps := "aaa\tacme-dev\n"
	docker := func() *services.Docker {
		return &services.Docker{FS: fs, Now: func() time.Time { return now }, PS: func() (string, error) { return ps, nil }}
	}
	c := resource.Capacity{CPU: 8, Memory: 12 << 30}

	s := &services.Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s.Bash("t_a", "docker compose -p acme-dev up -d")
	s.Tick(nil, nil)
	if n := s.Notice("t_a", c); !strings.Contains(n, "compose project acme-dev") {
		t.Fatalf("initial notice %q", n)
	}

	// Simulate fyrd restart with containers still running.
	now = now.Add(5 * time.Minute)
	s2 := &services.Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s2.Tick(nil, nil)
	got := s2.Of("t_a")
	if len(got) != 1 || got[0].Name != "compose acme-dev" || got[0].Containers != 3<<30 {
		t.Fatalf("after restart: %+v", got)
	}
	ex := s2.Extras(func(string) string { return "Shop" })
	if len(ex) != 1 || ex[0].Owner != "t_a" || ex[0].Need.Mem < 3<<30 || !ex[0].Service {
		t.Fatalf("extras after restart: %+v", ex)
	}
	// An idle thread with no live cgroup still gets its project name in wait reasons.
	sampler := &Sampler{Proc: t.TempDir(), Cores: 4, Detect: &learn.Detector{}, Services: s2, Project: func(string) string { return "Shop" }, Now: func() time.Time { return now }}
	sampler.Tick()
	if sex := sampler.ServiceExtras(); len(sex) != 1 || sex[0].Name != "Shop" {
		t.Fatalf("sampler service extras: %+v", sex)
	}
	if n := s2.Notice("t_a", c); n != "" {
		t.Fatalf("notice repeated before serviceNoticeEvery: %q", n)
	}
	now = now.Add(services.ServiceNoticeEvery)
	if n := s2.Notice("t_a", c); !strings.Contains(n, "compose project acme-dev") {
		t.Fatalf("notice after serviceNoticeEvery: %q", n)
	}

	// Stopping the project removes it from KV too.
	s2.Bash("t_a", "docker compose -p acme-dev down")
	s3 := &services.Services{Docker: docker(), KV: db, Now: func() time.Time { return now }}
	s3.Tick(nil, nil)
	if len(s3.Of("t_a")) != 0 {
		t.Fatalf("still tracked after down + restart: %+v", s3.Of("t_a"))
	}
}
