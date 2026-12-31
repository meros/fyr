// Package front is the part of fyrd that serves the client (decision 0016). A front is configured with a list of hosts only. It talks
// to each over the host protocol (the v0 HTTP API without the web client:
// state, stream, commands, thread calls), merges their state, sends each
// command to the host that owns the record, and keeps the last state of a
// host that went offline, marked read-only. It never touches an engine or a
// store, also when its host runs in the same process.
//
// Locks. Front.mu guards the caches of every link and the front's own
// records. Three locks may be taken while it is held, and nothing is taken
// while any of them is held: Front.runMu (Run's context), notifier.mu (the
// delayed pushes, notify.go) and syncRing.mu (linked-project values already
// sent, linksync.go). So the order is Front.mu, then one of those; the
// notifier never calls back into Front with its lock held.
// notifier.subMu (the push subscriptions' record) is never held together
// with any of them.
package front

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/kvstore"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/stream"
)

// HostConfig is one host in a front's list.
type HostConfig struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Remote: the host runs on another machine. The browser's identity
	// headers are not passed on; the host checks the front's tailnet identity.
	Remote bool `json:"-"`
	// Found: it is not in the config; the roster brought it (UsePeerLink).
	Found bool `json:"-"`
	// Dial, when set, connects to the host in-process: the
	// both role's own host, reached at LocalURL with no port open.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error) `json:"-"`
	// Peer is the host's peer link (decision 0030 3.6); a host that has
	// one is reached over it alone, and has the link's address as its URL.
	Peer *PeerEndpoint `json:"-"`
}

// LocalURL is the URL of a host the front dials in-process. It
// names loopback, so the host's guard and the route ("this machine") read it
// as local.
const LocalURL = "http://localhost"

type Options struct {
	Name string // this machine, shown in the rail
	// ForwardPorts are the ports this front forwards a thread's servers on; none: no forwarding.
	ForwardPorts []int
	BuildID      string // the client's build (for reload detection)
	OwnerLogin   string // the browser guard's tailnet owner
	// OwnerFn is the owner's login when OwnerLogin is empty: a tagged install has
	// none of its own and takes the one its roster carries (decision 0030 3.4),
	// which it learns by sync once it is paired.
	OwnerFn func() string
	// Peer is this install's peer side: the roster, the invite, the candidates
	// (Settings → Hosts); nil keeps none.
	Peer *peer.Env
	// ConfigNote is "" while the config file is what fyrd read, else what to do: Settings → Hosts shows it.
	ConfigNote func() string
	// Auth keeps the browser sessions; nil keeps none.
	Auth *session.Store
	// RootSocket is this machine's fyr-root helper; empty is
	// roothelper.DefaultSocket.
	RootSocket string
	Web        fs.FS // the built client
	// MinBackoff is the first wait before reconnecting to a host; default 500 ms.
	MinBackoff time.Duration
	// Client talks to the hosts; default a client without a timeout (the
	// stream is long-lived).
	Client *http.Client
	Logf   func(format string, args ...any)
	// Push sends this front's notifications to its devices; nil
	// sends none.
	Push Pusher
	// HostRoutes are the host protocol's routes and their classes
	// (server.Routes): the lock gate classes a read-only client's call to a
	// host by them. Nil classes every host's call write.
	HostRoutes *access.Mux
	// NotifyDelay is how long done and blocked wait before they push;
	// default notify.Delay.
	NotifyDelay time.Duration
	// CacheDir keeps the last state per host across a restart;
	// empty keeps it in memory only.
	CacheDir string
	// Store keeps the owner's settings that span the hosts (the
	// project order); nil keeps none.
	Store kvstore.Table
	// WellKnown is this install's /.well-known/fyr answer (decision
	// 0025), which the pairing reads (condition 1); nil serves none.
	WellKnown func() peer.WellKnown
	// Tailnet asks tailscaled which node a Serve request came from (decision
	// 0030 3.4); nil enrols a tailnet browser by its login alone.
	Tailnet NodeAuth
	// OwnerRoutes adds calls to the owner socket (the roster's: fyr host …).
	OwnerRoutes func(mux *http.ServeMux)
	// HostBusy tells what runs on this install's own host now, for GET
	// /host/busy on the owner socket; nil (a front with
	// no host) serves no such route.
	HostBusy func() HostBusy
	// AuthTick is how often unused tailnet sessions are dropped; default 10 minutes.
	AuthTick time.Duration
	// ID is this install's key id (decision 0026), in the merged
	// state's hostId.
	ID string
}

