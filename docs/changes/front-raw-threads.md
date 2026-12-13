# V0.front-raw-threads: the front keeps each thread as the JSON the host sent

→ V0.54 (the front's cache), #22 (when the cache is written), V0.181 (a stalled host's state), V0.fyrd-pprof. *Amends how the front holds a host's threads in memory and how it decides to write its cache; nothing the front serves changes.*

(1) **Why.** The front held every thread of every host as decoded JSON (`map[string]map[string]any`). On a host with 1,631 threads (almost all settled), that copy took 58 MB of heap for 20 MB of JSON. Each cache save while a host was dirty encoded all of it twice, once for the sum that tells whether anything changed and once for the file: about 214 ms, up to every 30 s. Each reconnect and each stall probe also decoded the host's whole `/api/state` into maps.

(2) **What.** A thread is a `threadDoc` (`internal/front/threaddoc.go`): the bytes the host sent, its rev and its `attention.state`. `/api/state` is read with its thread list left as JSON (`decodeState`). The offline answers (`cachedState`, `cachedThread`) send the kept bytes. A push decodes the one thread it compares or sends. The cache file's format is unchanged (`raw` holds the same JSON) and old files load.

(3) **The cache sum.** The sum that skips an unchanged write covers the small parts as JSON and each thread's bytes (`cacheSum`), not their decoded encoding. A thread's bytes can change without a new rev (attention recomputed on the host's tick), so the sum hashes the bytes, not the rev. A rev that is not an integer reads as 0 and the thread stays.

(4) **Measured** on that host's cache file: the threads take 21.4 MB of heap (was 58.2 MB). A save that writes takes 53 ms (was 214 ms); a save that finds nothing changed takes 10 ms (was 214 ms).

Tests: `internal/front/threaddoc_test.go`; the front's existing tests use the new type.
