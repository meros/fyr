package leftovers

import "github.com/meros/fyr/internal/cgroup"

func cut(s string) string {
	if r := []rune(s); len(r) > cgroup.MaxCommand {
		return string(r[:cgroup.MaxCommand])
	}
	return s
}
