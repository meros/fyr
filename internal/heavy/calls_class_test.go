package heavy

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// V0.late-admission: the class of flagged work comes from the agent's command
// behind it as the gate matches it (a script that runs heavy work included),
// else from the process command, else from what Suggest would learn.
func TestCallsClassOfFlaggedWork(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"smoke":"playwright test smoke/"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := Default()
	c := &Calls{}
	t0 := time.Now()
	c.Note("a", "yarn smoke", t0)
	if class, text := c.Class(m, "a", dir, t0.Add(20*time.Second), "node .yarn/releases/yarn.cjs run smoke"); class != "yarn smoke" || text == "" {
		t.Fatalf("script: %q %q", class, text)
	}
	// No command of the agent: the process command as the patterns match it.
	if class, _ := c.Class(m, "b", dir, t0, "go test ./..."); class == "" {
		t.Fatal("process command not matched")
	}
	// Neither matches: the class Suggest would learn, unescaped.
	c.Note("d", "./bin/simulate.sh week", t0)
	if class, text := c.Class(m, "d", dir, t0.Add(10*time.Second), ""); class != "./bin/simulate.sh week" || text != class {
		t.Fatalf("suggest: %q %q", class, text)
	}
	if class, _ := c.Class(m, "e", dir, t0, ""); class != "" {
		t.Fatalf("nothing known: %q", class)
	}
}
