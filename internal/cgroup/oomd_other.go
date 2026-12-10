//go:build !linux

package cgroup

// omitFromOomd: only Linux has systemd-oomd.
func omitFromOomd(string) error { return nil }

// getxattr: no cgroup xattrs off Linux.
var getxattr = func(string, string, []byte) (int, error) { return 0, nil }
