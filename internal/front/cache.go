package front

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"github.com/meros/fyr/internal/fsutil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The front's cache on disk (decision 0016): the last state
// of each host, so a host that is offline when the front starts still shows
// its threads, marked offline and read-only. Written when the host's state
// changed (#22): checked every saveEvery, a host at most every saveGap, and
// every host when the front stops. An online host whose state did not change
// is written again after saveIdle, so savedAt (the "offline since" after a
// restart) stays near the truth.
//
// V0.front-cache-split: nearly all of a large host's state is settled threads
// that never change, so it is kept in two files. The base,
// <dir>/threads/<host>.json, holds the threads as they were when it was
// written. The host's file, <dir>/<host>.json, holds everything else and only
// the threads that differ from the base, and is the one written every
// saveGap. The base is written again when those outgrow a baseShare of it. A
// host with less than splitMin of threads has the one file.

const (
	saveEvery = 2 * time.Second
	saveGap   = 2 * time.Minute // V0.front-cache-gap: a cut stop loses at most this much of a cache
	saveIdle  = 10 * time.Minute

	splitMin  = 256 << 10 // bytes of threads from which a host has a base
	baseShare = 8         // the base is rewritten when the changed threads pass 1/baseShare of it
)

// baseDir is the bases' folder in the cache folder.
const baseDir = "threads"

type cacheFile struct {
	Name    string                     `json:"name"`
	SavedAt time.Time                  `json:"savedAt"`
	Online  bool                       `json:"online"`
	Since   time.Time                  `json:"since"` // the last time the front had the host online
	Raw     map[string]json.RawMessage `json:"raw"`   // kept as the host sent them
	// Split: Raw is only what differs from the base, and Gone the base's
	// threads the host no longer has.
	Split    bool             `json:"split,omitempty"`
	Gone     []string         `json:"gone,omitempty"`
	Projects []map[string]any `json:"projects"`
	Env      map[string]any   `json:"env"`
	// Settings: the host's last settings reads, by path.
	Settings map[string]settingsRead `json:"settings,omitempty"`
}

// key names a host's cache file: its configured name, which stays the same
// across restarts (a both front's local link has a new port each start).
func (l *link) key() string {
	if l.cfg.Name != "" {
		return l.cfg.Name
	}
	return l.base.Host
}

// cachePath is a host's cache file: named by its install id once the front
// knows it (decision 0031 4.3: a rename keeps the cache), else by its name.
func (f *Front) cachePath(l *link) string {
	f.mu.Lock()
	id := f.idOfLocked(l)
	f.mu.Unlock()
	return f.cachePathFor(l, id)
}

func (f *Front) cachePathFor(l *link, id string) string {
	if id == "" {
		id = l.key()
	}
	return filepath.Join(f.opt.CacheDir, url.PathEscape(id)+".json")
}

// legacyCachePath is the file the front wrote before the id named it.
func (f *Front) legacyCachePath(l *link) string {
	return filepath.Join(f.opt.CacheDir, url.PathEscape(l.key())+".json")
}

// basePath is the base beside the host's file at path.
func basePath(path string) string {
	return filepath.Join(filepath.Dir(path), baseDir, filepath.Base(path))
}

// cacheBase is what a host's base file holds, by the sum of each thread's
// bytes: the threads themselves are not kept a second time.
type cacheBase struct {
	path string
	sums map[string][sha256.Size]byte
	size int // the threads' bytes
}

func newCacheBase(path string, raw map[string]*threadDoc) *cacheBase {
	b := &cacheBase{path: path, sums: make(map[string][sha256.Size]byte, len(raw))}
	for id, d := range raw {
		b.sums[id] = d.hash()
		b.size += len(d.b)
	}
	return b
}

