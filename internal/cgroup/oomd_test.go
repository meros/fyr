// V0.oomd-guard (decision 0036 slice 0): fyrd marks server/ for oomd to skip, reads oomd's limit on its unit, shows
// the unit's own stall in /api/load and logs when the stall comes near the limit.
package cgroup

import (
	"strings"
	"testing"
)

// V0.oomd-limit-parse: systemd 262 prints the limit as its raw fixed-point value (2^32 = 100 %). The first input is
// verbatim `systemctl show --value -p ManagedOOMMemoryPressure -p ManagedOOMMemoryPressureLimit fyr-agents.slice` on
// the host (85 %), the second that of fyr.service there.
func TestOomdLimitParsesSystemctl(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]float64{
		"kill\n3650722201\n": 85,
		"auto\n0\n":          0,
		"kill\n4294967296\n": 100,
		"kill\n2147483648\n": 50,
		"kill\n70%\n":        70, // older systemd: a percentage
		"kill\n70.00%\n":     70,
		"auto\n70%\n":        0, // no pressure rule
		"kill\n0\n":          0, // oomd's DefaultMemoryPressureLimit: unknown here
		"kill\nfoo\n":        0,
		"":                   0,
	} {
		if got := parseOomdLimit(in); got != want {
			t.Errorf("parseOomdLimit(%q) = %v, want %v", in, got, want)
		}
	}
}

func countNear(lines []string) int {
	n := 0
	for _, s := range lines {
		if strings.Contains(s, "near oomd's limit") {
			n++
		}
	}
	return n
}
