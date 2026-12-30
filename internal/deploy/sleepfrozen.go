package deploy

// The sleep hold's leaves (V0.sleep-hold): fyrd keeps the cgroups it froze
// before the host slept in <Data>/sleep-frozen, one path a line, while it
// holds them. The launcher thaws them whenever fyrd exits, so work never
// stays frozen because fyrd crashed or was killed during the hold; a fyrd
// that stops cleanly, or the next one at its start, thaws them too.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// SleepFrozenFile is the file's name in the data folder.
const SleepFrozenFile = "sleep-frozen"

// cgroupRoot is where the launcher may thaw; tests point it elsewhere.
var cgroupRoot = "/sys/fs/cgroup"

// WriteSleepFrozen keeps dirs as the leaves the hold keeps frozen; none
// removes the file.
func WriteSleepFrozen(data string, dirs []string) {
	p := filepath.Join(data, SleepFrozenFile)
	if len(dirs) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Printf("sleep-hold: %v", err)
		}
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(dirs, "\n")+"\n"), 0o600); err != nil {
		log.Printf("sleep-hold: keep the frozen leaves for the launcher: %v", err)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		log.Printf("sleep-hold: %v", err)
	}
}

// ThawSleepFrozen thaws the leaves the file names and removes it. It writes
// only to a thread's job/ or undeclared/ under the cgroup root. It returns
// how many it thawed.
func ThawSleepFrozen(data string) int {
	p := filepath.Join(data, SleepFrozenFile)
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	n := 0
	for _, d := range strings.Split(string(b), "\n") {
		d = filepath.Clean(strings.TrimSpace(d))
		if d == "." || !strings.HasPrefix(d, cgroupRoot+string(filepath.Separator)) {
			continue
		}
		if base := filepath.Base(d); base != "job" && base != "undeclared" {
			continue
		}
		if err := os.WriteFile(filepath.Join(d, "cgroup.freeze"), []byte("0"), 0o644); err != nil {
			if !os.IsNotExist(err) {
				log.Printf("fyr: thaw %s that fyrd left frozen over a sleep: %v", d, err)
			}
			continue
		}
		n++
	}
	os.Remove(p)
	if n > 0 {
		log.Printf("fyr: thawed %d cgroups fyrd left frozen over a sleep", n)
	}
	return n
}
