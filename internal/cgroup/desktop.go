package cgroup

import (
	"fmt"
	"path/filepath"
)

// DesktopIO are the io.pressure files of the owner's own programs under root
// (/sys/fs/cgroup), the closest first: the apps a systemd desktop starts for
// uid, then all of the users' sessions. Fyr's agents run in neither. A host
// without them (a server nobody sits at, macOS) reads none, and the disk then
// holds nothing back.
func DesktopIO(root string, uid int) []string {
	return []string{
		filepath.Join(root, "user.slice", fmt.Sprintf("user-%d.slice", uid), fmt.Sprintf("user@%d.service", uid), "app.slice", "io.pressure"),
		filepath.Join(root, "user.slice", "io.pressure"),
	}
}
