package deploy

import (
	"os"
	"path/filepath"
	"testing"
)

// V0.sleep-hold: the launcher thaws the leaves fyrd kept, and nothing else.
func TestThawSleepFrozen(t *testing.T) {
	root := t.TempDir()
	was := cgroupRoot
	cgroupRoot = root
	t.Cleanup(func() { cgroupRoot = was })
	data := t.TempDir()
	job := filepath.Join(root, "fyr.slice", "fyr-agent-t_a.scope", "job")
	und := filepath.Join(root, "fyr.slice", "fyr-agent-t_b.scope", "undeclared")
	cli := filepath.Join(root, "fyr.slice", "fyr-agent-t_b.scope", "cli")
	outside := filepath.Join(t.TempDir(), "job")
	for _, d := range []string{job, und, cli, outside} {
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "cgroup.freeze"), []byte("1"), 0o644)
	}
	WriteSleepFrozen(data, []string{job, und, cli, outside, filepath.Join(root, "gone", "job")})
	if n := ThawSleepFrozen(data); n != 2 {
		t.Fatalf("thawed %d, want job/ and undeclared/ only", n)
	}
	for d, want := range map[string]string{job: "0", und: "0", cli: "1", outside: "1"} {
		b, _ := os.ReadFile(filepath.Join(d, "cgroup.freeze"))
		if string(b) != want {
			t.Errorf("%s: %q, want %q", d, b, want)
		}
	}
	if _, err := os.Stat(filepath.Join(data, SleepFrozenFile)); !os.IsNotExist(err) {
		t.Fatal("the file outlived the thaw")
	}
	if n := ThawSleepFrozen(data); n != 0 {
		t.Fatalf("a second thaw thawed %d", n)
	}
	WriteSleepFrozen(data, nil) // none: no file, no error
}
