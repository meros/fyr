// Preview cards in the log, the full-screen viewer and the filmstrip (SPEC 0.5 V0.19, V0.47, V0.165).

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { reducedMotion } from "../../ui/motion-ui.tsx";
import { previewsOf } from "./conversation.ts";
import { bringBackFilmstrip, filmstripView, previewsLabel, setFilmstripHidden, setFilmstripOpen, showsPreviewsChip, takeReveal, useFilmstrip } from "./filmstrip.ts";
import type { HostId } from "../../state/hostid.ts";
import type { FyrEvent } from "../../state/types/events.ts";
import { downloadUrl } from "./attach.ts";
import { FRAME_ALLOW, filmstrip, frameHeight, type PreviewCard } from "./previews.ts";
import { bridgeMessage } from "./view.ts";
import { requestFullscreen, useLayer } from "../../ui/fullscreen.ts";
import { doubleTap, type Point, type Tap } from "../../ui/zoom.ts";
import { StlView } from "./stl-view.tsx";
import { ViewerBar, useFrameZoom, usePanZoom, useZoomKeys } from "./viewer-ui.tsx";
import { useFront } from "../../app/front.ts";
import { Chevron, CloseIcon } from "../../ui/Glyphs.tsx";

/** An image the viewer shows: a preview card's, or an attachment the owner sent (V0.165). */
export interface ViewerImage {
  key: string;
  src: string;
  title: string;
  caption?: string;
  /** the file's name, for a source that carries none (V0.download-assets) */
  name?: string;
  /** V0.attachment-doc-preview: a document the viewer shows in a frame (the browser's own PDF reader; HTML sandboxed);
   *  V0.stl-preview: "stl", a 3D model it draws itself */
  frame?: "pdf" | "html" | "stl";
  /** the file's size when known (V0.stl-preview: a model too large to read is offered as a download) */
  size?: number;
}
/** One open viewer at a time: the images it can swipe between and the one on screen. */
type Open = { items: ViewerImage[]; at: number } | null;
let setOpenGlobal: ((o: Open) => void) | null = null;

/** Open the viewer on `items[at]`, full screen where the browser can (call it inside the press). */
export function openImages(items: ViewerImage[], at: number) {
  if (!items[at]) return;
  requestFullscreen(document.documentElement);
  setOpenGlobal?.({ items, at });
}

function cardImages(all: PreviewCard[]): ViewerImage[] {
  return all
    .filter((x) => x.kind === "image")
    .sort((a, b) => a.seq - b.seq)
    .map((c) => ({ key: `pv-${c.seq}`, src: c.src, title: c.title, caption: c.caption }));
}

function openCard(card: PreviewCard, all: PreviewCard[]) {
  const items = cardImages(all.some((x) => x.seq === card.seq) ? all : [...all, card]);
  openImages(items, items.findIndex((x) => x.key === `pv-${card.seq}`));
}

function previewDomId(seq: number): string {
  return `pv-${seq}`;
}

/** V0.download-assets: Download, on an image's card, in the viewer and on a sent file. A link, so the browser saves
 *  it the way it saves any file (the phone's share sheet or Downloads, the desktop's Downloads). */
export function DownloadLink({ src, name, cls }: { src: string; name?: string; cls: string }) {
  if (!src) return null;
  return (
    <a class={cls} href={downloadUrl(src)} download={name ?? ""} aria-label="Download" title="Download" onPointerDown={(e) => e.stopPropagation()}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 4v11" />
        <path d="m7 10.5 5 5 5-5" />
        <path d="M5 20h14" />
      </svg>
    </a>
  );
}

/** A markdown image in a message (`.md-img`) opens in the viewer on a press (V0.download-assets), where it zooms
 *  and has Download. Put on the element that holds the rendered markdown. */
export function openMarkdownImage(e: MouseEvent) {
  const t = e.target as HTMLElement | null;
  if (!(t instanceof HTMLImageElement) || !t.classList.contains("md-img")) return;
  const src = t.getAttribute("src") ?? "";
  if (src) openImages([{ key: src, src, title: t.alt }], 0);
}

/** The Full screen button of every preview card and the live view (V0.165). */
export function FsButton({ onPress }: { onPress(): void }) {
  return (
    <button class="pv-fs" aria-label="Full screen" title="Full screen" onClick={onPress}>
      ⛶
    </button>
  );
}

/** How long a frame back from full screen takes no pointer: past the browser's own way out, which gives no last event. */
const INPUT_REST_MS = 300;