type Front struct {
	lanOrigin   atomic.Pointer[string] // see SetLANOrigin
	serveOrigin atomic.Pointer[string] // see SetServeOrigin
	fwd         forwards
	fwConns     forwardConns // their open connections, by client
	opt         Options
	streams     streams
	rootRemMu   sync.Mutex     // the kept removals
	rootView    rootHelperView // what this machine's fyr-root said
	// authTicks counts rule 3's looks at the modes (a test waits for some).
	authTicks atomic.Int64
	// links: the hosts followed, copy on write (a found host joins while the
	// front runs); read with all.
	links atomic.Pointer[[]*link]
	// run: the context and wait group of Run, so a host added later and
	// background syncs are tracked as long as Run is active. runMu is a leaf
	// lock (never acquire f.mu while holding f.runMu).
	runMu    sync.Mutex
	runCtx   context.Context
	runWG    *sync.WaitGroup
	runEnded bool
	// hub is /api/front/stream: each frame of a host carries host: <id> (decision 0031 2.4).
	hub *stream.Hub
	// shown: the host of the thread each device last said it shows (the focus's off).
	shown map[string]*link
	// focus: per-device serialized focus delivery queue.
	focusMu     sync.Mutex
	focusQueues map[string]*deviceFocus
	// refused: per-way throttle for observe-mode auth refusal logs.
	refusedMu   sync.Mutex
	refusedLast map[string]time.Time
	unboundAt   map[string]time.Time // by session: when its node was last asked for and was not the owner's (refusedMu)
	// client is the web client served and its build; a client-only
	// deploy swaps it.
	client atomic.Pointer[clientBuild]

	// notes sends the pushes (notify.go); its lock is below mu.
	notes *notifier
	// wait makes the list of what waits, for the native apps (waiting.go).
	wait waitingList

	mu sync.Mutex // guards the caches of every link
	// order is the owner's project order; receipts the replies of
	// the front's own commands by commandId (bounded FIFO ring), and inflight
	// deduplicates concurrent retries of slow front commands.
	order        []string
	receipts     map[string]receiptEntry
	receiptOrder []string
	receiptHead  int
	inflight     map[string]*inflightCmd
	// pins: the key id the front first saw for each host, by name (decision 0026), stored under front.hostIds.
	pins map[string]string
	// hosts: the owner's host order as this front last set or kept it; the newest of it and the hosts' copies wins.
	hosts hostOrder
	// marks are the owner's host marks as this front last set them.
	marks hostMarks
	// groups is the front's copy of the replicated project groups
	// (projectgroups.go, decision 0047).
	groups groupStore
	// synced: shared values of linked projects already sent (linksync.go);
	// it has its own lock.
	synced syncRing
}

