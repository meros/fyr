// V0.undeclared-hard-learn: a learned class ran anyway when the host had no
// room, so `yarn smoke` grew to 9.9 GB of a 12 GB budget in a thread's
// undeclared cgroup. Work that grows past HardMemory unadmitted makes its
// class hard: its next run waits for admission.
package heavy

import (
	"testing"
)

// V0.heavy-detection: `yarn smoke` is a default now; a repo tool stands in for it.
const smoke = "tools/qa smoke > /tmp/s/smoke.log 2>&1; echo exit=$?; tail -15 /tmp/s/smoke.log"

func TestHardLearnALearnedClassThatGrewBigWaits(t *testing.T) {
	b, m, kv := newBook(t)
	for range LearnAfter {
		b.Saw(Seen{Thread: "t_a", Command: smoke, At: t0, Memory: 1 << 30})
	}
	c := m.Class("cd web && TZ=UTC tools/qa smoke 2>&1 | tail")
	if c != "tools/qa smoke" || !m.Soft(c) {
		t.Fatalf("class %q soft %v", c, m.Soft(c))
	}
	// A run under HardMemory leaves it soft.
	b.Saw(Seen{Thread: "t_a", Command: smoke, At: t0, Memory: HardMemory - 1})
	if !m.Soft(c) {
		t.Fatal("hard under the threshold")
	}
	if !b.Saw(Seen{Thread: "t_b", Command: smoke, At: t0, Memory: 9_900_000_000}) {
		t.Fatal("not reported as matched")
	}
	if m.Soft(c) {
		t.Fatal("still soft after a 9.9 GB run")
	}
	if a := b.Added(); len(a) != 1 || !a[0].Hard || !a[0].Learned {
		t.Fatalf("%+v", a)
	}
	m2 := Default()
	(&Book{KV: kv, Matcher: m2}).Load()
	if c := m2.Class(smoke); c == "" || m2.Soft(c) {
		t.Fatalf("lost across a restart: %q soft %v", c, m2.Soft(c))
	}
}

func TestHardLearnOneBigEpisodeTeachesAtOnce(t *testing.T) {
	b, m, _ := newBook(t)
	b.Saw(Seen{Thread: "t_a", Command: "cd pkg && yarn run lint:types > /tmp/l.log 2>&1; echo $?", At: t0, Memory: 3 << 30})
	c := m.Class("yarn run lint:types")
	if c == "" || m.Soft(c) {
		t.Fatalf("class %q soft %v", c, m.Soft(c))
	}
	if len(b.Suggestions()) != 0 {
		t.Fatal("still a suggestion")
	}
	// A small episode still waits for LearnAfter.
	b.Saw(Seen{Thread: "t_a", Command: "tools/gen.sh all", At: t0, Memory: 1 << 30})
	if m.Class("tools/gen.sh all") != "" {
		t.Fatal("learned after one small episode")
	}
}

func TestHardLearnABuiltInClassIsNotTouched(t *testing.T) {
	b, m, _ := newBook(t)
	b.Saw(Seen{Thread: "t_a", Command: "make test", At: t0, Memory: 5 << 30})
	if len(b.Added()) != 0 || m.Soft("make test") {
		t.Fatalf("%+v", b.Added())
	}
}

func TestHardLearnRemovedIsNotLearnedAgain(t *testing.T) {
	b, m, _ := newBook(t)
	b.Saw(Seen{Thread: "t_a", Command: "tools/big run", At: t0, Memory: 4 << 30})
	if !b.Remove(`tools/big run`) {
		t.Fatal("not added")
	}
	b.Saw(Seen{Thread: "t_a", Command: "tools/big run", At: t0, Memory: 4 << 30})
	if m.Class("tools/big run") != "" {
		t.Fatal("learned again")
	}
}

// The junk this host had learned is trivial, and dropped at load.
func TestHardLearnJunkPatternsAreTrivial(t *testing.T) {
	for _, p := range []string{`find /`, `nix develop`, `nix-shell '`, `Tests "`, `TOTAL"`, `2>&1`, `xargs -0`} {
		if !Trivial(p) {
			t.Errorf("%q is not trivial", p)
		}
	}
	for _, p := range []string{`yarn smoke`, `tools/fw\.sh bench`, `nix build`, `scripts/ci-local\.sh`} {
		if Trivial(p) {
			t.Errorf("%q is trivial", p)
		}
	}
	kv := mapKV{addedKey: `[{"pattern":"find /","name":"find /","learned":true},{"pattern":"nix develop","name":"nix develop","learned":true},{"pattern":"yarn smoke","name":"yarn smoke","learned":true}]`}
	m := Default()
	b := &Book{KV: kv, Matcher: m}
	b.Load()
	if a := b.Added(); len(a) != 1 || a[0].Pattern != "yarn smoke" {
		t.Fatalf("%+v", a)
	}
	if m.Class("find / -name x 2>/dev/null") != "" || m.Class("nix develop --command go vet ./x") != "" {
		t.Fatal("a junk class still matches")
	}
}

// Compound lines: the command behind a redirect, after cd &&, inside nix
// develop --command, and no split at a `|` or `;` in double quotes.
func TestHardLearnCompoundLines(t *testing.T) {
	m := Default()
	for cmd, want := range map[string]string{
		"cd web && yarn test:unit > /tmp/u.log 2>&1; echo exit=$?; tail /tmp/u.log": "yarn test:unit",
		"nix develop --command make test":                                           "make test",
		"nix develop .#ci --command go test ./...":                                  "go test ./...",
		`bash -c "cd web && yarn test"`:                                             "yarn test",
		`echo "done; make test"`:                                                    "",
		`node run.mjs 2>&1 | grep -E "KEPT|make test|LOST"`:                         "",
		`echo "$(make test | tail -1)"`:                                             "make test",
	} {
		if got := m.Class(cmd); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
	if p, _ := Suggest(`timeout 900 node x.mjs 2>&1 | grep -E "KEPT|LOST|loaded" | tail -12`); p != `node x\.mjs` {
		t.Errorf("suggest %q", p)
	}
	if p, _ := Suggest("nix develop --command tools/fw.sh bench"); p != `tools/fw\.sh bench` {
		t.Errorf("suggest %q", p)
	}
}
