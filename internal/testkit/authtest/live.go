package authtest

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/meros/fyr/internal/identity"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/store"
)

// Live is a fixture of the owner's install as an older build left it, updated
// straight from observe mode (decision 0030 Part 5.2, Amendment 2): a laptop
// with an install key and two browser sessions in its database (one made by
// fyr open, one by the tailnet, neither bound to a node), both ways in stored
// as observe, a config that still names a static host and a host listener
// (V0.51's old link, ignored since V0.observe-gone), serve.sock, and a phone
// that reaches it through Tailscale Serve. TestMigrationKeepsTheOwnerSignedIn
// applies the later state changes to it in order.
type Live struct {
	TS     *Tailscaled
	Laptop *Fyrd // role both: the front, its own host, serve.sock, owner.sock

	OwnerLogin string
	ID         string // the laptop's install id
	Local      string // the session `fyr open` made (How local)
	Tailnet    string // the session the phone got through Serve (How tailnet)
	LocalID    string // the device ids of those sessions
	TailnetID  string

	Self  Node // the laptop's node
	Phone Node // the owner's phone: untagged, the owner's user
	Other Node // another tailnet user's node
	Tag   Node // a tagged node (home-server's kind)

	Phones *Serve // the phone's path: Serve emulator into the laptop's serve.sock

	cleanups []func()
	// resolveFiles are the peer installs' name→address files, by install name; caFile
	// is the CA they trust for each other's Serve (EnablePeers).
	resolveFiles map[string]string
	caFile       string
	blackhole    net.Listener
}

// reservePort is a port kept until the fixture closes (the package's reservePort).
func (l *Live) reservePort() (int, error) {
	p, release, err := reservePort()
	if err != nil {
		return 0, err
	}
	l.cleanups = append(l.cleanups, release)
	return p, nil
}

// NewLive builds the fixture and starts both fyrds. Close stops them.
func NewLive() (*Live, error) { return NewLiveWith(nil) }

// NewLiveWith is NewLive with more of the laptop's config, such as
// stepUpMinutes (the browser test turns the passkey step-up on).
func NewLiveWith(extra map[string]any) (l *Live, err error) {
	l = &Live{OwnerLogin: "owner@example.com"}
	defer func() {
		if err != nil {
			l.Close()
		}
	}()
	tsDir, rm, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm)
	l.Self = Node{Name: "laptop.tail-test.ts.net", IP: "100.64.0.1", UserID: 1, Online: true}
	l.Phone = Node{Name: "phone.tail-test.ts.net", IP: "100.64.0.2", UserID: 1, Online: true}
	l.Other = Node{Name: "guest.tail-test.ts.net", IP: "100.64.0.4", UserID: 2, Online: true}
	l.Tag = Node{Name: "server.tail-test.ts.net", IP: "100.64.0.3", Tags: []string{"tag:server"}, Online: true}
	l.TS, err = NewTailscaled(tsDir, l.Self, User{1, l.OwnerLogin}, User{2, "guest@example.com"})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, l.TS.Close)
	for _, n := range []Node{l.Phone, l.Other, l.Tag} {
		l.TS.AddNode(n)
	}

	// The laptop's data folder as an install that ran V0.130 and observe left it.
	data, rm2, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm2)
	k, err := identity.Load(data)
	if err != nil {
		return nil, err
	}
	l.ID = k.ID()
	st, err := store.Open(filepath.Join(data, "fyr.db"))
	if err != nil {
		return nil, err
	}
	a, err := session.Open(st, nil)
	if err != nil {
		st.Close()
		return nil, err
	}
	var d1, d2 *session.Device
	l.Local, d1 = a.Mint(session.HowLocal, "Chrome on Linux · on laptop")
	l.Tailnet, d2 = a.Mint(session.HowTailnet, "Chrome on Android")
	l.LocalID, l.TailnetID = d1.ID, d2.ID
	// Both ways in as an older build stored them: observe, three clean days not
	// yet reached (V0.157). This build clears them.
	if err := st.SetKV("auth.modes", `{"browser":{"mode":"observe","since":"2026-12-01T00:00:00Z","refused":12,"at":"2026-12-01T00:00:00Z"},"peer":{"mode":"observe","since":"2026-12-01T00:00:00Z","refused":3,"at":"2026-12-01T00:00:00Z"}}`); err != nil {
		st.Close()
		return nil, err
	}
	if err := st.Close(); err != nil {
		return nil, err
	}
	oldHostPort, err := l.reservePort()
	if err != nil {
		return nil, err
	}
	// Serve's emulator is not root: decision 0030 3.2 closes serve.sock to
	// every user but root, so the harness names its own user (config
	// serveSocketUsers). The static host and the host listener are what the
	// owner's config still says; this build follows neither.
	cfg := map[string]any{"serveSocketUsers": []int{os.Getuid()}, "ownerLogin": l.OwnerLogin, "hostListen": net.JoinHostPort("127.0.0.1", strconv.Itoa(oldHostPort))}
	for k, v := range extra {
		cfg[k] = v
	}
	l.Laptop, err = Start(Options{Name: "laptop", Data: data, Tailscale: l.TS, Extra: cfg,
		Hosts: []HostEntry{{Name: "server", URL: "http://127.0.0.1:1"}}})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, l.Laptop.Stop)
	l.Phones, err = l.TS.ServeFor(l.Phone, l.Laptop.Sock(session.ServeSocket))
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, l.Phones.Close)
	// Ready: the front follows its own host before any test starts (a command
	// posted to a host that has not connected yet is a 503).
	if hosts, err := l.WaitHostsOnline(l.Local, 30*time.Second, "laptop"); err != nil || !hosts["laptop"] {
		return nil, fmt.Errorf("the front does not follow its host: %v %v\n%s", hosts, err, l.Laptop.Log())
	}
	return l, nil
}