// link is a front's connection to one host and its cache of that host's
// records.
type link struct {
	cfg    HostConfig
	base   *url.URL
	client *http.Client
	proxy  *httputil.ReverseProxy
	// lt routes this link's requests: the peer link when there is one, else the
	// transport the link was made with.
	lt *linkTransport
	// cancel ends following the host; gone is set when it was dropped.
	cancel context.CancelFunc
	gone   bool
	// ctx is the following's context, under f.mu; probing is set while the
	// front asks a stalled host for its state.
	ctx     context.Context
	probing atomic.Bool

	raw map[string]*threadDoc // the host's thread DTOs, host revs
	// unread are the threads whose copy in raw is older than the host's index
	// said, or missing: still to be read (V0.front-live-copy).
	unread map[string]bool
	// takes are the devices whose read of its state the host answered since its
	// stream began, by principal id (V0.live-copy-device).
	takes map[string]bool
	// profilesAt is when the host's providers were last asked for.
	profilesAt time.Time
	// profilesSeq counts the changes this front made to its copy of them.
	profilesSeq int
	projects    []map[string]any
	env         map[string]any  // the rest of the host's state: actions, profiles, deploy, user, host
	goals       []core.GoalView // env["goals"], read for the pushes
	// reported is the name the host reports (env["host"]), kept apart so
	// name() needs no lock: the proxy's error handler calls it (#40).
	reported atomic.Pointer[string]
	online   bool
	since    time.Time
	err      string
	dirty    bool // changed since the cache was written
	// savedSum and savedAt are the last cache write: its content without
	// savedAt, and when (#22: a host's file is written only on a change, at
	// most every saveGap).
	savedSum [sha256.Size]byte
	savedAt  time.Time
	settled  *cacheBase // the settled threads' file, nil for none (V0.front-cache-split)
	// idWas: the pinned id, when the host now reports another.
	idWas string
	// settings: the last answer of each settings read, served
	// while the host is offline.
	settings map[string]settingsRead
}

func New(opt Options, hosts []HostConfig) *Front {
	if opt.MinBackoff <= 0 {
		opt.MinBackoff = 500 * time.Millisecond
	}
	if opt.Client == nil {
		// No Timeout on purpose: this client also carries each host's long-lived
		// event stream, which a whole-request timeout would cut; every call that
		// is not the stream has a context timeout of its own.
		opt.Client = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}
	}
	if opt.Logf == nil {
		opt.Logf = log.Printf
	}
	if opt.NotifyDelay <= 0 {
		opt.NotifyDelay = notify.Delay
	}
	f := &Front{opt: opt, hub: stream.NewHub()}
	f.notes = newNotifier(opt, notifyView{f})
	c := &clientBuild{build: opt.BuildID, web: opt.Web, h: http.NotFoundHandler()}
	if opt.Web != nil {
		c.h = webClient(opt.Web)
	}
	f.client.Store(c)
	f.links.Store(&[]*link{})
	f.loadOrder()
	f.loadPins()
	f.loadHostOrder()
	f.loadHostMarks()
	f.groups = groupStore{store: opt.Store, logf: opt.Logf}
	f.groups.load() // decision 0047
	for _, h := range hosts {
		if l := f.newLink(h); l != nil {
			f.append(l)
		}
	}
	return f
}

// all is the hosts followed, in order: the configured ones, then the found ones.
func (f *Front) all() []*link { return *f.links.Load() }

func (f *Front) append(l *link) {
	old := f.all()
	n := append(append(make([]*link, 0, len(old)+1), old...), l)
	f.links.Store(&n)
}

// AddHost follows one more host, one the roster brought over its peer link
// (UsePeerLink): it behaves as a configured one. A host whose name or URL is
// already followed is not added again; false then.
func (f *Front) AddHost(h HostConfig) bool {
	u := strings.TrimRight(h.URL, "/")
	hasDup := func() bool {
		for _, l := range f.all() {
			rep := l.reported.Load()
			if l.base.String() == u || (h.Name != "" && (l.name() == h.Name || (rep != nil && *rep == h.Name))) {
				return true
			}
		}
		return false
	}
	f.mu.Lock()
	if hasDup() {
		f.mu.Unlock()
		return false
	}
	f.mu.Unlock()
	l := f.newLink(h)
	if l == nil {
		return false
	}
	f.mu.Lock()
	if hasDup() {
		f.mu.Unlock()
		return false
	}
	f.append(l)
	f.runMu.Lock()
	ctx, wg := f.runCtx, f.runWG
	if ctx != nil && ctx.Err() == nil && wg != nil {
		wg.Add(1)
		go func() { defer wg.Done(); f.followOne(ctx, l) }()
	}
	f.runMu.Unlock()
	f.mu.Unlock()
	f.opt.Logf("front: following found host %s at %s", l.name(), u)
	return true
}

