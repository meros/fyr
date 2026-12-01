package peer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/meros/fyr/internal/peerlink"
)

// ServeClient is the client that probes a node's Serve endpoint over ordinary
// WebPKI (Env.Serve): the system roots plus the PEM file rootCAs, when set,
// and addresses mapped by the resolve file (peerlink.ResolveFile), when set.
// A rootCAs file that cannot be read is logged and left out.
func ServeClient(rootCAs, resolveFile string, logf func(string, ...any)) *http.Client {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if rootCAs != "" {
		if pem, err := os.ReadFile(rootCAs); err == nil {
			roots.AppendCertsFromPEM(pem)
		} else if logf != nil {
			logf("peer: rootCAs: %v", err)
		}
	}
	res := peerlink.ResolveFile(resolveFile)
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if res != nil {
				if a := res(addr); a != "" {
					addr = a
				}
			}
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		}}}
}
