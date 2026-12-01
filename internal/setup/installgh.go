package setup

// Installing the GitHub CLI when a host has none (the setup check's gh
// step): the release archive is downloaded, checked against its checksums
// and unpacked into <data>/tools/gh.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/fsutil"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// installGH downloads the official GitHub CLI binary into <data>/tools/gh.
func (c *Checker) installGH(ctx context.Context) (string, error) {
	dir := c.toolsDir()
	if dir == "" {
		return "", errors.New("tools directory is not configured")
	}
	osName := c.osName()
	arch := c.archName()
	var suffix string
	switch osName {
	case "darwin":
		if arch != "arm64" && arch != "amd64" {
			return "", fmt.Errorf("unsupported macOS arch %s", arch)
		}
		suffix = fmt.Sprintf("macOS_%s.zip", arch)
	case "linux":
		if arch != "arm64" && arch != "amd64" {
			return "", fmt.Errorf("unsupported Linux arch %s", arch)
		}
		suffix = fmt.Sprintf("linux_%s.tar.gz", arch)
	default:
		return "", fmt.Errorf("unsupported OS %s", osName)
	}

	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/cli/cli/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch gh release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("fetch gh release: HTTP %d", resp.StatusCode)
	}
	var rel struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return "", err
	}
	var name, dlURL, sumsURL string
	for _, a := range rel.Assets {
		switch {
		case strings.HasSuffix(a.Name, suffix) && dlURL == "":
			name, dlURL = a.Name, a.URL
		case strings.HasSuffix(a.Name, "_checksums.txt"):
			sumsURL = a.URL
		}
	}
	if dlURL == "" {
		return "", fmt.Errorf("no gh asset ending in %s", suffix)
	}
	if sumsURL == "" {
		return "", errors.New("the gh release has no checksums file")
	}
	sums, err := c.download(ctx, sumsURL, 1<<20)
	if err != nil {
		return "", fmt.Errorf("download gh checksums: %w", err)
	}
	archive, err := c.download(ctx, dlURL, maxGHArchive)
	if err != nil {
		return "", fmt.Errorf("download gh: %w", err)
	}
	if err := checkSum(archive, name, sums); err != nil {
		return "", err
	}

	var bin []byte
	if strings.HasSuffix(suffix, ".zip") {
		bin, err = extractFromZip(archive, "/bin/gh")
	} else {
		bin, err = extractFromTarGz(archive, "/bin/gh")
	}
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "gh")
	if err := fsutil.WriteAtomic(dst, bin, 0o755); err != nil {
		return "", err
	}
	EnsureToolsOnPath(dir)
	return dst, nil
}

// maxGHArchive bounds the gh release archive and the binary in it (V0.review-hangs
// (6)): one larger is refused, not cut short.
const maxGHArchive = 64 << 20

// download GETs url and returns its body, at most limit bytes.
func (c *Checker) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return readCapped(resp.Body, limit)
}

// readCapped reads r to the end, or fails when it holds more than limit
// bytes: a silently cut archive or binary must not be installed.
func readCapped(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return b, nil
}

// checkSum checks data against name's line in a release's checksums file
// ("<sha256 hex>  <name>" per line, as gh's releases publish it).
func checkSum(data []byte, name string, sums []byte) error {
	for _, line := range strings.Split(string(sums), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.TrimPrefix(f[1], "*") != name {
			continue
		}
		got := sha256.Sum256(data)
		if !strings.EqualFold(hex.EncodeToString(got[:]), f[0]) {
			return fmt.Errorf("gh download %s does not match its release checksum", name)
		}
		return nil
	}
	return fmt.Errorf("the gh release's checksums do not list %s", name)
}

func extractFromZip(data []byte, suffix string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, suffix) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return readCapped(rc, maxGHArchive)
		}
	}
	return nil, fmt.Errorf("%s not found in zip", suffix)
}

func extractFromTarGz(data []byte, suffix string) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(h.Name, suffix) {
			return readCapped(tr, maxGHArchive)
		}
	}
	return nil, fmt.Errorf("%s not found in tar.gz", suffix)
}
