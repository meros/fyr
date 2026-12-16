# V0.relink-refetch: a host stream the front makes again refetches the open timeline

→ SPEC V0.38 (the device's copy and the refetch after a reconnect), V0.event-store, V0.stream-liveness.

The front follows each host's stream and relays its events to the browser. When the host drops the front as a slow subscriber (a busy turn with several subagents streaming), or the link blips, the front subscribes again at once and reloads the host's state. The events sent in between never reached the front, and the browser's own stream stayed live, so nothing refetched them: an open thread kept a hole in its timeline. A long turn showed its last tool as still running, and the final report after it never appeared; the device's copy kept the hole after a reload too.

The front already gives the host a new `since` each time it loads the host's state. The client now reads a new `since` on a host that was online and still is (`relinkedHosts`) as that gap: each loaded timeline of that host gets a resume point at its newest seq, as a drop of the browser's own stream does, and the open one is fetched again from there (`Store.resync`). A host that went offline and came back is the snapshot reload's, as before.

`a host the front relinked to refetches that host's loaded timelines` (web/test/store.test.ts) checks it.
