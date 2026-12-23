// V0.delivery-row: what a thread delivered and where, on its row and in its details (delivery.ts says the words). A
// thread id links to that thread, a file path to the file (the host's file viewer), a URL to the page, a server on
// the thread's host through the forward: the rules of a message's links (V0.message-links-threads, -files,
// V0.forwarded-ports).

import { useContext, useRef } from "preact/hooks";
import type { Delivery, Thread } from "../../state/types/thread.ts";
import { useApi } from "../../api/api-context.ts";
import { ThreadTitlesContext } from "./thread-context.ts";
import { ThreadLink } from "./thread-links-ui.tsx";
import { openFileLink, useFileLinks } from "./file-view-ui.tsx";
import { localUrl } from "./filelinks.ts";
import { deliveryLine, deliveryWait, rowDelivery, type DeliveryLink } from "./delivery.ts";

/** The delivery's words, with its link. `link` false: plain text (the phone's row, where a tap opens the row). */
export function DeliveryText({ t, d, link = true }: { t: Thread; d: Delivery; link?: boolean }) {
  const l = deliveryLine(d, t.runs);
  return (
    <>
      {l.lead}
      {l.link && <DeliveryRef t={t} to={l.link} link={link} />}
    </>
  );
}

function DeliveryRef({ t, to, link }: { t: Thread; to: DeliveryLink; link: boolean }) {
  const titles = useContext(ThreadTitlesContext);
  if (to.kind === "thread") return link ? <ThreadLink raw={to.id} host={t.hostId} /> : <>{titles[to.id] || to.id}</>;
  if (!link) return <>{to.name}</>;
  if (to.kind === "file") return <DeliveryFile t={t} path={to.path} name={to.name} />;
  return <DeliveryUrl t={t} href={to.href} name={to.name} />;
}

/** A file the work wrote: a link once its host says the file is there, as a path in a message becomes one. */
function DeliveryFile({ t, path, name }: { t: Thread; path: string; name: string }) {
  const api = useApi();
  const box = useRef<HTMLSpanElement>(null);
  const html = `md-path:${path}`; // the render key useFileLinks watches; it only looks for "md-path" in it
  useFileLinks(box, html, t.hostId, t.id);
  const open = (e: Event) => openFileLink(e, t.hostId, t.id, api.fileUrl);
  return (
    <span ref={box} class="dlvf" onClick={open} onKeyDown={open}>
      <code class="md-path" data-path={path} title={path}>
        {name}
      </code>
    </span>
  );
}

/** A page it sent to: a new tab, or a server on the thread's host through the forward (V0.forwarded-ports). */
function DeliveryUrl({ t, href, name }: { t: Thread; href: string; name: string }) {
  const api = useApi();
  const loc = localUrl(href);
  const to = loc && t.hostId ? api.forwardUrl(t.hostId, t.id, loc.port, loc.rest) : href;
  return (
    <a class="tlink" href={to} target="_blank" rel="noopener noreferrer" title={href} onClick={(e) => e.stopPropagation()}>
      {name}
    </a>
  );
}

/** The row's delivery slot when the thread has no PR or change: what it delivered, and for an auto delivery what Fyr
 *  waits for before it settles the thread ("settles once read"), quiet, never a Your move cause. */
export function DeliveryChip({ t, link }: { t: Thread; link: boolean }) {
  const d = rowDelivery(t);
  if (!d) return null;
  const wait = deliveryWait(t);
  const l = deliveryLine(d, t.runs);
  const title = wait ? `${l.title} · ${wait}` : l.title;
  return (
    <span class={`pr dlv${wait ? " wait" : ""}`} title={title}>
      <DeliveryText t={t} d={d} link={link} />
      {wait && <span class="dlvw"> · {wait}</span>}
    </span>
  );
}

/** True when the row's delivery slot has something to show. */
export const hasDelivery = (t: Thread) => !!rowDelivery(t);
