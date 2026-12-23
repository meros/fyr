package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/engine/rootrun"
)

// V0.engine-state-extract: ceilings on Engine's direct struct fields and
// declared methods. Lower these whenever another component is extracted; do
// not raise them to accommodate a new subsystem — extract a self-contained
// component or subpackage (like Guard, MergeTrain, or internal/engine/rootrun)
// instead.
const (
	maxEngineFields  = 94
	maxEngineMethods = 321
)

func TestEngineFieldAndMethodCeilings(t *testing.T) {
	t.Parallel()
	fields := reflect.TypeFor[Engine]().NumField()
	if fields > maxEngineFields {
		t.Errorf("Engine has %d fields (ceiling %d): extract a self-contained component or subpackage (like Guard, MergeTrain, or internal/engine/rootrun) rather than growing Engine", fields, maxEngineFields)
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	methods := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
				continue
			}
			recv := fn.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if id, ok := recv.(*ast.Ident); ok && id.Name == "Engine" {
				methods++
			}
		}
	}
	if methods > maxEngineMethods {
		t.Errorf("Engine has %d declared methods (ceiling %d): extract a self-contained component or subpackage (like Guard, MergeTrain, or internal/engine/rootrun) rather than growing Engine", methods, maxEngineMethods)
	}
}

// V0.engine-state-extract: Engine embeds *MergeTrain and *rootrun.Root so
// wiring and callers set e.TrainGate / e.RootSocket and call e.TrainLoop /
// e.RootBegin directly. A field on Engine with the same name would shadow
// the embedded component's field silently.
func TestEmbeddedComponentFieldsAreNotShadowed(t *testing.T) {
	t.Parallel()
	et := reflect.TypeFor[Engine]()
	check := func(embedName string, ct reflect.Type, exportedOnly bool) {
		ef, ok := et.FieldByName(embedName)
		if !ok || !ef.Anonymous {
			t.Fatalf("Engine does not embed *%s", embedName)
		}
		for i := range ct.NumField() {
			f := ct.Field(i)
			if exportedOnly && !f.IsExported() {
				continue
			}
			got, ok := et.FieldByName(f.Name)
			if !ok || got.Index[0] != ef.Index[0] {
				t.Errorf("Engine.%s is not %s.%s: Engine or another embedded component has a field of that name", f.Name, embedName, f.Name)
			}
		}
	}
	check("MergeTrain", reflect.TypeFor[MergeTrain](), false)
	check("Root", reflect.TypeFor[rootrun.Root](), true)
}
