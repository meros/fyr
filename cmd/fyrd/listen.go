package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"

	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/roster"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/store"
)

// newPusher is a front's Web Push (V0.15). The VAPID subject goes to the push
// services, so it carries no personal data.
func newPusher(st *store.Store) *push.Pusher {
	p := &push.Pusher{DB: st, Subject: "mailto:push@fyr.invalid"}
	if err := p.Init(); err != nil {
		log.Printf("push: %v", err)
	}
	return p
}

// listenLoopback listens on a loopback address only (decision 0002).
func listenLoopback(addr string) net.Listener {
	host, _, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		log.Fatalf("listen %q: v0 listens on loopback only (decision 0002)", addr)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	return ln
}

// storeHealthy: the database answers a read (#148).
func storeHealthy(st *store.Store) deploy.Check {
	return func() error {
		if _, err := st.GetKV("autoDeploy"); err != nil {
			return fmt.Errorf("the database does not answer: %v", err)
		}
		return nil
	}
}

// webHealthy: the client this build serves has its page (#148).
func webHealthy(webFS fs.FS) deploy.Check {
	return func() error {
		if _, err := fs.Stat(webFS, "index.html"); err != nil {
			return errors.New("the web client has no index.html")
		}
		return nil
	}
}

// selftest is a new build's smoke test (#150): run on a snapshot of the
// database before a switch, it opens the data with this build's schema,
// reads it, and checks the client it embeds. It starts no agent, effect,
// poller or listener.
func selftest(data string, webFS fs.FS) {
	fail := func(f string, a ...any) {
		fmt.Fprintf(os.Stderr, "selftest: "+f+"\n", a...)
		os.Exit(1)
	}
	st, err := store.Open(filepath.Join(data, "fyr.db"))
	if err != nil {
		fail("opening the database: %v", err)
	}
	defer st.Close()
	if err := storeHealthy(st)(); err != nil {
		fail("%v", err)
	}
	if _, err := st.Changes(); err != nil {
		fail("reading the changes: %v", err)
	}
	// Decision 0030 3.9: a build that cannot read the install key, the roster or the
	// device table is not switched to.
	key, err := identity.Load(data)
	if err != nil {
		fail("reading the install key: %v", err)
	}
	ros, err := roster.Open(data, key, "selftest", nil)
	if err != nil {
		fail("reading the roster: %v", err)
	}
	if !ros.SelfRemoved() {
		if m := ros.Members(); len(m) == 0 || m[0].ID != key.ID() {
			fail("the roster does not hold this install as a member")
		}
	}
	as, err := session.Open(st, nil)
	if err != nil {
		fail("reading the devices: %v", err)
	}
	_ = as.List()
	if err := webHealthy(webFS)(); err != nil {
		fail("%v", err)
	}
	fmt.Printf("selftest: build %s passed\n", BuildID())
}
