package heavy

import (
	"strings"
	"testing"
)

// V0.services-not-jobs: the service patterns and the compose project a command names.
func TestServicesMatch(t *testing.T) {
	s := &Services{}
	for cmd, want := range map[string]bool{
		"process-compose up": true,
		"process-compose --config process-compose.yaml --tui=false":                     true,
		"/nix/store/x/bin/process-compose -f pc.yaml":                                   true,
		"process-compose down":                                                          false,
		"docker compose -f devdocker/docker-compose.yaml --project-name acme-dev up -d": true,
		"docker compose logs -f":                                                        false,
		"docker-compose up":                                                             true,
		"npm run dev":                                                                   true,
		"cd web && yarn dev --host":                                                     true,
		"pnpm dev":                                                                      true,
		"node /w/node_modules/.bin/vite":                                                true,
		"vite build":                                                                    false,
		"npm run build":                                                                 false,
		"curl -fsS http://127.0.0.1:8000/health":                                        false,
	} {
		if got := s.Match(cmd); got != want {
			t.Errorf("%q: %v", cmd, got)
		}
	}
}

func TestServicesEdit(t *testing.T) {
	kv := mapKV{}
	s := &Services{KV: kv}
	s.Load()
	if err := s.Edit(`(^|[\s/])rails\s+server\b`, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit("", DefaultServices[3]); err != nil {
		t.Fatal(err)
	}
	if !s.Match("bin/rails server") || s.Match("npm run dev") {
		t.Fatal("edit not applied")
	}
	if s.Edit("(", "") == nil || s.Edit("", "nope") == nil {
		t.Fatal("a bad edit was taken")
	}
	t2 := &Services{KV: kv}
	t2.Load()
	if !t2.Match("bin/rails server") || t2.Match("npm run dev") {
		t.Fatal("not kept")
	}
	if err := t2.Edit(DefaultServices[3], ""); err != nil || !t2.Match("npm run dev") {
		t.Fatal("a removed built-in pattern was not put back")
	}
}

// BenchmarkServicesMatchLongCmdline is one tick's match of an agent's command line.
func BenchmarkServicesMatchLongCmdline(b *testing.B) {
	s := &Services{}
	cmd := "claude --output-format stream-json" + strings.Repeat(" --append text and more text", 2000)
	for b.Loop() {
		s.Match(cmd)
	}
}

// BenchmarkServicesMatchLongCmdlineUncached is the same match without the memo.
func BenchmarkServicesMatchLongCmdlineUncached(b *testing.B) {
	s := &Services{}
	cmd := "claude --output-format stream-json" + strings.Repeat(" --append text and more text", 2000)
	for b.Loop() {
		for _, re := range s.set().res {
			re.MatchString(cmd)
		}
	}
}

// V0.fyrd-idle-cpu: Match remembers its answers, and an edit starts over.
func TestServicesMatchMemoFollowsAnEdit(t *testing.T) {
	s := &Services{}
	cmd := "acme-serve --port 1"
	if s.Match(cmd) || s.Match(cmd) {
		t.Fatal("matched before the pattern is added")
	}
	if err := s.Edit(`acme-serve`, ""); err != nil {
		t.Fatal(err)
	}
	if !s.Match(cmd) || !s.Match(cmd) {
		t.Fatal("an added pattern is not matched: the memo outlived the edit")
	}
	set := s.set()
	for i := 0; i < matchMemoMax+10; i++ {
		set.match("acme " + strings.Repeat("x", i%7) + string(rune(i)))
	}
	if len(set.seen) > matchMemoMax {
		t.Fatalf("memo holds %d", len(set.seen))
	}
}
