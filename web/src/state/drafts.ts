// SPEC 0.5 V0.29: what the owner typed in a thread's composer survives a new
// message, a card that opens, a screen change and a reload (a deploy reloads
// the page). One draft per thread; sending clears it.
import { useLayoutEffect, useState } from "preact/hooks";
import { browserStorage } from "./prefs.ts";

export interface KV {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
  removeItem(k: string): void;
}

const PREFIX = "fyr.draft.";

/** V0.client-refs: a draft is kept under its thread's ref (`<hostId>/<id>`), so one thread id on two hosts is two drafts. */
export function draftStore(storage: KV | null) {
  const mem = new Map<string, string>();
  const watchers = new Map<string, Set<(text: string) => void>>();
  return {
    get(id: string): string {
      if (mem.has(id)) return mem.get(id)!;
      try {
        const v = storage?.getItem(PREFIX + id);
        return v ?? "";
      } catch {
        return "";
      }
    },
    set(id: string, text: string) {
      if (text) mem.set(id, text);
      else mem.delete(id);
      try {
        if (text) storage?.setItem(PREFIX + id, text);
        else storage?.removeItem(PREFIX + id);
      } catch {
        /* private mode or full: the memory copy still keeps it this session */
      }
      watchers.get(id)?.forEach((f) => f(text));
    },
    /** Tells `f` each new text of the draft, until the returned function is called. */
    watch(id: string, f: (text: string) => void): () => void {
      const set = watchers.get(id) ?? new Set();
      watchers.set(id, set.add(f));
      return () => {
        set.delete(f);
        if (!set.size && watchers.get(id) === set) watchers.delete(id);
      };
    },
  };
}

const drafts = draftStore(browserStorage());

/** V0.no-interrupt (2): the owner is writing a message in this thread: the phone's composer has the focus, or holds a draft. */
export function writingIn(threadId: string): boolean {
  const a = typeof document === "undefined" ? null : document.activeElement;
  return !!a?.closest?.(".m-cmp") || drafts.get(threadId).trim() !== "";
}

/** The draft as it is now, whichever composer wrote it. */
export const draftNow = (threadId: string): string => drafts.get(threadId);

/** The composer text of one thread, kept outside the component. Every composer of the thread shows the same text: a
 *  send that ends after its composer was replaced empties the one on screen too (V0.send-once (2)). */
export function useDraft(threadId: string): [string, (t: string) => void] {
  const [text, setLocal] = useState(() => drafts.get(threadId));
  useLayoutEffect(() => {
    setLocal(drafts.get(threadId)); // a change between the first render and now
    return drafts.watch(threadId, setLocal);
  }, [threadId]);
  return [text, (t) => drafts.set(threadId, t)];
}