// Close stops everything, last started first.
func (l *Live) Close() {
	for i := len(l.cleanups) - 1; i >= 0; i-- {
		l.cleanups[i]()
	}
	l.cleanups = nil
}

// HostsOnline asks the laptop's front which hosts it follows and whether each
// is online: name → online. cookie is a session ("" sends none).
func (l *Live) HostsOnline(cookie string) (map[string]bool, error) {
	r, err := l.Laptop.Get("/api/front/state", cookie)
	if err != nil {
		return nil, err
	}
	if r.Status != 200 {
		return nil, fmt.Errorf("GET /api/front/state: %d %s", r.Status, r.Body)
	}
	var st struct {
		Hosts []struct {
			Name   string
			Online bool
		}
	}
	if err := json.Unmarshal(r.Body, &st); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, h := range st.Hosts {
		out[h.Name] = h.Online
	}
	return out, nil
}

// WaitHostsOnline polls until the front shows every named host online, or
// the deadline passes; it returns the last answer.
func (l *Live) WaitHostsOnline(cookie string, d time.Duration, names ...string) (map[string]bool, error) {
	end := time.Now().Add(d)
	for {
		hosts, err := l.HostsOnline(cookie)
		all := err == nil
		for _, n := range names {
			all = all && hosts[n]
		}
		if all || time.Now().After(end) {
			return hosts, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Mac is the owner's second install, started by EnablePeers.
type Mac struct {
	Fyrd *Fyrd
	TS   *Tailscaled
	Node Node
}

// EnablePeers is slice 3's state change of the live install (decision 0030 5.2):
// the laptop restarts as a release would restart it, with a peer port, and the
// owner's Mac (the same tailnet user, Serve up on both) pairs with it by condition
// 1. The laptop's data folder and sessions stay as they were; the Mac is a new
// install beside them.
func (l *Live) EnablePeers() (*Mac, error) {
	ca, err := NewCA()
	if err != nil {
		return nil, err
	}
	dir, rm, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm)
	macNode := Node{Name: "mac.tail-test.ts.net", IP: "100.64.0.9", UserID: 1, Online: true}
	l.TS.AddNode(macNode)
	macTS, err := NewTailscaled(dir, macNode, User{1, l.OwnerLogin}, User{2, "guest@example.com"})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, macTS.Close)
	macTS.AddNode(l.Self)
	macData, rm2, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm2)
	root := filepath.Dir(macData)
	pemFile := filepath.Join(root, "ca.pem")
	if err := os.WriteFile(pemFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Cert.Raw}), 0o600); err != nil {
		return nil, err
	}
	laptopData := l.Laptop.Data
	// Each one's view of the other's Serve.
	toMac, err := macTS.ServeTLS(l.Self, session.SocketPath(macData, session.ServeSocket), ca)
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, toMac.Close)
	toLaptop, err := l.TS.ServeTLS(macNode, session.SocketPath(laptopData, session.ServeSocket), ca)
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, toLaptop.Close)
	l.caFile = pemFile
	l.resolveFiles = map[string]string{}
	res := func(name, serve string) string {
		p := filepath.Join(root, "resolve-"+name+".json")
		l.resolveFiles[name] = p
		b, _ := json.Marshal(map[string]string{l.Self.Name: "127.0.0.1", macNode.Name: "127.0.0.1", net.JoinHostPort(map[string]string{"laptop": macNode.Name, "mac": l.Self.Name}[name], "7443"): serve})
		os.WriteFile(p, b, 0o600)
		return p
	}
	// A real install's peer port is fixed, so the address in everyone's roster stays
	// right across a restart: a reserved port, which no listen on :0 is handed while
	// the install is down (V0.port-race).
	peerCfg := func(resolve string) (map[string]any, error) {
		port, err := l.reservePort()
		if err != nil {
			return nil, err
		}
		return map[string]any{"serveSocketUsers": []int{os.Getuid()}, "ownerLogin": l.OwnerLogin, "peerListen": net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), "peerEveryMillis": 150, "resolveFile": resolve, "rootCAs": pemFile, "linkBackoffMillis": 50, "linkDialMillis": LinkDialMillis, "linkMaxBackoffMillis": LinkMaxBackoffMillis}, nil
	}
	// The release restarts the laptop with a peer port; its data stays.
	l.Laptop.Stop()
	cfg, err := peerCfg(res("laptop", toMac.Addr))
	if err != nil {
		return nil, err
	}
	l.Laptop, err = Start(Options{Name: "laptop", Data: laptopData, Tailscale: l.TS, Extra: cfg})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, l.Laptop.Stop)
	macCfg, err := peerCfg(res("mac", toLaptop.Addr))
	if err != nil {
		return nil, err
	}
	mac, err := Start(Options{Name: "mac", Data: macData, Tailscale: macTS, Extra: macCfg})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, mac.Stop)
	return &Mac{Fyrd: mac, TS: macTS, Node: macNode}, nil
}

