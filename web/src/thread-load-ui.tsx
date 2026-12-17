// V0.thread-load-header: the thread header's CPU and memory meters, one component on both fronts. The figures come from
// the load every client polls (load-ui.tsx), so they move in place with each poll; the ten-minute sparklines come from
// the thread's host (GET /api/threads/{id}/load), read when the header opens and every 15 s while it shows. A press
// (never a hover: the phone has none) opens the processes in the thread's cgroup: a card under the meters on the
// desktop, a bottom sheet on the phone (as the folder chip: a card under a header that is 390 px wide had no room). The
// breakdown is read while it is open, every 5 s; nothing here ever opens, focuses or moves by itself.

import { useEffect, useRef, useState } from "preact/hooks";
import { createPortal } from "preact/compat";
import { isAway } from "./away.ts";
import { useApi } from "./api-context.ts";
import { HoverCard, usePopoverDismiss } from "./card-ui.tsx";
import type { HostId } from "./hostid.ts";
import { refreshLoad, useLoad } from "./load-ui.tsx";
import { entryText, threadEntry } from "./heavy-queue.ts";
import { HeavyEntryCard } from "./heavy-queue-ui.tsx";
import { BottomSheet } from "./motion-ui.tsx";
import { headerMeters, procRows, procsEmpty, sparkLines, threadRow, type Meter, type ThreadLoadReply, type ThreadProcs } from "./thread-load.ts";

const HISTORY_MS = 15_000;
const PROCS_MS = 5_000;

function Spark({ m, w, h }: { m: Meter; w: number; h: number }) {
  return (
    <svg class="tlm-spark" width={w} height={h} viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true">
      {sparkLines(m.spark, w, h, m.max).map((pts) => (
        <polyline points={pts} />
      ))}
    </svg>
  );
}

// V0.idle-cpu-away: the history is not read while the owner is away (the window has no focus); the next tick after the
// focus comes back reads it.
const visible = () => typeof document === "undefined" || (document.visibilityState !== "hidden" && !isAway());

