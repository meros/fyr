package peer

import (
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The client trusts the extra roots and dials the address the resolve file
// names for a host that has no DNS.
func TestServeClientRootsAndResolve(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "served")
	}))
	defer srv.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)
	resolve := filepath.Join(dir, "resolve.json")
	// httptest's certificate names example.com
	os.WriteFile(resolve, []byte(fmt.Sprintf(`{"example.com:443": %q}`, srv.Listener.Addr().String())), 0o600)

	resp, err := ServeClient(ca, resolve, t.Logf).Get("https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "served" {
		t.Fatalf("body %q", b)
	}

	// without the extra root the server's certificate is not trusted
	var logged []string
	c := ServeClient(filepath.Join(dir, "missing.pem"), resolve, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	if _, err := c.Get("https://example.com/"); err == nil {
		t.Fatal("want a certificate error without the extra root")
	}
	if len(logged) != 1 {
		t.Fatalf("a rootCAs file that cannot be read is logged once, got %v", logged)
	}
}
