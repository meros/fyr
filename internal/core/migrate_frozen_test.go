package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"go/parser"
	"go/printer"
	"go/token"
	"testing"
)

// loadPassesHash is the sha256 of migrate.go's code, comments left out.
const loadPassesHash = "05b991c86c356ce86a7077eb542befff9f8479ef37c2e71ee89868d1b3acfa54"

// V0.train-home-store: Migrate and MigrateRecord are store migration 1, which
// a store runs once (V0.versioned-store); a pass added to them never runs on
// a store that is already at version 1 or later, as V0.train-home's did not.
// The test pins migrate.go's code so such a change fails here.
func TestLoadPassesFrozen(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "migrate.go", nil, 0) // mode 0 drops comments
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, f); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b.Bytes())
	if got := hex.EncodeToString(sum[:]); got != loadPassesHash {
		t.Fatalf("the code of core/migrate.go changed (hash %s).\n"+
			"Migrate and MigrateRecord are store migration 1: a store at version 1 or later never runs them again, "+
			"so a repair added there is dead on every existing store. Put a new repair in its own exported pass and "+
			"run it from a new migration at the end of internal/store/migrate.go's migrations (see dropEndedTrain), with a store "+
			"test that opens a store at the version before it.\n"+
			"Only when the change is a refactor that repairs nothing new, set loadPassesHash to the hash above.", got)
	}
}
