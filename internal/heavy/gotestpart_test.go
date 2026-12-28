package heavy

import (
	"os"
	"path/filepath"
	"testing"
)

// V0.go-test-part: the tests of one folder are a class of their own, not the
// suite's, and never name a line that also runs larger work.
func TestGoTestOfOneFolderIsNotTheSuite(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("go-test:\n\tgo test ./...\nfmt:\n\tgofmt -l .\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := func(added []Pattern, learned ...Pattern) *Matcher {
		m, err := New(Defaults)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.SetAdded(added, learned...); err != nil {
			t.Fatal(err)
		}
		return m
	}
	goTest := Pattern{Name: "go test", Re: `(?:go test)` + wordEnd}
	for name, m := range map[string]*Matcher{
		"defaults":     fresh(nil),
		"learned hard": fresh([]Pattern{goTest}),
		"learned soft": fresh(nil, goTest, Pattern{Name: "tail", Re: `(?:tail)` + wordEnd}),
	} {
		for cmd, want := range map[string]string{
			"go test ./...":                                           "go test ./...",
			"go test -count=1 -race ./... | tail":                     "go test ./...",
			"go test ./internal/...":                                  "go test ./...",
			"go test ./cmd/... ./docs/...":                            "go test ./...",
			"go test ./docs/... ./...":                                "go test ./...",
			"go test -run TestX ./...":                                "go test ./...", // it still builds every package's tests
			"go test ./docs/...":                                      "go test",
			"go test ./internal/github/... ./internal/api/... | tail": "go test",
			"go test -v -run TestX ./internal/engine/... && go vet .": "go test",
			"nix develop -c bash -c 'go test ./docs/...'":             "go test",
			"go test ./docs/... && go test ./...":                     "go test ./...",
			"go test -v ./internal/a/b/c/... && make test":            "make test",
			"make test && go test -v ./internal/a/b/c/...":            "make test",
			"go test -v ./internal/a/b/c/... && make go-test":         "make go-test", // the target is read from the Makefile
			"go test ./docs/... && make fmt":                          "go test",
			"go test -v ./internal/a/b/c/... && npx playwright test":  "playwright test",
		} {
			if got, _ := m.MatchIn(dir, cmd); got != want {
				t.Errorf("%s: %q is %q, want %q", name, cmd, got, want)
			}
		}
	}
	// A run that names its packages is a part too, once the host learned it.
	for cmd, want := range map[string]string{
		"go test ./internal/heavy":                             "go test",
		"go test -run TestX ./internal/heavy && make go-test":  "make go-test",
		"go test -run TestX ./internal/heavy && npx tsc":       "tsc",
		"go test -run TestX ./internal/heavy && go test ./...": "go test ./...",
	} {
		if got, _ := fresh([]Pattern{goTest}).MatchIn(dir, cmd); got != want {
			t.Errorf("learned: %q is %q, want %q", cmd, got, want)
		}
	}
}
