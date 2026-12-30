package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/release"
)

// V0.nixos-update-channel: nix/module.nix refuses a bad updateChannel or
// updateKey when the system is evaluated, with patterns of its own. Each must
// take exactly what fyrd takes without a problem.
func TestNixModuleUpdatePatterns(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../nix/module.nix")
	if err != nil {
		t.Fatal(err)
	}
	key := release.PublicKey
	for field, values := range map[string][]string{
		"updateChannel": {
			"main", "stable", "v1.2.3", "v0.0.0", "v10.20.30", "v1.0.0-rc.1", "v1.0.0-rc1", "v1.0.0-a-b.0", "v1.2.999999999",
			"beta", "Main", "mainstable", "1.2.3", "v", "v1.2", "v1.2.3.4", "v01.2.3", "v1.2.03", "v1.2.1234567890", "v1.2.3-",
			"v1.2.3-rc..1", "v1.2.3-rc_1", "v1.2.3+build", "v1x2x3", "build-0123456789ab", "deployable",
		},
		"updateKey": {
			key, strings.Repeat("A", 43) + "=",
			"not-a-key", key[:43], key + key, "=" + key[:43], strings.Repeat("A", 42) + "==", strings.Repeat("A", 44), strings.Repeat("-", 43) + "=",
		},
	} {
		m := regexp.MustCompile(`(?m)^  ` + field + `Pattern = "([^"\\]+)";$`).FindSubmatch(b)
		if m == nil {
			t.Fatalf("nix/module.nix has no plain %sPattern line", field)
		}
		pattern := regexp.MustCompilePOSIX(`^(` + string(m[1]) + `)$`) // Nix matches POSIX expressions, whole
		took := 0
		for _, v := range values {
			// Through JSON, as the module writes it: the key's name counts too.
			raw, _ := json.Marshal(map[string]string{field: v})
			var c config
			if err := json.Unmarshal(raw, &c); err != nil {
				t.Fatal(err)
			}
			fyrd := len(c.validate()) == 0
			if fyrd {
				took++
			}
			if nix := pattern.MatchString(v); nix != fyrd {
				t.Errorf("%s %q: the module takes it: %v, fyrd: %v", field, v, nix, fyrd)
			}
		}
		if took == 0 || took == len(values) {
			t.Errorf("%s: fyrd took %d of %d values", field, took, len(values))
		}
	}
}
