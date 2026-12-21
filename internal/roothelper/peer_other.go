//go:build !linux

package roothelper

import (
	"errors"
	"net"
)

// PeerUID is Linux only: the helper is a systemd socket service.
func PeerUID(c *net.UnixConn) (int, error) {
	return -1, errors.New("fyr-root runs on Linux only")
}
