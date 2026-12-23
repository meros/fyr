// V0.message-links-threads: thread ids and same-origin thread URLs in messages and cards, resolved to the thread's
// human-readable title and its ref. Pure: no DOM, no Preact, no network.

import { ref, type HostId } from "../../state/hostid.ts";
import { urlFor } from "../../app/nav.ts";

/** Bare host thread id (`t_52bd1a870500fe40`, `t_mapperf`, `t_1`) or qualified ref (`F7QK-2M9X/t_52bd1a870500fe40`). */
const BARE_ID = "t_(?:[A-Za-z0-9][A-Za-z0-9_-]{0,62}[A-Za-z0-9]|[A-Za-z0-9])";
const HOST_PREFIX = "[A-Za-z0-9][A-Za-z0-9-]{2,63}\\/";
const EXACT_REF = new RegExp(`^(?:${HOST_PREFIX})?${BARE_ID}$`);

/** Word-bounded candidate refs inside running prose. Avoids identifiers like `foo_t_1`, paths like `src/t_1.ts`,
 *  property accesses like `t_1.title`, and query values like `id=t_1`. */
const INLINE_REFS = new RegExp(
  `(?<![A-Za-z0-9_./=-])(?:${HOST_PREFIX})?${BARE_ID}(?![A-Za-z0-9_-]|\\.[A-Za-z])`,
  "g",
);

/** Reads `s` as a bare or host-qualified thread id, or null when the whole string is not one. */
export function threadRef(s: string): string | null {
  const t = s.trim();
  if (!t || t.length > 130) return null;
  return EXACT_REF.test(t) ? t : null;
}

/** Extracts a thread ref from a relative (`/?open=t_...`, `?open=t_...`) or same-origin Fyr thread URL. */
export function threadUrlRef(href: string, origin: string): string | null {
  const h = href.trim();
  if (!h || !h.includes("open=")) return null;
  let u: URL;
  try {
    if (h.startsWith("/?") || h.startsWith("?")) u = new URL(h, origin || "http://localhost");
    else if (/^https?:\/\//i.test(h)) {
      u = new URL(h);
      if (origin && u.origin !== origin) return null;
    } else return null;
  } catch {
    return null;
  }
  if (u.pathname !== "/" && u.pathname !== "") return null;
  const open = u.searchParams.get("open");
  return open ? threadRef(open) : null;
}

/** Reads a link target or code span as a candidate thread ref: a bare/qualified id, or a Fyr thread URL. */
export function threadHref(href: string, origin: string): string | null {
  const h = href.trim();
  if (!h) return null;
  let raw = h;
  try {
    raw = decodeURIComponent(h);
  } catch {
    /* not percent-encoded: as written */
  }
  return threadRef(raw) ?? threadUrlRef(h, origin);
}

export type ThreadTextPart = { kind: "text"; text: string } | { kind: "thread"; raw: string; text: string };

/** Splits running text into plain segments and candidate thread refs. */
export function splitThreadRefs(text: string): ThreadTextPart[] {
  if (!text || !text.includes("t_")) return text ? [{ kind: "text", text }] : [];
  const out: ThreadTextPart[] = [];
  let at = 0;
  INLINE_REFS.lastIndex = 0;
  for (let m = INLINE_REFS.exec(text); m; m = INLINE_REFS.exec(text)) {
    if (m.index > at) out.push({ kind: "text", text: text.slice(at, m.index) });
    out.push({ kind: "thread", raw: m[0], text: m[0] });
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push({ kind: "text", text: text.slice(at) });
  return out;
}

export interface ResolvedThread {
  /** Store key (ref) to pass to openThread. */
  id: string;
  /** Human-readable title ("Untitled thread" when the thread exists without a title yet). */
  title: string;
}

/** Resolves a candidate bare or qualified thread ref against `titles` (`id -> title`). Prefers `host` on a bare id,
 *  then falls back to a unique match across all hosts (Decision 0031 C12: ambiguous bare ids stay unlinked). */
export function resolveThreadLink(raw: string, titles: Record<string, string>, host?: HostId): ResolvedThread | null {
  const id = raw.trim();
  if (!id) return null;
  if (Object.prototype.hasOwnProperty.call(titles, id)) {
    return { id, title: titles[id] || "Untitled thread" };
  }
  if (!id.includes("/")) {
    if (host) {
      const local = ref(host, id);
      if (Object.prototype.hasOwnProperty.call(titles, local)) {
        return { id: local, title: titles[local] || "Untitled thread" };
      }
    }
    const suffix = "/" + id;
    let hit: string | null = null;
    for (const k in titles) {
      if (!Object.prototype.hasOwnProperty.call(titles, k)) continue;
      if (k.endsWith(suffix)) {
        if (hit !== null) return null;
        hit = k;
      }
    }
    if (hit !== null) return { id: hit, title: titles[hit] || "Untitled thread" };
  }
  return null;
}

/** Replaces every known thread id in plain text with its human-readable title (for labels inside `<button>` where
 *  nested links are invalid HTML). */
export function humanizeThreads(text: string, titles: Record<string, string>, host?: HostId, unknown?: string): string {
  if (!text || !text.includes("t_")) return text;
  let changed = false;
  const parts = splitThreadRefs(text).map((p) => {
    if (p.kind !== "thread") return p.text;
    const hit = resolveThreadLink(p.raw, titles, host);
    if (!hit && unknown === undefined) return p.text;
    changed = true;
    return hit ? hit.title : unknown!;
  });
  return changed ? parts.join("") : text;
}

/** In-app URL for a thread ref, keeping any active URL flags (such as `mock`). */
export function threadUrl(id: string, search = typeof location !== "undefined" ? location.search : ""): string {
  return urlFor({ screen: { name: "thread", id }, sheet: null }, search);
}
