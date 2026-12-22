package services

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.compose-persist: a Bash compose command arriving after a restart before
// the first Tick loads persisted projects instead of overwriting them.
func TestComposeBashBeforeTickPreservesPersisted(t *testing.T) {
	t.Parallel()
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

// V0.compose-persist: persisted compose projects are pruned from memory and KV
// once their containers stop past composeGrace or their thread settles.
func TestComposeProjectsPrunedWhenStoppedOrSettled(t *testing.T) {
	t.Parallel()
	fs := t.TempDir()
	write(t, filepath.Join(fs, "docker", "bbb", "memory.current"), "2G")
	now := boot
	db := kv{}
	ps := "bbb\tbeta-dev\n" // acme-dev has no running container
	psCalls := 0
	docker := func() *Docker {
		return &Docker{FS: fs, Now: func() time.Time { return now }, PS: func() (string, error) {
			psCalls++
			return ps, nil
		}}
	}
	alive := map[string]bool{"t_a": true, "t_b": true}
	isAlive := func(th string) bool { return alive[th] }

	s := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }, Alive: isAlive}
	s.Bash("t_a", "docker compose -p acme-dev up -d")
	s.Bash("t_b", "docker compose -p beta-dev up -d")

	// After restart within composeGrace: acme-dev is still within grace.
	now = now.Add(time.Minute)
	s2 := &Services{Docker: docker(), KV: db, Now: func() time.Time { return now }, Alive: isAlive}
	s2.Tick(nil, nil)
	if !strings.Contains(db[serviceComposeKey], "acme-dev") || !strings.Contains(db[serviceComposeKey], "beta-dev") {
		t.Fatalf("within grace: kv %q", db[serviceComposeKey])
	}

	// Past composeGrace: acme-dev is pruned and removed from KV; beta-dev stays.
	now = now.Add(composeGrace)
	s2.Tick(nil, nil)
	if strings.Contains(db[serviceComposeKey], "acme-dev") || !strings.Contains(db[serviceComposeKey], "beta-dev") {
		t.Fatalf("after grace: kv %q", db[serviceComposeKey])
	}
	if len(s2.Of("t_a")) != 0 || len(s2.Of("t_b")) != 1 {
		t.Fatalf("after grace: t_a=%+v t_b=%+v", s2.Of("t_a"), s2.Of("t_b"))
	}

	// Settling t_b prunes it even though its containers still run, and skips docker.
	alive["t_b"] = false
	before := psCalls
	now = now.Add(time.Minute)
	s2.Tick(nil, nil)
	if psCalls != before {
		t.Fatalf("queried docker for settled thread: %d -> %d", before, psCalls)
	}
	if len(s2.Of("t_b")) != 0 || len(s2.Extras(func(string) string { return "Shop" })) != 0 {
		t.Fatalf("settled thread still has services: %+v", s2.Of("t_b"))
	}
	if db[serviceComposeKey] != "" {
		t.Fatalf("kv not cleared after pruning all projects: %q", db[serviceComposeKey])
	}
}

// V0.compose-persist: expired service-noticed entries are dropped on load.
func TestServiceNoticeDropsExpiredOnLoad(t *testing.T) {
	t.Parallel()
	now := boot
	db := kv{}
	c := resource.Capacity{Memory: 10 << 30}
	open := func() *Services {
		s := &Services{KV: db, Now: func() time.Time { return now }}
		s.pub.Store(&map[string][]Service{"t_a": {{Name: "compose acme", Project: "acme", Containers: 4 << 30}}})
		return s
	}
	if open().Notice("t_a", c) == "" {
		t.Fatal("no initial notice")
	}
	now = now.Add(ServiceNoticeEvery)
	s := open()
	s.mu.Lock()
	s.loadLocked()
	_, kept := s.noticed["t_a"]
	s.mu.Unlock()
	if kept {
		t.Fatal("expired notice kept at load")
	}
}
