// V0.heavy-detection: heavy work the gate's patterns missed. In a week of one
// host's log the guard froze work nobody admitted 296 times against 32
// admitted jobs. These are the shapes of the commands behind those freezes,
// anonymised: a repo's gate scripts, a type check run by path or through a
// variable, a test of one workspace, a task runner, a CI script.
package heavy

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHeavyDetectionReplayOfMissedCommands(t *testing.T) {
	m := Default()
	for cmd, want := range map[string]string{
		"cd /x/wt && git log --oneline -1 && yarn smoke > /tmp/s/smoke.log 2>&1; echo exit $?; tail -15 /tmp/s/smoke.log":                                                     "yarn smoke",
		"yarn smoke --db > /tmp/s/smoke.log 2>&1; echo smoke=$?":                                                                                                              "yarn smoke",
		`yarn check > /tmp/s/check4.log 2>&1; echo "exit $?"; grep -E "FAIL|PASS" /tmp/s/check4.log | tail -6`:                                                                "yarn check",
		"S=/tmp/s; yarn fix > $S/fix.log 2>&1; echo fix=$?; tail -3 $S/fix.log; git status --short":                                                                           "yarn fix",
		"(yarn fix > /tmp/s/fix.log 2>&1; echo fix exit $?); tail -5 /tmp/s/fix.log":                                                                                          "yarn fix",
		"timeout 900 yarn lint > /tmp/s/lint.log 2>&1; echo exit=$?":                                                                                                          "yarn lint",
		"T=../../node_modules/@typescript/ts-linux-x64/lib/tsc; O=../../node_modules/.bin/oxlint; $T --noEmit --incremental false --checkers 1 2>&1 | sort -u > /tmp/s/a.txt": "tsc",
		"R=$PWD; TSC=$R/node_modules/.bin/tsc; for p in backend web; do (cd packages/$p && $TSC -p . --noEmit); done":                                                         "tsc",
		"node_modules/.bin/tsc --noEmit -p packages/web":                                                                                                                      "tsc",
		"yarn workspace @acme/backend test src/a/b.test.ts src/c.test.ts":                                                                                                     "yarn workspace @acme/backend test",
		"date; yarn workspace @acme/backend test > /tmp/s/full.log 2>&1; echo exit $?":                                                                                        "yarn workspace @acme/backend test",
		"yarn turbo run build --concurrency=4 --filter=@acme/web > /tmp/s/b.log 2>&1":                                                                                         "turbo build",
		"scripts/ci-local.sh 2>&1 | tail -4":                                                                                                                                  "scripts/ci-local.sh",
		"cd /x/wt && uptime; nice -n 19 ionice -c3 scripts/ci-local.sh > /tmp/s/gate.log 2>&1":                                                                                "scripts/ci-local.sh",
		"nix develop --command go test ./internal/... 2>&1 | grep -v '^ok'":                                                                                                   "go test ./...",
		"timeout 1200 nix develop --command make test > /tmp/s/test.log 2>&1; echo exit=$?":                                                                                   "make test",
		"cd web && npx vitest run --reporter=dot > /tmp/v.log":                                                                                                                "vitest",
		"for p in a b; do yarn workspace @acme/$p typecheck; done":                                                                                                            "yarn workspace @acme/$p typecheck",
		"cargo build --release": "cargo build",
	} {
		if got := m.Class(cmd); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
}

// A quick check, a message, a title or a search names no heavy work.
func TestHeavyDetectionQuickAndQuotedAreNot(t *testing.T) {
	m := Default()
	for _, cmd := range []string{
		`git commit -m "yarn check passes" && git push`,
		`git commit -qm 'run yarn smoke and tsc --noEmit'`,
		`gh pr create --title "yarn fix: format" --body x`,
		`echo "yarn smoke failed"`,
		"grep -n tsc package.json",
		"which tsc",
		"tsc src/one.ts",
		"npx vitest run src/a.test.ts",
		"yarn install --immutable",
		"yarn add -D typescript",
		"npm run build",
		"npm test",
		"yarn dev",
		"sed -i 's/yarn check/yarn smoke/' README.md",
		"cat scripts/ci-local.sh",
		"T=x; echo $T",
	} {
		if got := m.Class(cmd); got != "" {
			t.Errorf("%q: got %q, want none", cmd, got)
		}
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A yarn, npm or make call is heavy when its script or recipe runs heavy work,
// read where the command runs; a workspace's package is found by its name.
func TestHeavyDetectionLooksInsideScripts(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "package.json"), `{"name":"acme","workspaces":["packages/*"],"scripts":{
		"verify":"yarn workspaces foreach -A run typecheck",
		"gate":"yarn build && yarn style",
		"style":"prettier --write . && eslint --fix .",
		"build":"node build.mjs",
		"dev":"vite",
		"docs":"node docs.mjs"}}`)
	write(t, filepath.Join(root, "packages/backend/package.json"), `{"name":"@acme/backend","scripts":{
		"test":"vitest run","start":"node dist/index.js","types":"tsc -p . --noEmit"}}`)
	write(t, filepath.Join(root, "Makefile"), "OUT ?= out\n\nverify: deps\n\t@$(MAKE) -j2 vet unit\n\ndeps:\n\tnpm ci\n\nvet:\n\tgo vet ./...\n\nunit:\n\tcd packages/backend && npm test\n\nbuild:\n\tgo build -o $(OUT) ./...\n\nall: build\n")
	m := Default()
	for _, c := range []struct{ dir, cmd, class string }{
		{root, "yarn verify", "yarn verify"},
		{root, "yarn run gate > /tmp/g.log 2>&1", "yarn gate"},
		{root, "yarn build", ""},
		{root, "yarn dev", ""},
		{root, "cd packages/backend && npm test 2>&1 | tail", "npm test"},
		{root, "cd packages/backend && yarn start", ""},
		{filepath.Join(root, "packages/backend"), "npm run types", "npm run types"},
		{filepath.Join(root, "packages/backend"), "yarn tsc -p .", "tsc"},
		{root, "yarn workspace @acme/backend types", "yarn workspace @acme/backend types"},
		{root, "yarn workspace @acme/backend start", ""},
		{root, "make verify 2>&1 | tail -3", "make verify"},
		{filepath.Join(root, "packages"), "make -C .. verify", "make verify"},
		{root, "make build", ""},
		{root, "make all", ""},
		{"", "yarn verify", ""},
		{root, `git commit -m "yarn verify"`, ""},
	} {
		if got, _ := m.MatchIn(c.dir, c.cmd); got != c.class {
			t.Errorf("%q in %q: got %q, want %q", c.cmd, c.dir, got, c.class)
		}
	}
	// A changed file is read again.
	write(t, filepath.Join(root, "package.json"), `{"name":"acme","scripts":{"dev":"vitest"}}`)
	later := time.Now().Add(time.Minute)
	os.Chtimes(filepath.Join(root, "package.json"), later, later)
	if got, _ := m.MatchIn(root, "yarn dev"); got != "yarn dev" {
		t.Errorf("after the edit: %q", got)
	}
	if got, _ := m.MatchIn(root, "yarn verify"); got != "" {
		t.Errorf("a removed script: %q", got)
	}
}

// The shell's folder follows the thread's cd's, between calls too.
func TestHeavyDetectionCallsFollowCd(t *testing.T) {
	var c Calls
	if d := c.Dir("t_a", "/r"); d != "/r" {
		t.Fatal(d)
	}
	c.Moved("t_a", "/r", "cd web && npm test")
	if d := c.Dir("t_a", "/r"); d != "/r/web" {
		t.Fatal(d)
	}
	c.Moved("t_a", "/r/web", "cd ../packages/x; ls")
	if d := c.Dir("t_a", "/r"); d != "/r/packages/x" {
		t.Fatal(d)
	}
	c.Moved("t_a", "/r/packages/x", "cd $W")
	if d := c.Dir("t_a", "/r"); d != "" {
		t.Fatalf("unknown folder: %q", d)
	}
	c.Moved("t_a", "", "cd /abs/y")
	if d := c.Dir("t_a", "/r"); d != "/abs/y" {
		t.Fatal(d)
	}
}

// One episode that crossed the memory threshold or was frozen teaches its
// command; one that only used CPU still waits for LearnAfter; the owner's
// Remove is final.
func TestHeavyDetectionLearnsOnTheFirstEpisodeOverMemory(t *testing.T) {
	b, m, _ := newBook(t)
	b.Saw(Seen{Thread: "t_a", Command: "S=/tmp/s; python3 $S/measure.py --all > $S/m.log", At: t0, Memory: 1 << 30, Over: true})
	c := m.Class("python3 $S/measure.py")
	if c == "" || !m.Soft(c) {
		t.Fatalf("class %q soft %v", c, m.Soft(c))
	}
	b.Saw(Seen{Thread: "t_a", Command: "tools/spin run", At: t0, Memory: 1 << 20})
	if m.Class("tools/spin run") != "" {
		t.Fatal("a CPU-only episode taught at once")
	}
	if !b.Remove(`tools/gen\.sh all`) {
		b.Saw(Seen{Thread: "t_a", Command: "tools/gen.sh all", At: t0, Over: true})
		if !b.Remove(`tools/gen\.sh all`) {
			t.Fatal("not learned")
		}
	}
	b.Saw(Seen{Thread: "t_a", Command: "tools/gen.sh all", At: t0, Over: true})
	if m.Class("tools/gen.sh all") != "" {
		t.Fatal("learned again after the owner removed it")
	}
	// A variable as the program teaches nothing: its value changes per line.
	if p, _ := Suggest("T=x/tsc; $T --noEmit"); p != "" {
		t.Fatalf("suggest %q", p)
	}
}

// A learned `kill` held `grep -n "gate-hold\|killed-job-wake" docs/SPEC.md` at
// the gate: the escaped `|` in double quotes split the line, and the learned
// pattern matched the start of a word. Each of the three holes is closed.
func TestHeavyDetectionALearnedWordIsNotAPrefixOrAQuotedWord(t *testing.T) {
	if !Trivial("kill") || !Trivial(`kill 1234`) || !Trivial("pkill -f x") {
		t.Fatal("kill is not trivial")
	}
	b, m, _ := newBook(t)
	b.Saw(Seen{Thread: "t_a", Command: "tools/gen all", At: t0, Over: true})
	for cmd, want := range map[string]bool{
		"tools/gen all":                             true,
		"tools/gen all --fast":                      true,
		"tools/gen all>log":                         true,
		"tools/gen allx":                            false,
		`grep -n "a\|tools/gen all\|b" x.md | head`: false,
	} {
		if got := m.Class(cmd) != ""; got != want {
			t.Errorf("%q: %v, want %v", cmd, got, want)
		}
	}
	// A pattern the owner added keeps its meaning: no word end is added.
	b2 := &Book{KV: mapKV{addedKey: `[{"pattern":"mine","kind":"test","name":"mine"}]`}, Matcher: Default()}
	b2.Load()
	if b2.Matcher.Class("minefield") == "" {
		t.Fatal("an added pattern changed")
	}
}
