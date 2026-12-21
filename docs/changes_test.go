// Package docs holds no code, only the checks on the change log.
package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// closedRows is how many rows the table in SPEC 0.5 has for good.
const closedRows = 213

var changeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SPEC V0.one-file-per-change: a row at the end of the table is what made every PR conflict.
func TestChangeTableIsClosed(t *testing.T) {
	spec, err := os.ReadFile("SPEC.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, line := range strings.Split(string(spec), "\n") {
		if strings.HasPrefix(line, "| V0.") {
			rows++
		}
	}
	if rows != closedRows {
		t.Fatalf("SPEC 0.5 has %d V0 rows, want %d: the table is closed. Move the new row to docs/changes/<name>.md, with the first line `# V0.<name>: ...` (docs/changes/README.md)", rows, closedRows)
	}
}

// SPEC V0.one-file-per-change: the file's name is the entry's ID.
func TestChangeEntriesNameTheirFile(t *testing.T) {
	files, err := filepath.Glob("changes/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		if name == "README" {
			continue
		}
		if !changeName.MatchString(name) {
			t.Errorf("%s: a name is lowercase letters, digits and single dashes", path)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if want := "# V0." + name + ": "; !strings.HasPrefix(string(body), want) {
			t.Errorf("%s: the first line must start with %q", path, want)
		}
	}
}

// grandfathered is how many notes changes/uncited.txt may list. The list only
// shrinks (V0.cited-or-marked): lower this when you fold a note back.
const grandfathered = 538

// noRuleChange is the line a note carries when it changes no rule of the spec.
var noRuleChange = regexp.MustCompile(`(?i)\bno rule changes?\b`)

// SPEC V0.cited-or-marked: a change note that alters a rule is cited in the
// SPEC section that states the rule now; a note that alters none says
// "No rule change." Notes from before the check are listed in uncited.txt.
func TestChangeNotesAreCitedOrMarked(t *testing.T) {
	spec, err := os.ReadFile("SPEC.md")
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile("changes/uncited.txt")
	if err != nil {
		t.Fatal(err)
	}
	old := map[string]bool{}
	for _, line := range strings.Split(string(list), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			old[line] = true
		}
	}
	if len(old) > grandfathered {
		t.Errorf("changes/uncited.txt lists %d notes, at most %d: the list only shrinks. Cite a new note in the SPEC section it changes, or write \"No rule change.\" in it", len(old), grandfathered)
	}
	files, err := filepath.Glob("changes/*.md")
	if err != nil {
		t.Fatal(err)
	}
	exists := map[string]bool{}
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		if name == "README" {
			continue
		}
		exists[name] = true
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cited := regexp.MustCompile(`V0\.` + regexp.QuoteMeta(name) + `([^a-z0-9-]|-[^a-z0-9]|$)`).Match(spec)
		marked := noRuleChange.Match(body)
		switch {
		case old[name] && (cited || marked):
			t.Errorf("%s is cited in SPEC.md or says it changes no rule: take it off changes/uncited.txt and lower grandfathered", path)
		case !old[name] && !cited && !marked:
			t.Errorf("%s: cite V0.%s in the SPEC section whose rule it changes (docs/changes/README.md), or write \"No rule change.\" in it when it changes none", path, name)
		}
	}
	for name := range old {
		if !exists[name] {
			t.Errorf("changes/uncited.txt lists %s, which has no note", name)
		}
	}
}
