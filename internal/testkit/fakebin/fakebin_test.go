package fakebin

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// neverRun marks, on its line, an os.WriteFile of an executable that nothing
// runs: a release asset, a script that is only read or committed.
const neverRun = "// never run"

// racyWrites are the lines of a Go file where os.WriteFile writes a file with
// an exec bit in its literal mode and the line does not say neverRun.
func racyWrites(fset *token.FileSet, name string, src any) ([]int, error) {
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	marked := map[int]bool{}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, neverRun) {
				marked[fset.Position(c.Pos()).Line] = true
			}
		}
	}
	var lines []int
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 3 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "WriteFile" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "os" {
			return true
		}
		lit, ok := call.Args[2].(*ast.BasicLit)
		if !ok {
			return true
		}
		mode, err := strconv.ParseUint(lit.Value, 0, 32)
		if line := fset.Position(call.End()).Line; err == nil && mode&0o111 != 0 && !marked[line] {
			lines = append(lines, line)
		}
		return true
	})
	return lines, nil
}

// V0.exec-write-guard: a test that runs an executable it wrote writes it with
// Write.
func TestExecutablesAreWrittenWithoutTheRace(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	fset, seen := token.NewFileSet(), 0
	for _, dir := range []string{"cmd", "internal", "scripts"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, "_test.go") {
				return err
			}
			seen++
			lines, err := racyWrites(fset, p, nil)
			for _, l := range lines {
				t.Errorf("%s:%d: os.WriteFile of an executable: running it can fail with \"text file busy\"; use fakebin.Write, or end the line with %q when nothing runs it", p, l, neverRun)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 100 {
		t.Fatalf("read %d test files: the walk misses the repository", seen)
	}
}

func TestRacyWrites(t *testing.T) {
	t.Parallel()
	src := `package p
import "os"
func f() {
	os.WriteFile("a", nil, 0o755)
	os.WriteFile("b", nil, 0644)
	os.WriteFile("c", nil, 0o700) // never run
	if err := os.WriteFile("d", nil, 0755); err != nil { // reason
	}
}`
	lines, err := racyWrites(token.NewFileSet(), "p.go", src)
	if err != nil || len(lines) != 2 || lines[0] != 4 || lines[1] != 7 {
		t.Fatalf("lines %v, %v; want 4 and 7", lines, err)
	}
}