// goSync runs fn in a background goroutine tracked by f.runWG with f.runCtx
// while Run is active. Safe to call with or without f.mu held (runMu is a
// leaf lock). Returns false if Run has already ended.
func (f *Front) goSync(fn func(ctx context.Context)) bool {
	f.runMu.Lock()
	ctx, wg, ended := f.runCtx, f.runWG, f.runEnded
	if ctx != nil && ctx.Err() == nil && wg != nil {
		wg.Add(1)
		f.runMu.Unlock()
		go func() {
			defer wg.Done()
			fn(ctx)
		}()
		return true
	}
	f.runMu.Unlock()
	if ended || (ctx != nil && ctx.Err() != nil) {
		return false
	}
	go fn(context.Background())
	return true
}

func (f *Front) newLink(h HostConfig) *link {
	opt := f.opt
	u, err := url.Parse(strings.TrimRight(h.URL, "/"))
	if err != nil || u.Host == "" {
		opt.Logf("front: host %s: bad url %q", h.Name, h.URL)
		return nil
	}
	client := opt.Client
	if h.Dial != nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		if base, ok := opt.Client.Transport.(*http.Transport); ok {
			tr = base.Clone()
		}
		tr.DialContext, tr.Proxy = h.Dial, nil
		client = &http.Client{Transport: tr, Timeout: opt.Client.Timeout}
	}
	// Decision 0030 3.3: a request the front makes for itself (its stream, its
	// state reads, its settings) is the install's own: it carries Fyr-Actor
	// kind=install, and the host's own name as Host, whatever the call set.
	// A call for a browser sets its own Fyr-Actor first and keeps it.
	self := principal.Principal{Kind: principal.KindInstall, ID: opt.ID, How: principal.HowLink}
	if self.ID == "" {
		self.ID = "front"
	}
	lt := &linkTransport{direct: client.Transport}
	if h.Peer == nil {
		// Its own URL: in fyrd only this process's host, over the pipe (the
		// configured hosts and the whois link are gone).
		lt.directBase = u
	}
	if h.Peer != nil {
		lt.attach(*h.Peer)
	}
	selfClient := *client
	selfClient.Transport = actorTransport{rt: lt, self: self}
	l := &link{cfg: h, base: u, lt: lt, client: &selfClient, raw: map[string]*threadDoc{},
		settings: map[string]settingsRead{}}
	l.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(l.base)
			// Decision 0030 3.3: nothing the browser or Tailscale put on the
			// request goes on. The host's own name is the Host (a preview's
			// CSP takes the browser's origin from Fyr-Origin instead), and the
			// principal travels as Fyr-Actor.
			principal.Strip(pr.Out.Header)
			pr.Out.Host = l.base.Host
			p := f.principalOf(pr.In)
			p.Front = opt.ID
			pr.Out.Header.Set(principal.Header, p.Header())
			if o := originOf(pr.In); o != "" {
				pr.Out.Header.Set(principal.OriginHeader, o)
			}
			// the prefix hostRoute took off, so the
			// host names a preview's folder where the browser reads it.
			if p := principal.PrefixFrom(pr.In.Context()); p != "" {
				pr.Out.Header.Set(principal.PrefixHeader, p)
			}
		},
		Transport:     lt,
		FlushInterval: -1,
		// the host's 503 past a deadline means it is stuck: the
		// front checks it and, while it does not answer, marks it offline.
		ModifyResponse: func(resp *http.Response) error {
			if stalledAnswer(resp) {
				f.suspect(l, "a call got no answer in time")
			}
			f.noteTaken(l, resp)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			api.WriteJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": l.name() + ": " + err.Error()})
		},
	}
	if opt.CacheDir != "" {
		f.restore(l)
	}
	return l
}

