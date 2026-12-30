package machine

import (
	"os"
	"path/filepath"
	"testing"
)

// V0.calm-line: a machine is on battery only when it has a battery and no
// charger gives power.
func TestLinuxPlugged(t *testing.T) {
	bat := map[string]string{"type": "Battery", "status": "Discharging"}
	mains := func(on string) map[string]string { return map[string]string{"type": "Mains", "online": on} }
	for name, c := range map[string]struct {
		supplies map[string]map[string]string
		want     bool
	}{
		"no supplies":          {nil, true},
		"charger off":          {map[string]map[string]string{"BAT0": bat, "AC": mains("0")}, false},
		"charger on":           {map[string]map[string]string{"BAT0": bat, "AC": mains("1")}, true},
		"usb-c on, mains off":  {map[string]map[string]string{"BAT0": bat, "AC": mains("0"), "ucsi": {"type": "USB", "online": "1"}}, true},
		"battery alone drains": {map[string]map[string]string{"BAT0": bat}, false},
		"battery alone, full":  {map[string]map[string]string{"BAT0": {"type": "Battery", "status": "Full"}}, true},
		"a mouse's battery":    {map[string]map[string]string{"mouse": {"type": "Battery", "scope": "Device", "status": "Discharging"}}, true},
	} {
		root := t.TempDir()
		for s, files := range c.supplies {
			os.MkdirAll(filepath.Join(root, s), 0o755)
			for f, v := range files {
				os.WriteFile(filepath.Join(root, s, f), []byte(v+"\n"), 0o644)
			}
		}
		if got := linuxPlugged(root); got != c.want {
			t.Errorf("%s: plugged %v, want %v", name, got, c.want)
		}
	}
}
