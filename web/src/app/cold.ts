// V0.cold-threads-client: a cold thread (settled more than 7 days ago) comes from its host as its row only. The thread
// the owner opens is read whole (GET /api/threads/{id}) and kept here, in memory only: never in the store, never in
// IndexedDB, never saved with the host's state. A newer DTO from the stream (a thaw) is not cold and wins by itself.

import { useEffect, useMemo, useState } from "preact/hooks";
import type { Api } from "../api/index.ts";
import { decodeThread } from "../api/decode.ts";
import { asHostId, type HostId } from "../state/hostid.ts";
import type { Thread } from "../state/types/thread.ts";

/** How many whole cold threads stay in memory; the oldest read goes first. */
export const COLD_KEEP = 16;

const whole = new Map<string, Thread>();
const reading = new Map<string, Promise<Thread | null>>();

/** One read per host, thread and rev: a newer rev of the row is another thread to read. */
export const coldKey = (host: string, id: string, rev: number | undefined) => `${host}\u0000${id}\u0000${rev ?? 0}`;

/** The whole thread read for this row, if one was. */
export function wholeOf(t: Thread): Thread | undefined {
  return whole.get(coldKey(t.hostId, t.id, t.rev));
}

/** Reads the whole thread once per key; a failed read is forgotten, so the next open tries again. */
export function readWhole(api: Pick<Api, "thread">, host: HostId, id: string, rev: number | undefined): Promise<Thread | null> {
  const key = coldKey(host, id, rev);
  const had = whole.get(key);
  if (had) return Promise.resolve(had);
  let p = reading.get(key);
  if (!p) {
    p = api.thread(host, id).then(
      (dto) => {
        reading.delete(key);
        if (!dto) return null;
        const t = decodeThread(dto, host);
        whole.delete(key);
        whole.set(key, t);
        while (whole.size > COLD_KEEP) whole.delete(whole.keys().next().value!);
        return t;
      },
      () => (reading.delete(key), null),
    );
    reading.set(key, p);
  }
  return p;
}

/** Tests: forget every whole thread. */
export function forgetWhole(): void {
  whole.clear();
  reading.clear();
}

/** The thread the pane draws: the row itself unless it is cold; a cold row's whole thread once read, the row (title,
 *  state, PR) while it loads or when it cannot be read. Called only for the thread the owner opened. */
export function useWholeThread(api: Pick<Api, "thread">, t: Thread | undefined): Thread | undefined {
  const host = t?.cold ? asHostId(t.hostId) : null;
  const id = t?.id ?? "";
  const rev = t?.rev;
  const [, setRead] = useState(0);
  useEffect(() => {
    if (!host || !id) return;
    let live = true;
    void readWhole(api, host, id, rev).then((w) => live && w && setRead((n) => n + 1));
    return () => {
      live = false;
    };
  }, [api, host, id, rev]);
  const w = host ? whole.get(coldKey(host, id, rev)) : undefined;
  const offline = t?.hostOffline;
  // The row's id (the composer and the strips are keyed by it, so they stay mounted when the whole thread arrives) and
  // whether its host answers now; the whole thread was read while it did.
  return useMemo(() => (t && w ? { ...w, id: t.id, hostId: t.hostId, hostOffline: offline } : t), [t, w, offline]);
}