// Run follows every host until ctx ends, and keeps the cache on disk.
func (f *Front) Run(ctx context.Context) {
	var wg sync.WaitGroup
	f.mu.Lock()
	f.runMu.Lock()
	f.runCtx, f.runWG, f.runEnded = ctx, &wg, false
	for _, l := range f.all() {
		wg.Add(1)
		go func() { defer wg.Done(); f.followOne(ctx, l) }()
	}
	f.runMu.Unlock()
	f.mu.Unlock()
	wg.Add(1)
	go func() { defer wg.Done(); f.watchAuth(ctx) }()
	wg.Add(1)
	go func() { defer wg.Done(); f.watchRootRemovals(ctx) }()
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(notify.Tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				f.notes.flushHeld(now)
			}
		}
	}()
	if f.opt.CacheDir != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(saveEvery)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					f.saveDirty()
				}
			}
		}()
	}
	<-ctx.Done()
	f.notes.stopPendingTimers()
	f.runMu.Lock()
	f.runCtx = nil // a host found now is not followed
	f.runEnded = true
	f.runMu.Unlock()
	wg.Wait()
	f.save(time.Now(), true) // the last state, whatever the gap
}

// name is the configured name, else the name the host reports.
func (l *link) name() string {
	if l.cfg.Name != "" {
		return l.cfg.Name
	}
	if s := l.reported.Load(); s != nil && *s != "" {
		return *s
	}
	return l.base.Host
}

// setEnv replaces the host's state; the caller holds f.mu.
func (l *link) setEnv(env map[string]any) {
	l.env = env
	l.goals = goalsOf(env["goals"])
	s, _ := env["host"].(string)
	l.reported.Store(&s)
}

// Handler serves the browser API (/api/h/<id>/… and /api/front/…, decision
// 0031) and the client.
func (f *Front) Handler() http.Handler {
	inner := f.browserRules(f.withAuth(f.lockGate(f.mux())))
	return refuseActor(f.refuseTailscale(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the owner's login may arrive after the start (a tagged install's, by sync)
		httpguard.Browser(f.ownerLogin(), inner).ServeHTTP(w, r)
	})))
}

// clientStream is the stream of a client's screens.
func (f *Front) clientStream() http.HandlerFunc {
	serve := f.serveStream(f.hub)
	return func(w http.ResponseWriter, r *http.Request) {
		go f.wakeLinks()
		serve(w, r)
	}
}

// serveStream serves one hub as a browser's stream; a revoke closes it
// (decision 0030 3.4).
func (f *Front) serveStream(hub *stream.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p, ok := signedIn(r); ok {
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			defer f.streams.add(p.ID, cancel)()
			// close the window where a revoke ran between
			// withAuth's Lookup and streams.add, so streams.close missed this stream.
			if f.opt.Auth != nil && !f.opt.Auth.Has(sessionID(r)) {
				f.signedOut(w, r, false, nil)
				return
			}
			r = r.WithContext(ctx)
		}
		ch := hub.Subscribe()
		defer hub.Unsubscribe(ch)
		stream.Serve(w, r, ch, f.client.Load().build)
	}
}

