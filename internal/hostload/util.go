package hostload

import "github.com/meros/fyr/internal/cgroup"

func cut(s string) string {
	if r := []rune(s); len(r) > cgroup.MaxCommand {
		return string(r[:cgroup.MaxCommand])
	}
	return s
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
