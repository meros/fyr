package engine

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Decision 0053: the engine reaches the forge (GitHub) and git only through
// their adapter files and the wiring in deps.go. A file that needs GitHub's
// or git's packages is a forge_*.go or a git_*.go file.
func TestAdaptersStayBehindTheirSeams(t *testing.T) {
	t.Parallel()
	allowed := map[string]func(string) bool{
		"github.com/meros/fyr/internal/github":     forgeFile,
		"github.com/meros/fyr/internal/ghclient":   forgeFile,
		"github.com/meros/fyr/internal/mergetrain": forgeFile,
		"github.com/meros/fyr/internal/gitwt":      func(f string) bool { return strings.HasPrefix(f, "git_") || f == "deps.go" },
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range file.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if ok, ruled := allowed[p]; ruled && !ok(f) {
				t.Errorf("%s imports %s: move that code to its adapter's files (forge_*.go, git_*.go) or reach it through deps.go", f, p)
			}
		}
	}
}

// forgeFile reports a file of the forge adapter, or the wiring.
func forgeFile(f string) bool { return strings.HasPrefix(f, "forge_") || f == "deps.go" }
