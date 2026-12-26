# V0.front-cache-split: the front's cache writes the threads that changed, not all of them

→ 3.17, V0.54 (2) (the front's cache), V0.front-raw-threads, V0.126 (the smoke test). *Amends what the cache files hold and what the smoke test's database copy holds. Nothing the owner sees changes.*

**Why.** Writing wears and slows a laptop's disk, and saves in the owner's other programs wait behind it. On a host with about 2,400 threads, nearly all settled, the front's cache of that host was one 18 MB file, written whole every 30 s while any thread worked: about 2 GB an hour, and nearly all of what `fyrd` itself wrote between updates. In a minute, one or two threads (some 45 KB) had changed. The database was not the cause: about 1 to 2 MB a minute.

(1) **Two files.** The base, `<data>/front/threads/<hostId>.json`, holds the threads as they were when it was written. The host's file, `<data>/front/<hostId>.json`, holds the rest of the state, the threads that differ from the base and the ids of those that are gone. Only the host's file is written every 30 s. *Amended by V0.front-cache-gap: every 2 min.* The base is written again when the changed threads pass an eighth of it. A host with less than 256 KB of threads keeps one file.

(2) **What a crash costs is as before:** at most the last 30 s of a cache that the host fills again when it answers. Both files are replaced atomically, the base first. A stop between the two leaves a newer base under an older host's file, so the higher rev of a thread wins. A lost base costs the settled threads of a host that is offline, until it answers.

(3) **The check for a change** hashes each version of a thread once, not every thread at every check.

(4) **The smoke test's copy.** An update wrote the whole database twice: once to go back to, and once for the new build's smoke test. The event log is nearly all of it and the smoke test does not read it, so its copy (`SmokeCopy`) now has the schema, every record and the newest 5,000 events. The copy to go back to is still the whole database. *Amended by V0.predb-on-format: that copy is made only when the format changes.*

**Going back to an older build** is safe: it reads the host's file, shows only the changed threads of a host that is offline, and writes the whole file again.
