// V0.message-links-threads: activates known Fyr thread ids in rendered markdown and renders plain-text thread refs
// as human-readable links that open the thread in-app on desktop and phone.

import { useContext, useLayoutEffect } from "preact/hooks";
import type { HostId } from "../../state/hostid.ts";
import { HostContext, ThreadTitlesContext, useDirectory } from "./thread-context.ts";
import { humanizeThreads, resolveThreadLink, splitThreadRefs, threadUrl } from "./threadlinks.ts";

/** Turns marked thread candidates (`.md-thread`, markdown.ts) inside `box` into human-readable links for every
 *  thread known to the client. Runs in `useLayoutEffect` so known ids never flash raw before paint, and updates live
 *  when a thread is renamed or auto-titled. */
export function useThreadLinks(box: { current: HTMLElement | null }, html: string, host?: HostId): void {
  const titles = useContext(ThreadTitlesContext);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !html.includes("md-thread")) return;
    for (const n of el.querySelectorAll<HTMLElement>(".md-thread[data-thread]")) {
      const raw = n.dataset.thread ?? "";
      const hit = resolveThreadLink(raw, titles, host);
      if (hit) {
        if (n.dataset.threadKeep !== "1") {
          if (n.dataset.threadRaw === undefined) n.dataset.threadRaw = n.textContent ?? "";
          n.textContent = hit.title;
        }
        n.classList.add("on");
        n.dataset.threadRef = hit.id;
        n.title = `Open thread “${hit.title}”`;
        if (n.tagName === "A") {
          (n as HTMLAnchorElement).href = threadUrl(hit.id);
          n.removeAttribute("target");
          n.removeAttribute("rel");
        } else {
          n.setAttribute("role", "link");
          n.tabIndex = 0;
        }
      } else if (n.classList.contains("on")) {
        n.classList.remove("on");
        delete n.dataset.threadRef;
        n.removeAttribute("title");
        if (n.tagName !== "A") {
          n.removeAttribute("role");
          n.removeAttribute("tabindex");
        }
        if (n.dataset.threadKeep !== "1" && n.dataset.threadRaw !== undefined) {
          n.textContent = n.dataset.threadRaw;
        }
      }
    }
  }, [box, html, host, titles]);
}

/** A press (or Enter) on a marked thread link opens that thread. Put on the element that holds rendered markdown. */
export function openThreadLink(e: Event, openThread: (id: string) => void): void {
  if (e instanceof KeyboardEvent && e.key !== "Enter") return;
  const el = (e.target as Element | null)?.closest?.(".md-thread.on") as HTMLElement | null;
  const id = el?.dataset.threadRef;
  if (!el || !id) return;
  if (e instanceof MouseEvent && (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0)) {
    if (el.tagName !== "A" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      e.stopPropagation();
      window.open(threadUrl(id), "_blank", "noopener");
    }
    return;
  }
  e.preventDefault();
  e.stopPropagation();
  openThread(id);
}

/** A single thread id rendered as a human-readable link to that thread (falls back to raw text if unknown). */
export function ThreadLink({ raw, host, class: cls }: { raw: string; host?: HostId; class?: string }) {
  const dir = useDirectory();
  const titles = useContext(ThreadTitlesContext);
  const ctxHost = useContext(HostContext);
  const hit = resolveThreadLink(raw, titles, host ?? ctxHost);
  if (!hit) return <>{raw}</>;
  const href = threadUrl(hit.id);
  return (
    <a
      class={cls ? `tlink ${cls}` : "tlink"}
      href={href}
      data-thread-ref={hit.id}
      title={`Open thread “${hit.title}”`}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
        e.preventDefault();
        e.stopPropagation();
        dir.openThread(hit.id);
      }}
    >
      {hit.title}
    </a>
  );
}

/** Plain text with any known Fyr thread ids replaced by human-readable links. */
export function ThreadText({ text, host }: { text: string; host?: HostId }) {
  const dir = useDirectory();
  const titles = useContext(ThreadTitlesContext);
  const ctxHost = useContext(HostContext);
  if (!text || !text.includes("t_")) return <>{text}</>;
  const h = host ?? ctxHost;
  const parts = splitThreadRefs(text);
  return (
    <>
      {parts.map((p, i) => {
        if (p.kind !== "thread") return p.text;
        const hit = resolveThreadLink(p.raw, titles, h);
        if (!hit) return p.text;
        return (
          <a
            key={i}
            class="tlink"
            href={threadUrl(hit.id)}
            data-thread-ref={hit.id}
            title={`Open thread “${hit.title}”`}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
              e.preventDefault();
              e.stopPropagation();
              dir.openThread(hit.id);
            }}
          >
            {hit.title}
          </a>
        );
      })}
    </>
  );
}

/** Human-readable plain text for labels inside `<button>` (where nested links are invalid HTML). */
export function HumanizedThreads({ text, host, unknown }: { text: string; host?: HostId; /** V0.owner-words: what stands for an id this device has no title for; the id itself without it */ unknown?: string }) {
  const titles = useContext(ThreadTitlesContext);
  const ctxHost = useContext(HostContext);
  return <>{humanizeThreads(text, titles, host ?? ctxHost, unknown)}</>;
}
