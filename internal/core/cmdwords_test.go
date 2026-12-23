package core

import (
	"strings"
	"testing"
)

// V0.owner-words: a command without a description reads as what it does.
func TestCommandWords(t *testing.T) {
	for cmd, want := range map[string]string{
		"SP=/tmp/x/scratch; cd $SP && node replay.mjs --port 7801":  "Running replay.mjs",
		"cd /srv/acme && go test ./... 2>&1 | tail -20":             "Running tests",
		"nix develop --command make test":                           "Running tests",
		"timeout 600 npm run e2e -- --shard 1":                      "Running tests",
		"FOO=1 BAR='a b' make build":                                "Building",
		"cd web && npx tsc --noEmit":                                "Checking the code",
		"git add -A && git commit -qm \"fix; go test\" && git push": "Committing",
		"git -C /srv/acme push origin HEAD":                         "Pushing",
		"git log --oneline -5; git status":                          "Reading git history",
		"grep -rn 'go test' docs | head":                            "Searching files",
		"python3 - <<'E'\nimport os\nmake test\nE":                  "Running a script",
		"for i in 1 2 3; do curl -s http://h/x; sleep 5; done":      "Fetching a page",
		"echo done":                   "Running a command",
		"":                            "Running a command",
		"/usr/local/bin/deploy --all": "Running deploy",
		"# go test\nls -la":           "Searching files",
		"$RUNNER --x":                 "Running a command",
	} {
		if got := CommandWords(cmd); got != want {
			t.Errorf("CommandWords(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestCommandWordsNeverShowsShell(t *testing.T) {
	for _, cmd := range []string{"A=/x/y B=2", "$(which foo) --bar", "/a/b/c.sh x=1", "'unclosed quote", "a\\", "{ x; }", "<<E", "bash -c 'cd /x && y'"} {
		got := CommandWords(cmd)
		if got == "" || strings.ContainsAny(got, "/$=<>|&;\n") {
			t.Errorf("CommandWords(%q) = %q shows shell text", cmd, got)
		}
	}
}

func TestTaskWords(t *testing.T) {
	for _, c := range []struct{ typ, desc, want string }{
		{"local_bash", "Wait for the soak test", "Wait for the soak test"},
		{"local_bash", "Build & test (phone)", "Build & test (phone)"},
		{"local_bash", "cd /srv/acme && make test", "Running tests"},
		{"local_bash", "/tmp/x/sample.sh /tmp/x", "Running sample.sh"},
		{"local_agent", "Review a=b | c", "Review a=b | c"},
		{"local_bash", "", "a background task"},
	} {
		if got := TaskWords(Task{Type: c.typ, Description: c.desc}); got != c.want {
			t.Errorf("TaskWords(%q) = %q, want %q", c.desc, got, c.want)
		}
	}
}
