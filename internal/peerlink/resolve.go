package peerlink

import (
	"encoding/json"
	"net"
	"os"
)

// ResolveFile is a Dialer's Resolve that reads a JSON file at each dial: an
// object from host:port, or from a host alone for every port of it, to the
// address to connect to (a network with no MagicDNS; the test harness). A
// name alone keeps the port it was dialled with. An empty path is no
// resolver (nil); a file that is missing or not JSON maps nothing.
func ResolveFile(path string) func(hostport string) string {
	if path == "" {
		return nil
	}
	return func(hostport string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		var m map[string]string
		if json.Unmarshal(b, &m) != nil {
			return ""
		}
		if a := m[hostport]; a != "" {
			return a
		}
		// a name alone maps every port of that name to the address, port kept
		if host, port, err := net.SplitHostPort(hostport); err == nil {
			if a := m[host]; a != "" {
				return net.JoinHostPort(a, port)
			}
		}
		return ""
	}
}
