package main

import (
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/secrets"
	"github.com/meros/fyr/internal/store"
)

// host is a host's parts before it serves: the store, the engine with its
// threads, and the providers.
type host struct {
	st       *store.Store
	eng      *engine.Engine
	reg      *provider.Registry
	folders  *hostfs.FS
	profiles func() []provider.Profile
}

func openHost(cfg config, data string, kept map[string]bool) *host {
	st, err := store.Open(filepath.Join(data, "fyr.db"))
	if err != nil {
		log.Fatal(err)
	}
	eng := engine.New(st)
	log.SetOutput(io.MultiWriter(log.Writer(), eng.LogTap())) // V0.load-invariants: a card shows the guard's last lines
	eng.Kept = kept                                           // V0.90
	eng.ColdAfter = coldAfter                                 // V0.cold-threads: before Load, whose end makes the first pass
	for _, r := range cfg.ScratchRoots {
		eng.ScratchRoots = append(eng.ScratchRoots, hostfs.ExpandHome(r, home()))
	}
	if err := eng.Load(); err != nil {
		log.Fatal(err)
	}
	folders := &hostfs.FS{Home: home(), Folders: eng.ProjectFolders, Recent: eng.RecentFolders}
	for _, r := range cfg.ScanRoots {
		folders.ScanRoots = append(folders.ScanRoots, hostfs.ExpandHome(r, home()))
	}
	// V0.50: providers come from Settings → Providers.
	reg := &provider.Registry{DB: st, Secrets: secrets.Files(filepath.Join(data, "secrets")), Home: home(),
		PermissionMode: cfg.PermissionMode, Getenv: os.Getenv, InUse: eng.ThreadsOn, AutoCheck: true}
	detectHost := provider.Host{Home: home(), Getenv: os.Getenv}
	reg.Detect = func() []provider.Found { return provider.Detect(detectHost) }
	if err := reg.Load(); err != nil {
		log.Fatal(err)
	}
	return &host{st: st, eng: eng, reg: reg, folders: folders, profiles: reg.Profiles}
}

func (h *host) profile(id string) (provider.Profile, bool) {
	for _, p := range h.profiles() {
		if p.ID == id {
			return p, true
		}
	}
	return provider.Profile{}, false
}

// profileOrDefault returns the matching profile, else the default one
// (provider.DefaultProfile), or a zero Profile on a host without providers.
func (h *host) profileOrDefault(id string) provider.Profile {
	if p, ok := h.profile(id); ok {
		return p
	}
	p, _ := h.profile(provider.DefaultProfile(h.profiles()))
	return p
}
