package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SPEC 0.5 V0.81: a deploy whose fyrd sources equal the running daemon's
// switches the web client only. SourceSum lives here, beside the manifest's
// ServerSum, so the release tool needs no part of internal/deploy.

// skipDirs are the checkout's folders that never reach the fyrd binary.
var skipDirs = map[string]bool{"node_modules": true, "bin": true, "docs": true, "research": true, "design": true, "spikes": true, "testdata": true, "__pycache__": true}

// SourceSum hashes the files of dir that can change fyrd: every regular file
// except hidden entries, symlinks, skipDirs, tests, Markdown, and everything
// under web/ but its Go files (the client is embedded, and it is what may
// differ). Anything unknown counts, so a doubt takes the full path.
func SourceSum(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".") || skipDirs[name] {
				return filepath.SkipDir
			}
			if strings.HasPrefix(rel, "web"+string(filepath.Separator)) {
				return filepath.SkipDir // web/src, web/dist, web/test…
			}
			return nil
		}
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".md") {
			return nil
		}
		if filepath.Dir(rel) == "web" && !strings.HasSuffix(name, ".go") {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", errors.New("no sources in " + dir)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, rel := range files {
		f, err := os.Open(filepath.Join(dir, rel))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00", filepath.ToSlash(rel))
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "\x00%d\x00", n)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