/**
 * V0.fullscreen-press-routing: Chrome (seen in 159) sometimes keeps sending clicks by the full-screen layout after the
 * frame went back to its card, although it draws the thread: a press on a visible button did nothing until the frame
 * moved. A repaint does not help; a change of the area where the frame takes input does. So once full screen ended, the
 * frame takes no pointer for a moment and then takes it again. Nothing moves and nothing is drawn differently.
 */
function useInputAreaResent(on: boolean, frame: { current: HTMLIFrameElement | null }) {
  const was = useRef(false);
  useLayoutEffect(() => {
    const el = frame.current;
    const left = was.current && !on;
    was.current = on;
    if (!left || !el) return;
    el.style.pointerEvents = "none";
    let timer = 0;
    // Counted from the last sign of the way out: the browser's full screen gone, then the window back at its size.
    const arm = () => {
      clearTimeout(timer);
      if (!document.fullscreenElement) timer = window.setTimeout(stop, INPUT_REST_MS);
    };
    const stop = () => {
      clearTimeout(timer);
      document.removeEventListener("fullscreenchange", arm);
      window.removeEventListener("resize", arm);
      el.style.pointerEvents = "";
    };
    document.addEventListener("fullscreenchange", arm);
    window.addEventListener("resize", arm);
    arm();
    return stop;
  }, [on, frame]);
}

/**
 * V0.165: an HTML page (a preview or the live view) full screen in place: the same frame, so it does not reload and
 * the live view's bridge keeps working. V0.viewer-zoom: it zooms as a browser zooms a page (pinch, ctrl+wheel, double
 * tap, the keys and the bar's buttons), keeping its layout; `stage` is the frame's wrapper (.fzw).
 */
export function useFrameFullscreen(box: { current: HTMLElement | null }, frame: { current: HTMLIFrameElement | null }, stage: { current: HTMLElement | null }) {
  const [on, setOn] = useState(false);
  const leave = useLayer(on, () => setOn(false));
  useInputAreaResent(on, frame);
  const leaveRef = useRef(leave);
  leaveRef.current = leave;
  const z = useFrameZoom(frame, stage, on, () => leaveRef.current());
  useZoomKeys(on, z.control);
  const enter = () => {
    requestFullscreen(box.current);
    setOn(true);
  };
  const frameStyle = (inline?: Record<string, string>) => (on ? z.style : inline);
  return { on, enter, leave, zoom: z.control, frameStyle, onFrameLoad: z.onLoad, zoomReady: z.ready };
}

/** The bar over a full-screen page: the viewers' one bar (V0.viewer-zoom). */
export function FsBar({ title, fs }: { title: string; fs: ReturnType<typeof useFrameFullscreen> }) {
  return <ViewerBar title={title} zoom={fs.zoom} onClose={fs.leave} />;
}

export function PreviewCardView({ card, all }: { card: PreviewCard; all: PreviewCard[] }) {
  const [expanded, setExpanded] = useState(false);
  const [reported, setReported] = useState(0);
  const [width, setWidth] = useState(0);
  const box = useRef<HTMLElement>(null);
  const frame = useRef<HTMLIFrameElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const html = card.kind === "html";
  const fs = useFrameFullscreen(box, frame, stage);

  // V0.47: 16:10 of the card's width until the page reports its own height (ui/notifications/size-changed).
  useLayoutEffect(() => {
    const el = box.current;
    if (!html || !el) return;
    const measure = () => setWidth(el.clientWidth);
    measure();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    return () => ro?.disconnect();
  }, [html]);
  useEffect(() => {
    if (!html) return;
    const on = (e: MessageEvent) => {
      const m = bridgeMessage(e.source, frame.current?.contentWindow, e.data);
      if (m?.kind === "size") setReported(m.height);
    };
    window.addEventListener("message", on);
    return () => window.removeEventListener("message", on);
  }, [html]);

  const h = frameHeight(card.height, expanded, reported, width);
  const title = card.title || (html ? "Preview" : "Screenshot");
  return (
    <figure class={`pv ${card.kind}${fs.on ? " isfs" : ""}`} id={previewDomId(card.seq)} ref={box}>
      {fs.on ? (
        <FsBar key="bar" title={title} fs={fs} />
      ) : (
        <figcaption key="head" class="pv-h">
          <span class="pv-t">{title}</span>
          {!html && card.width > 0 && (
            <span class="pv-sz">
              {card.width} × {card.height}
            </span>
          )}
          {!html && <DownloadLink cls="pv-dl pv-cdl" src={card.src} name={card.title} />}
          <FsButton onPress={() => (html ? fs.enter() : openCard(card, all))} />
        </figcaption>
      )}
      {card.kind === "image" ? (
        <button class="pv-img" onClick={() => openCard(card, all)} aria-label={`Open ${card.title || "screenshot"} full screen`}>
          <img src={card.src} alt={card.title} loading="lazy" decoding="async" width={card.width || undefined} height={card.height || undefined} />
        </button>
      ) : (
        <>
          {/* keyed: the header's swap with the bar must never take this wrapper, or the frame reloads */}
          <div key="frame" class="fzw" ref={stage}>
            <iframe
              ref={frame}
              class="pv-frame"
              src={card.src}
              sandbox="allow-scripts"
              allow={FRAME_ALLOW}
              allowFullScreen
              loading="lazy"
              title={title}
              style={fs.frameStyle({ height: `${h}px` })}
              data-zoom={fs.zoomReady}
              onLoad={fs.onFrameLoad}
            />
          </div>
          {!fs.on && frameHeight(card.height, true, reported, width) > frameHeight(card.height, false, reported, width) && (
            <button key="more" class="pv-more" onClick={() => setExpanded(!expanded)}>
              {expanded ? "Show less" : "Show all"}
            </button>
          )}
        </>
      )}
      {!fs.on && (card.caption || card.url) && (
        <div class="pv-c">
          {card.caption && <span class="prose">{card.caption}</span>}
          {card.url && (
            <a class="pv-url" href={card.url} target="_blank" rel="noopener noreferrer">
              {card.url}
            </a>
          )}
        </div>
      )}
    </figure>
  );
}