export function ThreadMeters({ t, phone }: { t: { id: string; hostId: HostId; title?: string }; phone?: boolean }) {
  const api = useApi();
  const row = threadRow(useLoad(), t.id);
  const [hist, setHist] = useState<{ id: string; r: ThreadLoadReply } | null>(null);
  const [open, setOpen] = useState(false);
  const [procs, setProcs] = useState<{ id: string; p?: ThreadProcs; failed: boolean } | null>(null);
  const btnRef = useRef<HTMLButtonElement>(null);
  const popRef = useRef<HTMLDivElement>(null);
  usePopoverDismiss(open && !phone, [btnRef, popRef], () => setOpen(false));
  const read = !!row;
  useEffect(() => setOpen(false), [t.id]);
  useEffect(() => {
    if (!read) return;
    let live = true;
    const get = () => {
      if (!visible()) return;
      void api.threadLoad(t.hostId, t.id).then((r) => {
        if (live && r.ok) setHist({ id: t.id, r: r.data });
      });
    };
    get();
    const iv = setInterval(get, HISTORY_MS);
    return () => {
      live = false;
      clearInterval(iv);
    };
  }, [api, t.id, t.hostId, read]);
  useEffect(() => {
    if (!open) return;
    let live = true;
    setProcs({ id: t.id, failed: false });
    const get = () => {
      void api.threadLoad(t.hostId, t.id, true).then((r) => {
        if (!live) return;
        if (r.ok) {
          setProcs({ id: t.id, p: r.data.procs ?? { supported: false, procs: [] }, failed: false });
          setHist({ id: t.id, r: r.data });
        } else setProcs((o) => ({ id: t.id, p: o?.p, failed: !o?.p }));
      });
    };
    get();
    const iv = setInterval(get, PROCS_MS);
    return () => {
      live = false;
      clearInterval(iv);
    };
  }, [api, open, t.id, t.hostId]);

  const m = headerMeters(row, hist?.id === t.id ? hist.r : null);
  if (!m) return null;
  const p = procs?.id === t.id ? procs : null;
  const empty = procsEmpty(p?.p, !!p?.failed);
  const rows = p?.p && !empty ? procRows(p.p) : [];
  const label = `CPU ${m.cpu.text}, memory ${m.mem.text}${m.mem.label.includes("peak") ? `, ${m.mem.label.replace("Memory · ", "")}` : ""}. Processes`;
  const body = (
    <div class={`tlpop${phone ? " phone" : ""}`}>
      <div class="tlp-r tlp-h">
        <span>Process</span>
        <span>CPU</span>
        <span>Memory</span>
      </div>
      {rows.map((r) => (
        <div class="tlp-r" title={r.command}>
          <span class="tlp-n">
            {r.name}
            {r.where && <small> · {r.where}</small>}
          </span>
          <span class={r.hot ? "hot" : undefined}>{r.cpu}</span>
          <span>{r.mem}</span>
        </div>
      ))}
      {empty && <p class="tlp-e">{empty}</p>}
      {rows.length > 0 && <p class="tlp-f">CPU in cores over the last seconds · memory is each process's share of RAM</p>}
    </div>
  );
  return (
    <>
      <button ref={btnRef} type="button" class={`tlm${phone ? " phone" : ""}`} aria-expanded={open} aria-label={label} onClick={() => setOpen((o) => !o)}>
        <span class={`tlm-m${m.cpu.hot ? " hot" : ""}`}>
          {!phone && <small>{m.cpu.label}</small>}
          <span class="tlm-v">
            {m.cpu.text}
            <Spark m={m.cpu} w={phone ? 28 : 50} h={phone ? 12 : 14} />
          </span>
        </span>
        <span class="tlm-m mem">
          {!phone && <small>{m.mem.label}</small>}
          <span class="tlm-v">
            {m.mem.text}
            <Spark m={m.mem} w={phone ? 28 : 50} h={phone ? 12 : 14} />
          </span>
        </span>
      </button>
      {open &&
        (phone ? (
          createPortal(
            <BottomSheet onClose={() => setOpen(false)} label={`Processes of ${t.title || "this thread"}`} cls="tlsheet" layer>
              <div class="tlsh">
                <b>{t.title || "This thread"}</b>
                <span>
                  {m.cpu.text} · {m.mem.text}
                  {m.mem.label.includes("peak") ? ` · ${m.mem.label.replace("Memory · ", "")}` : ""}
                </span>
              </div>
              {body}
            </BottomSheet>,
            btnRef.current?.closest(".m-app") ?? document.body,
          )
        ) : (
          <HoverCard at={() => btnRef.current?.getBoundingClientRect() ?? null} place="below" interactive popRef={popRef} onGone={() => setOpen(false)}>
            {body}
          </HoverCard>
        ))}
    </>
  );
}

/** V0.heavy-queue: the thread header's chip for its heavy job, one component on both fronts: the job's line ("Queued 2nd ·
 *  make test · ~3 min"); a press opens its card (desktop) or sheet (phone) with the reason and, while it waits, Run now
 *  and Cancel. Nothing opens by itself: a poll changes the chip's words in place and never moves the focus. */
export function ThreadHeavyChip({ t, phone }: { t: { id: string; title?: string }; phone?: boolean }) {
  const api = useApi();
  const found = threadEntry(useLoad(), t.id);
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  const popRef = useRef<HTMLDivElement>(null);
  usePopoverDismiss(open && !phone, [btnRef, popRef], () => setOpen(false));
  useEffect(() => setOpen(false), [t.id]);
  if (!found || found.entry.state === "unadmitted") return null;
  const { host, entry: e } = found;
  const at = Date.now();
  const line = entryText(e, at);
  const body = <HeavyEntryCard h={host} e={e} at={at} phone={phone} refresh={() => refreshLoad(api)} />;
  return (
    <>
      <button ref={btnRef} type="button" class={`hqc hq-${e.state}${phone ? " phone" : ""}`} aria-expanded={open} aria-label={`Heavy job: ${line}. Details`} title={phone ? undefined : line} onClick={() => setOpen((o) => !o)}>
        <span class="ell">{line}</span>
      </button>
      {open &&
        (phone ? (
          createPortal(
            <BottomSheet onClose={() => setOpen(false)} label={`Heavy job of ${t.title || "this thread"}`} cls="hqsheet" layer>
              <div class="tlsh">
                <b>{t.title || "This thread"}</b>
              </div>
              {body}
            </BottomSheet>,
            btnRef.current?.closest(".m-app") ?? document.body,
          )
        ) : (
          <HoverCard at={() => btnRef.current?.getBoundingClientRect() ?? null} place="below" interactive popRef={popRef} onGone={() => setOpen(false)}>
            {body}
          </HoverCard>
        ))}
    </>
  );
}