// AddTaggedInstall is slice 4's state change of the live install (decision 0030
// 5.2): a tagged install (the owner's home-server) beside the others. It cannot
// pair by itself; the owner pairs it with an invite from `fyr pair`. The caller
// does that and checks what followed.
func (l *Live) AddTaggedInstall(mac *Mac) (*Mac, error) {
	dir, rm, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm)
	boxNode := Node{Name: "box.tail-test.ts.net", IP: "100.64.0.10", Tags: []string{"tag:server"}, Online: true}
	l.TS.AddNode(boxNode)
	mac.TS.AddNode(boxNode)
	boxTS, err := NewTailscaled(dir, boxNode, User{1, l.OwnerLogin}, User{2, "guest@example.com"})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, boxTS.Close)
	boxTS.AddNode(l.Self)
	boxTS.AddNode(mac.Node)
	boxTS.AddNode(l.Phone)
	data, rm2, err := NewDataDir()
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, rm2)
	root := filepath.Dir(data)
	// every install resolves every install's name to loopback (any port)
	for _, rf := range l.resolveFiles {
		b, _ := os.ReadFile(rf)
		var m map[string]string
		json.Unmarshal(b, &m)
		m[boxNode.Name] = "127.0.0.1"
		b, _ = json.Marshal(m)
		os.WriteFile(rf, b, 0o600)
	}
	rf := filepath.Join(root, "resolve-box.json")
	b, _ := json.Marshal(map[string]string{l.Self.Name: "127.0.0.1", mac.Node.Name: "127.0.0.1", boxNode.Name: "127.0.0.1"})
	os.WriteFile(rf, b, 0o600)
	port, err := l.reservePort() // fixed, as EnablePeers' are
	if err != nil {
		return nil, err
	}
	box, err := Start(Options{Name: "box", Data: data, Tailscale: boxTS, Extra: map[string]any{"serveSocketUsers": []int{os.Getuid()}, "peerListen": net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), "peerEveryMillis": 150, "resolveFile": rf, "rootCAs": l.caFile, "linkBackoffMillis": 50, "linkDialMillis": LinkDialMillis, "linkMaxBackoffMillis": LinkMaxBackoffMillis}})
	if err != nil {
		return nil, err
	}
	l.cleanups = append(l.cleanups, box.Stop)
	return &Mac{Fyrd: box, TS: boxTS, Node: boxNode}, nil
}

// BlockDial is a one-way ACL: dials from the install named from to the peer port
// toPort of the install named toName go into a black hole (the owner's tailnet policy
// that lets the laptop reach a machine and not the other way).
func (l *Live) BlockDial(from, toName string, toPort int) error {
	if l.blackhole == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		l.blackhole = ln
		l.cleanups = append(l.cleanups, func() { ln.Close() })
		go func() {
			var held []net.Conn
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				held = append(held, c) // held open and silent, as a dropped flow is
				_ = held
			}
		}()
	}
	rf := l.resolveFiles[from]
	b, err := os.ReadFile(rf)
	if err != nil {
		return err
	}
	var m map[string]string
	json.Unmarshal(b, &m)
	m[net.JoinHostPort(toName, strconv.Itoa(toPort))] = l.blackhole.Addr().String()
	b, _ = json.Marshal(m)
	return os.WriteFile(rf, b, 0o600)
}