/**
 * Mounted once by the app: the image viewer (V0.19, V0.165). Fitted by default, never cut off; pinch, wheel or a
 * trackpad pinch zoom about the fingers or the pointer, a drag pans, a double tap or double click toggles fit and
 * 100 %; swipe or the arrow keys move between the images. Esc, Close and Back leave. V0.viewer-zoom: the bar is the
 * viewers' one bar, with the zoom buttons and keys; an HTML document zooms as a full-screen page does, a PDF in the
 * browser's own reader.
 */
export function PreviewViewer() {
  const [open, setOpen] = useState<Open>(null);
  const [natural, setNatural] = useState({ width: 0, height: 0 });
  const stage = useRef<HTMLDivElement>(null);
  const doc = useRef<HTMLIFrameElement>(null);
  const pointers = useRef(new Map<number, Point>());
  const gesture = useRef<{ p0: Point; last: Point; pinched: boolean; moved: boolean; scale0: number } | null>(null);
  const lastTap = useRef<Tap | null>(null);
  const lastPointer = useRef("mouse");
  const fitted = (st: { width: number; height: number }) => {
    if (!(natural.width > 0 && natural.height > 0)) return st;
    const f = Math.min(1, st.width / natural.width, st.height / natural.height);
    return { width: natural.width * f, height: natural.height * f };
  };
  const pz = usePanZoom(stage, fitted);
  const view = pz.view;

  const reset = () => {
    pz.reset();
    setNatural({ width: 0, height: 0 });
  };
  useEffect(() => {
    setOpenGlobal = (o) => {
      reset();
      setOpen(o);
    };
    return () => {
      setOpenGlobal = null;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const close = useLayer(!!open, () => setOpen(null));
  const c = open?.items[open.at];
  const docZoom = useFrameZoom(doc, stage, c?.frame === "html", close, c?.key);
  const fit = pz.geom().fit;
  const imageZoom = pz.control(`${Math.round((natural.width > 0 ? (view.scale * fit.width) / natural.width : view.scale) * 100)} %`);
  const zoom = !c ? null : c.frame === "html" ? docZoom.control : c.frame ? null : imageZoom;
  useZoomKeys(!!open, zoom);
  const go = (dir: 1 | -1) => {
    if (!open || !open.items[open.at + dir]) return;
    reset();
    setOpen({ ...open, at: open.at + dir });
  };
  /* eslint-disable react-hooks/exhaustive-deps -- go reads only open, which is listed; go itself is a new function each render */
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "ArrowRight") go(1);
      else if (e.key === "ArrowLeft") go(-1);
      else return;
      e.preventDefault();
      e.stopImmediatePropagation();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open]);
  /* eslint-enable react-hooks/exhaustive-deps */

  if (!open || !c) return null;

  const local = (e: { clientX: number; clientY: number }): Point => {
    const g = pz.geom();
    return { x: e.clientX - g.left, y: e.clientY - g.top };
  };
  const start = () => {
    const ps = [...pointers.current.values()];
    const was = gesture.current;
    if (ps.length >= 2) {
      const g = pz.geom();
      pz.pinchStart({ x: (ps[0].x + ps[1].x) / 2 - g.left, y: (ps[0].y + ps[1].y) / 2 - g.top }, ps[0], ps[1]);
    } else pz.pinchEnd();
    gesture.current = { p0: ps[0], last: ps[0], pinched: (was?.pinched ?? false) || ps.length >= 2, moved: was?.moved ?? false, scale0: was?.scale0 ?? pz.ref.current.scale };
  };
  const down = (e: PointerEvent) => {
    lastPointer.current = e.pointerType;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
    if (pointers.current.size === 0) gesture.current = null;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    start();
  };
  const move = (e: PointerEvent) => {
    if (!pointers.current.has(e.pointerId)) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const gs = gesture.current;
    if (!gs) return;
    const ps = [...pointers.current.values()];
    if (ps.length >= 2) {
      gs.moved = true;
      pz.pinchMove(ps[0], ps[1]);
    } else if (ps.length === 1) {
      if (Math.hypot(e.clientX - gs.p0.x, e.clientY - gs.p0.y) > 8) gs.moved = true;
      if (pz.ref.current.scale > 1) pz.pan(e.clientX - gs.last.x, e.clientY - gs.last.y);
      gs.last = { x: e.clientX, y: e.clientY };
    }
  };
  const up = (e: PointerEvent) => {
    if (!pointers.current.has(e.pointerId)) return;
    const gs = gesture.current;
    pointers.current.delete(e.pointerId);
    if (pointers.current.size > 0) {
      start(); // a finger lifted from a pinch: the other one pans on from here
      return;
    }
    gesture.current = null;
    pz.pinchEnd();
    if (!gs) return;
    const dx = e.clientX - gs.p0.x;
    const dy = e.clientY - gs.p0.y;
    if (!gs.pinched && gs.scale0 <= 1.01 && Math.abs(dx) > 60 && Math.abs(dx) > Math.abs(dy) * 1.5) {
      lastTap.current = null;
      go(dx < 0 ? 1 : -1);
      return;
    }
    // A double tap on touch (a phone sends no dependable dblclick with touch-action: none).
    if (e.pointerType !== "mouse" && !gs.moved && e.type === "pointerup") {
      const tap = { t: e.timeStamp, x: e.clientX, y: e.clientY };
      if (doubleTap(lastTap.current, tap)) {
        lastTap.current = null;
        pz.toggle(local(e), natural.width);
      } else lastTap.current = tap;
    }
  };
  const dbl = (e: MouseEvent) => {
    if (lastPointer.current !== "mouse") return;
    pz.toggle(local(e), natural.width);
  };
  const wheel = (e: WheelEvent) => {
    e.preventDefault();
    pz.wheel(e.deltaY, e.deltaMode, e.ctrlKey, local(e));
  };

  return (
    <div class="pv-full" role="dialog" aria-label={c.title || "Preview"}>
      <ViewerBar title={c.title} count={open.items.length > 1 ? `${open.at + 1} / ${open.items.length}` : undefined} zoom={zoom} onClose={close}>
        <DownloadLink cls="pv-dl pv-x" src={c.src} name={c.name ?? c.title} />
      </ViewerBar>
      <div
        class={`pv-stage${view.scale > 1 ? " zoomed" : ""}${c.frame ? " doc" : ""}`}
        ref={stage}
        data-scale={String(Math.round((c.frame === "html" ? docZoom.view.scale : view.scale) * 1000) / 1000)}
        // a document frame takes its own touches: its page's zoom script tells the viewer (V0.viewer-zoom)
        onPointerDown={c.frame ? undefined : down}
        onPointerMove={c.frame ? undefined : move}
        onPointerUp={c.frame ? undefined : up}
        onPointerCancel={c.frame ? undefined : up}
        onDblClick={c.frame ? undefined : dbl}
        onWheel={c.frame ? undefined : wheel}
      >
        {c.frame === "stl" ? (
          <StlView key={c.key} src={c.src} size={c.size} />
        ) : c.frame ? (
          <iframe
            key={c.key}
            ref={doc}
            class="pv-doc"
            src={c.src}
            title={c.title}
            // HTML runs without Fyr's origin (the response is sandboxed too); the PDF reader needs none of it
            sandbox={c.frame === "html" ? "allow-scripts allow-popups allow-forms" : undefined}
            allow={c.frame === "html" ? FRAME_ALLOW : undefined}
            style={c.frame === "html" ? docZoom.style : undefined}
            onLoad={c.frame === "html" ? docZoom.onLoad : undefined}
            data-zoom={c.frame === "html" ? docZoom.ready : undefined}
          />
        ) : (
          <img
            key={c.key}
            src={c.src}
            alt={c.title}
            draggable={false}
            onLoad={(e) => {
              const i = e.currentTarget as HTMLImageElement;
              setNatural({ width: i.naturalWidth, height: i.naturalHeight });
            }}
            style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})` }}
          />
        )}
        {open.at > 0 && (
          <button class="pv-nav l" aria-label="Previous preview" onPointerDown={(e) => e.stopPropagation()} onClick={() => go(-1)}>
            <Chevron back size={20} />
          </button>
        )}
        {open.at < open.items.length - 1 && (
          <button class="pv-nav r" aria-label="Next preview" onPointerDown={(e) => e.stopPropagation()} onClick={() => go(1)}>
            <Chevron size={20} />
          </button>
        )}
      </div>
      {c.caption && <div class="pv-fc prose">{c.caption}</div>}
    </div>
  );
}

/**
 * The thread's previews, newest first; a tap scrolls to the card. V0.filmstrip-fold: on both fronts one "N previews"
 * line until a press opens it, with a × that hides it for this thread on this device (the header's PreviewsChip
 * brings it back). The phone (useFront) only sizes it for a finger: the line and the × are 44 px there, 28 px on the desktop.
 */
export function Filmstrip({ cards, threadRef }: { cards: PreviewCard[]; threadRef: string }) {
  const { phone } = useFront();
  const { hidden, open } = useFilmstrip(threadRef);
  const root = useRef<HTMLDivElement>(null);
  const view = filmstripView(cards.length, hidden, open);
  useEffect(() => {
    if (view === "open" && takeReveal(threadRef)) root.current?.scrollIntoView({ block: "nearest" });
  });
  if (view === "none" || view === "hidden") return null;
  const list = filmstrip(cards);
  return (
    <div ref={root} class={`fs${phone ? " phone" : ""}${open ? " open" : ""}`}>
      <div class="fs-line">
        <button class="fs-sum" onClick={() => setFilmstripOpen(threadRef, !open)} aria-expanded={open}>
          <span class="ell">{previewsLabel(list.length)}</span>
          <span class={`chev${open ? " open" : ""}`} aria-hidden="true"><Chevron /></span>
        </button>
        <button class="fs-x" aria-label="Hide previews" title="Hide previews in this thread (the previews chip in the header brings them back)" onClick={() => setFilmstripHidden(threadRef, true)}>
          <CloseIcon />
        </button>
      </div>
      {open && (
        <div class="fs-row">
          {list.map((c) => (
            <button
              key={c.seq}
              class={`fs-item ${c.kind}`}
              title={c.title}
              onClick={() => document.getElementById(previewDomId(c.seq))?.scrollIntoView({ block: "center", behavior: reducedMotion() ? "auto" : "smooth" })}
            >
              {c.kind === "image" ? <img src={c.src} alt="" loading="lazy" /> : <span class="fs-html">HTML</span>}
              <span class="fs-t">{c.title || (c.kind === "html" ? "Preview" : "Screenshot")}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** V0.filmstrip-fold, V0.quiet-header: how many previews the owner hid with the filmstrip; 0 while it shows. */
export function useHiddenPreviews(threadRef: string, host: HostId | undefined, events: FyrEvent[] | undefined): number {
  const api = useApi();
  const { hidden } = useFilmstrip(threadRef);
  const count = useMemo(() => (hidden ? previewsOf(events ?? [], host, api).length : 0), [api, hidden, events, host]);
  return showsPreviewsChip(count, hidden) ? count : 0;
}

/**
 * V0.filmstrip-fold: the header chip that brings a hidden filmstrip back, with the thread's preview count; absent while
 * the strip shows. A press shows the strip open in the conversation (`onShow` moves there). The phone's chip sits in a
 * 44 px button, as the folder chip beside it; the desktop's is the 24 px chip.
 */
export function PreviewsChip({ threadRef, host, events, onShow }: { threadRef: string; host?: HostId; events: FyrEvent[] | undefined; onShow(): void }) {
  const { phone } = useFront();
  const count = useHiddenPreviews(threadRef, host, events);
  if (!count) return null;
  const label = previewsLabel(count);
  const press = () => {
    bringBackFilmstrip(threadRef);
    onShow();
  };
  return (
    <button type="button" class={phone ? "m-pjb m-pvbtn" : "chip pvc"} aria-label={`${label} hidden. Show them`} title={phone ? undefined : "Show the previews again"} onClick={press}>
      {phone ? <span class="m-chip pvc">{label}</span> : <span>{label}</span>}
    </button>
  );
}
