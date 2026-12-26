// Package fakebin writes the executables tests run as stand-ins for real
// programs. It is test support: no shipped binary imports it.
package fakebin

import (
	"os/exec"
	"strings"
	"testing"
)

// Write writes an executable script at p that the test, or what it tests,
// then runs. os.WriteFile would hold a write fd on p in this process; a
// parallel test that forks then inherits it until its child execs, and
// running p in that window fails with "text file busy" (golang/go#22315).
// A short-lived sh writes the file instead, so this process never opens p
// for writing and no fork can carry such an fd (V0.fakebin).
//
// Call it before a t.Setenv of PATH: sh finds cat and chmod there.
func Write(t testing.TB, p, script string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `cat >"$1" && chmod 755 "$1"`, "sh", p)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write %s: %v: %s", p, err, out)
	}
}