// mux is the browser API's routes: a host's calls by its install id in the
// path, the front's own under /api/front/, and nothing else under /api/
// (decision 0031 2.8): there is no default host.
func (f *Front) mux() *access.Mux {
	mux := access.NewMux()
	mux.HandleFunc("GET /api/front/stream", access.Read, f.clientStream())
	mux.HandleFunc("GET /api/front/state", access.Read, f.frontState)
	mux.HandleFunc("POST /api/front/command", access.ByKind, f.frontCommandRoute)
	// device data lives on the front: presence (the shown
	// thread's host raises its weight) and push.
	mux.HandleFunc("POST /api/front/presence", access.View, f.presenceRoute2)
	mux.HandleFunc("POST /api/front/forward", access.Write, f.forwardGrant) // a write (0042 Amendment 1 (4))
	mux.HandleFunc("GET /forward/open", access.Write, f.forwardOpen)
	mux.HandleFunc(hostPrefix+"{id}/{rest...}", access.ByHost, f.hostRoute) // decision 0031: the one handler of a host's calls
	if f.opt.Push != nil {
		pushRoutes(mux, f.opt.Push, func(r *http.Request, endpoint string) {
			if p, ok := signedIn(r); ok { // a revoke drops what this device's session subscribed
				f.notes.noteSub(p.ID, endpoint)
			}
		})
	}
	f.authAPI(mux)                                      // Settings → Devices (decision 0030 3.4)
	f.peerAPI(mux)                                      // Settings → Hosts: the roster, the invite (3.6)
	mux.HandleFunc("/api/", access.Read, notAHostRoute) // answers that it is not a host's route
	mux.HandleFunc("/mcp", access.Read, http.NotFound)  // agents talk to their host
	if f.opt.WellKnown != nil {                         // who this install is, for the pairing
		mux.Handle("GET /.well-known/fyr", access.Read, peer.WellKnownHandler(f.opt.WellKnown))
	}
	if f.opt.Web != nil {
		mux.Handle("/", access.Read, f.webClient()) // the web client's files
	}
	return mux
}

// focusCall is one focus message: the thread of a host, on or off.
type focusCall struct {
	l      *link
	id     string
	off    bool
	actor  principal.Principal
	origin string
}

type deviceFocus struct {
	pending []focusCall
	running bool
}

const maxFocusQueue = 64

func (f *Front) sendFocus(device string, calls []focusCall) {
	if len(calls) == 0 {
		return
	}
	f.focusMu.Lock()
	if f.focusQueues == nil {
		f.focusQueues = map[string]*deviceFocus{}
	}
	q := f.focusQueues[device]
	if q == nil {
		q = &deviceFocus{}
		f.focusQueues[device] = q
	}
	q.pending = append(q.pending, calls...)
	if len(q.pending) > maxFocusQueue {
		q.pending = append([]focusCall(nil), q.pending[len(q.pending)-maxFocusQueue:]...)
	}
	if q.running {
		f.focusMu.Unlock()
		return
	}
	q.running = true
	f.focusMu.Unlock()

	if !f.goSync(func(ctx context.Context) {
		for {
			f.focusMu.Lock()
			q := f.focusQueues[device]
			if q == nil || len(q.pending) == 0 || ctx.Err() != nil {
				if q != nil {
					q.running = false
					if len(q.pending) == 0 || ctx.Err() != nil {
						delete(f.focusQueues, device)
					}
				}
				f.focusMu.Unlock()
				return
			}
			c := q.pending[0]
			q.pending = q.pending[1:]
			f.focusMu.Unlock()
			f.deliverFocus(ctx, device, c)
		}
	}) {
		f.focusMu.Lock()
		if q := f.focusQueues[device]; q != nil {
			q.running = false
			delete(f.focusQueues, device)
		}
		f.focusMu.Unlock()
	}
}

func (f *Front) deliverFocus(ctx context.Context, device string, c focusCall) {
	l := c.l
	if l == nil {
		return
	}
	f.mu.Lock()
	on := l.online
	f.mu.Unlock()
	if !on {
		return
	}
	body, _ := json.Marshal(map[string]any{"device": device, "off": c.off})
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, "POST", l.base.String()+"/api/threads/"+url.PathEscape(c.id)+"/focus", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := f.doHost(l, req, c.actor, c.origin); err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}
