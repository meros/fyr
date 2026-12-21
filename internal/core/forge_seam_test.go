package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Decision 0053: core speaks of work and its delivery; the forge (GitHub's
// pull requests, checks, merges) is an adapter. Its rules live in the forge
// files, and the rest of core reaches it only through the Adapter and the
// accessors those files export (forge.go). This test keeps it so: outside
// the forge files no core code reads a change's PR, names the PR type, its
// states or its checks, or calls the forge's PR predicates.

// isForgeFile reports a file of the forge adapter.
func isForgeFile(name string) bool { return strings.HasPrefix(name, "forge") }

// seamExempt are the files the test does not read, each with its reason.
var seamExempt = map[string]string{
	"migrate.go": "frozen load passes (TestLoadPassesFrozen): a store at version 1 never runs them again",
}

// forgeNames are the identifiers only the forge files may use: the PR
// record, its states and its checks.
var forgeNames = map[string]bool{
	"PR": true, "PRState": true, "PROpen": true, "PRMerged": true, "PRClosed": true, "PRMissing": true,
	"Checks": true, "ChecksPass": true, "ChecksFail": true, "ChecksPending": true,
}

// forgeSelectors are the fields and methods only the forge files may read:
// a change's PR and the predicates on it.
var forgeSelectors = map[string]bool{
	"PR": true, "OpenPR": true, "PRWaitsOnCI": true, "CIRunning": true, "MainPR": true,
}

func TestForgeStaysBehindItsSeam(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || isForgeFile(f) || seamExempt[f] != "" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		// A struct field whose type is the forge's record is data a change
		// carries; reading it is what the test forbids.
		fieldTypes := map[*ast.Ident]bool{}
		sels := map[*ast.Ident]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				sels[s.Sel] = true
			}
			if st, ok := n.(*ast.StructType); ok {
				for _, fl := range st.Fields.List {
					for _, n := range fl.Names {
						fieldTypes[n] = true
					}
					ast.Inspect(fl.Type, func(m ast.Node) bool {
						if id, ok := m.(*ast.Ident); ok {
							fieldTypes[id] = true
						}
						return true
					})
				}
			}
			return true
		})
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if forgeSelectors[x.Sel.Name] {
					bad = append(bad, fset.Position(x.Sel.Pos()).String()+": ."+x.Sel.Name)
				}
			case *ast.Ident:
				if forgeNames[x.Name] && !fieldTypes[x] && !sels[x] {
					bad = append(bad, fset.Position(x.Pos()).String()+": "+x.Name)
				}
			}
			return true
		})
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("%d reads of the forge outside its files; read it through the Adapter or an accessor in forge.go (decision 0053):\n%s",
			len(bad), strings.Join(bad, "\n"))
	}
}