// diff is what a host's file must hold beside the base: the threads that
// differ from it, their size, and the ones that are gone.
func (b *cacheBase) diff(raw map[string]*threadDoc) (changed map[string]json.RawMessage, size int, gone []string) {
	changed = map[string]json.RawMessage{}
	for id, d := range raw {
		if sum, ok := b.sums[id]; !ok || sum != d.hash() {
			changed[id] = d.b
			size += len(d.b)
		}
	}
	for id := range b.sums {
		if raw[id] == nil {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	return changed, size, gone
}

func rawOf(raw map[string]*threadDoc) (map[string]json.RawMessage, int) {
	out, n := make(map[string]json.RawMessage, len(raw)), 0
	for id, d := range raw {
		out[id] = d.b
		n += len(d.b)
	}
	return out, n
}

func docsOf(raw map[string]json.RawMessage) map[string]*threadDoc {
	out := make(map[string]*threadDoc, len(raw))
	for _, b := range raw {
		if id, d := newThreadDoc(b); d != nil {
			out[id] = d
		}
	}
	return out
}

// restore loads a host's cached state: offline since the front last saw it,
// until the link comes up.
func (f *Front) restore(l *link) {
	path := f.cachePath(l)
	b, err := os.ReadFile(path)
	if err != nil {
		path = f.legacyCachePath(l)
		if b, err = os.ReadFile(path); err != nil {
			return
		}
	}
	var c cacheFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&c); err != nil {
		f.opt.Logf("front: cache %s: %v", l.key(), err)
		return
	}
	if c.Raw != nil {
		l.raw = docsOf(c.Raw)
	}
	if c.Split {
		l.raw = f.restoreBase(l, basePath(path), l.raw, c.Gone)
	}
	l.projects = c.Projects
	if c.Settings != nil {
		l.settings = c.Settings
	}
	l.setEnv(c.Env)
	l.since = c.Since
	if c.Online {
		l.since = c.SavedAt
	}
	l.online, l.err = false, "not reached since the front started"
	f.opt.Logf("front: host %s from the cache (%d threads, offline since %s)", l.name(), len(l.raw), l.since.Local().Format("15:04"))
}

// restoreBase reads the base at path and lays the changed threads over it. A
// stop between the two writes of a save leaves a base newer than the host's
// file, so the higher rev of a thread wins, as in take. Without a readable
// base the changed threads are what is left, until the host answers.
func (f *Front) restoreBase(l *link, path string, changed map[string]*threadDoc, gone []string) map[string]*threadDoc {
	var raw map[string]json.RawMessage
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	if err != nil {
		f.opt.Logf("front: cache %s: its settled threads could not be read: %v", l.key(), err)
		return changed
	}
	docs := docsOf(raw)
	l.settled = newCacheBase(path, docs)
	for _, id := range gone {
		delete(docs, id)
	}
	for id, d := range changed {
		if old := docs[id]; old == nil || d.rev >= old.rev {
			docs[id] = d
		}
	}
	return docs
}

// saveDirty writes the cache of every host that changed, at most every
// saveGap per host.
func (f *Front) saveDirty() { f.save(time.Now(), false) }

// save writes the cache of each host whose state changed since its last
// write. Unless force, a host written less than saveGap ago waits for a
// later call (it stays dirty).
func (f *Front) save(now time.Time, force bool) {
	if f.opt.CacheDir == "" {
		return
	}
	type job struct {
		l            *link
		path, legacy string
		b            []byte
		base         []byte     // the base to write first, or nil
		was          *cacheBase // the base file this save leaves unused, or nil
	}
	var jobs []job
	f.mu.Lock()
	for _, l := range f.all() {
		idleDue := l.online && now.Sub(l.savedAt) >= saveIdle
		if (!l.dirty && !idleDue) || (!force && now.Sub(l.savedAt) < saveGap) {
			continue
		}
		c := cacheFile{Name: l.name(), Online: l.online, Since: l.since,
			Projects: l.projects, Env: l.env, Settings: l.settings}
		// the sum covers the small parts as JSON and
		// each thread's own sum, taken once per version of it, so an
		// unchanged host costs a hash of sums, not of its threads.
		head, err := json.Marshal(c)
		if err != nil {
			f.opt.Logf("front: cache %s: %v", l.key(), err)
			l.dirty = false
			continue
		}
		l.dirty = false
		sum := cacheSum(head, l.raw)
		if sum == l.savedSum && !idleDue {
			continue // nothing the file holds changed
		}
		c.SavedAt = now
		id := f.idOfLocked(l)
		j := job{l: l, path: f.cachePathFor(l, id)}
		next, base := l.settled, []byte(nil)
		raw, size := rawOf(l.raw)
		if c.Raw = raw; size < splitMin {
			next = nil
		} else {
			c.Split = true
			at, fresh := basePath(j.path), true
			if next != nil && next.path == at {
				changed, n, gone := next.diff(l.raw)
				if n <= next.size/baseShare {
					c.Raw, c.Gone, fresh = changed, gone, false
				}
			}
			if fresh {
				if base, err = json.Marshal(raw); err != nil {
					continue
				}
				next, c.Raw = newCacheBase(at, l.raw), map[string]json.RawMessage{}
			}
		}
		b, err := json.Marshal(c)
		if err != nil {
			continue
		}
		if l.settled != nil && (next == nil || next.path != l.settled.path) {
			j.was = l.settled
		}
		j.b, j.base, l.settled = b, base, next
		l.savedSum, l.savedAt = sum, now
		if id != "" {
			j.legacy = f.legacyCachePath(l) // moved to the id's file
		}
		jobs = append(jobs, j)
	}
	f.mu.Unlock()
	if len(jobs) == 0 {
		return
	}
	failed := func(j job, err error) {
		f.opt.Logf("front: cache: %v", err)
		f.mu.Lock()
		// written again on a later call, the base too: what is on disk is
		// not known now.
		j.l.dirty, j.l.savedSum, j.l.settled = true, [sha256.Size]byte{}, nil
		f.mu.Unlock()
	}
	if err := os.MkdirAll(f.opt.CacheDir, 0o700); err != nil {
		for _, j := range jobs {
			failed(j, err)
		}
		return
	}
	for _, j := range jobs {
		// The base first: the host's file of before still reads right over it.
		if j.base != nil {
			at := basePath(j.path)
			if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
				failed(j, err)
				continue
			}
			if err := fsutil.WriteAtomic(at, j.base, 0o600); err != nil {
				failed(j, err)
				continue
			}
		}
		if err := fsutil.WriteAtomic(j.path, j.b, 0o600); err != nil {
			failed(j, err)
			continue
		}
		if j.legacy != "" && j.legacy != j.path {
			os.Remove(j.legacy)
		}
		if j.was != nil {
			os.Remove(j.was.path)
		}
	}
}

// cacheSum is what a host's cache file holds, without encoding its threads.
func cacheSum(head []byte, raw map[string]*threadDoc) [sha256.Size]byte {
	ids := make([]string, 0, len(raw))
	for id := range raw {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	h.Write(head)
	var n [8]byte
	for _, id := range ids {
		binary.BigEndian.PutUint64(n[:], uint64(len(id)))
		h.Write(n[:])
		h.Write([]byte(id))
		sum := raw[id].hash()
		h.Write(sum[:])
	}
	var out [sha256.Size]byte
	h.Sum(out[:0])
	return out
}
