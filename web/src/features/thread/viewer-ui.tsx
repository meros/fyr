// V0.viewer-zoom: what every full-screen viewer shares, on desktop and phone: the bar (title, count, zoom, its own
// buttons, Close), the pan and zoom of an image or a page, the zoom keys, and the zoom of an HTML page in a sandboxed
// frame. A page zooms the way a browser zooms one: it keeps its layout and is drawn larger, never laid out narrower.

import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { FIT, ZOOM_STEPS, clampView, frameSizeMatches, frameToStage, stepZoom, toggleView, wheelFactor, zoomAt, type Point, type Size, type View } from "../../ui/zoom.ts";
import { CloseIcon } from "../../ui/Glyphs.tsx";

/** The zoom part of a viewer's bar. */
export interface ZoomControl {
  /** what the middle button says, "100 %" */
  label: string;
  canIn: boolean;
  canOut: boolean;
  /** away from the start (fit, or a text's normal size): the phone shows the middle button only then */
  zoomed: boolean;
  zoomIn(): void;
  zoomOut(): void;
  /** back to fit (or the normal size) */
  reset(): void;
}

/**
 * The bar over every viewer. On a touch screen −/+ are left out and the zoom shows only while zoomed, as a button that
 * goes back: the fingers pinch, and the bar keeps its room for the title (chrome.css, pointer: coarse).
 */
export function ViewerBar({ title, count, zoom, onClose, children }: { title: ComponentChildren; count?: string; zoom?: ZoomControl | null; onClose(): void; children?: ComponentChildren }) {
  return (
    <div class="vw-bar pv-fh">
      <span class="pv-ft">{title}</span>
      {count && <span class="pv-fn">{count}</span>}
      {zoom && (
        <span class={`vw-zoom${zoom.zoomed ? " zoomed" : ""}`}>
          <button class="fz-out" aria-label="Zoom out" title="Zoom out (−)" disabled={!zoom.canOut} onClick={zoom.zoomOut}>
            −
          </button>
          <button class="fz-reset" title="Back to fit (0)" aria-label={`Zoom ${zoom.label}. Back to fit`} onClick={zoom.reset}>
            {zoom.label}
          </button>
          <button class="fz-in" aria-label="Zoom in" title="Zoom in (+)" disabled={!zoom.canIn} onClick={zoom.zoomIn}>
            +
          </button>
        </span>
      )}
      {children}
      <button class="pv-x fz-x" aria-label="Close" title="Close (Esc)" onClick={onClose}>
        <CloseIcon />
      </button>
    </div>
  );
}

/** + / = zoom in, − out, 0 back, with or without Ctrl or ⌘, while `on`: the browser's own zoom keys zoom the viewer. */
export function useZoomKeys(on: boolean, zoom: ZoomControl | null | undefined) {
  const ref = useRef(zoom);
  ref.current = zoom;
  useEffect(() => {
    if (!on) return;
    const onKey = (e: KeyboardEvent) => {
      const z = ref.current;
      const t = e.target as HTMLElement | null;
      if (!z || e.altKey || (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable))) return;
      if (e.key === "+" || e.key === "=") z.zoomIn();
      else if (e.key === "-") z.zoomOut();
      else if (e.key === "0") z.reset();
      else return;
      e.preventDefault();
      e.stopImmediatePropagation();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [on]);
}

/**
 * Pan and zoom of content drawn fitted and centred in `stage`; `fitted` gives its size at fit for a stage size.
 * Points are in stage coordinates. A pinch is given its fingers in any one space that does not move with the content.
 */
export function usePanZoom(stage: { current: HTMLElement | null }, fitted: (st: Size) => Size) {
  const [view, setState] = useState<View>(FIT);
  const ref = useRef<View>(FIT);
  const pinch = useRef<{ d0: number; m0: Point; c0: Point; v0: View } | null>(null);
  const set = (v: View) => {
    ref.current = v;
    setState(v);
  };
  const geom = () => {
    const r = stage.current?.getBoundingClientRect();
    const st = { width: r?.width || 1, height: r?.height || 1 };
    return { st, fit: fitted(st), left: r?.left ?? 0, top: r?.top ?? 0 };
  };
  const centre = (g = geom()): Point => ({ x: g.st.width / 2, y: g.st.height / 2 });
  const api = {
    view,
    ref,
    geom,
    set,
    reset: () => set(FIT),
    zoomBy(factor: number, pt?: Point) {
      const g = geom();
      set(zoomAt(ref.current, factor, pt ?? centre(g), g.st, g.fit));
    },
    toggle(pt: Point, naturalWidth: number) {
      const g = geom();
      set(toggleView(ref.current, pt, g.st, g.fit, naturalWidth));
    },
    wheel(deltaY: number, deltaMode: number, ctrl: boolean, pt: Point) {
      api.zoomBy(wheelFactor(deltaY, deltaMode, ctrl), pt);
    },
    /** Move by (dx, dy); returns what the edges kept it from moving. */
    pan(dx: number, dy: number): Point {
      const g = geom();
      const want = { ...ref.current, x: ref.current.x + dx, y: ref.current.y + dy };
      const got = clampView(want, g.st, g.fit);
      set(got);
      return { x: want.x - got.x, y: want.y - got.y };
    },
    /** A pinch starts about `anchor` (stage), with fingers `a` and `b`. */
    pinchStart(anchor: Point, a: Point, b: Point) {
      pinch.current = { d0: Math.hypot(a.x - b.x, a.y - b.y), m0: anchor, c0: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, v0: ref.current };
    },
    pinchMove(a: Point, b: Point) {
      const p = pinch.current;
      if (!p || p.d0 <= 0) return;
      const g = geom();
      const z = zoomAt(p.v0, Math.hypot(a.x - b.x, a.y - b.y) / p.d0, p.m0, g.st, g.fit);
      set(clampView({ ...z, x: z.x + (a.x + b.x) / 2 - p.c0.x, y: z.y + (a.y + b.y) / 2 - p.c0.y }, g.st, g.fit));
    },
    pinchEnd() {
      pinch.current = null;
    },
    /** The bar's zoom, with `label` from the scale (an image says its own pixels' share, a page its zoom). */
    control(label: string): ZoomControl {
      const s = ref.current.scale;
      return {
        label,
        canIn: s < ZOOM_STEPS[ZOOM_STEPS.length - 1] - 1e-3,
        canOut: s > 1 + 1e-3,
        zoomed: s > 1 + 1e-3,
        zoomIn: () => api.zoomBy(stepZoom(ref.current.scale, 1) / ref.current.scale),
        zoomOut: () => api.zoomBy(stepZoom(ref.current.scale, -1) / ref.current.scale),
        reset: () => set(FIT),
      };
    },
  };
  return api;
}

/** A message from the zoom script in a page (web/viewbridge/zoom.html), or null. Only the frame's own window counts. */
type ZoomIn =
  | { t: "ready" }
  | { t: "state"; on: boolean; size?: Size }
  | { t: "pinch"; start: boolean; client: [Point, Point]; screen: [Point, Point] }
  | { t: "end" }
  | { t: "pan"; dx: number; dy: number; x: number; y: number }
  | { t: "wheel"; dy: number; m: number; x: number; y: number }
  | { t: "dbl"; x: number; y: number }
  | { t: "key"; k: "in" | "out" | "reset" | "esc" };

const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);

export function zoomMessage(source: unknown, frame: unknown, data: unknown): ZoomIn | null {
  if (!frame || source !== frame || !data || typeof data !== "object") return null;
  const d = data as Record<string, unknown>;
  if (d.fyrZoom !== 1) return null;
  switch (d.t) {
    case "ready":
    case "end":
      return { t: d.t };
    case "state": {
      const sized = typeof d.w === "number" && Number.isFinite(d.w) && typeof d.h === "number" && Number.isFinite(d.h);
      return sized ? { t: "state", on: d.on === true, size: { width: d.w as number, height: d.h as number } } : { t: "state", on: d.on === true };
    }
    case "pinch": {
      const p = Array.isArray(d.p) ? (d.p as unknown[]) : [];
      if (p.length !== 2) return null;
      const q = p.map((x) => (Array.isArray(x) ? (x as unknown[]).map(num) : [0, 0, 0, 0]));
      return { t: "pinch", start: !!d.start, client: [{ x: q[0][0], y: q[0][1] }, { x: q[1][0], y: q[1][1] }], screen: [{ x: q[0][2], y: q[0][3] }, { x: q[1][2], y: q[1][3] }] };
    }
    case "pan":
      return { t: "pan", dx: num(d.dx), dy: num(d.dy), x: num(d.x), y: num(d.y) };
    case "wheel":
      return { t: "wheel", dy: num(d.dy), m: num(d.m), x: num(d.x), y: num(d.y) };
    case "dbl":
      return { t: "dbl", x: num(d.x), y: num(d.y) };
    case "key":
      return d.k === "in" || d.k === "out" || d.k === "reset" || d.k === "esc" ? { t: "key", k: d.k } : null;
  }
  return null;
}

/**
 * V0.viewer-zoom: an HTML page in a frame zooms while `on` (full screen). The frame keeps the stage's size, so the page
 * keeps its layout, and is scaled and moved; the page's zoom script (served with every sandboxed page) tells the viewer
 * about pinches, pans when zoomed, ctrl+wheel (a trackpad pinch), double taps and the zoom keys inside the page, which
 * the viewer cannot see itself. A pan past the zoomed page's edge scrolls the page. `onEsc`: Escape inside the page;
 * `page`: a new value starts at fit.
 */
export function useFrameZoom(frame: { current: HTMLIFrameElement | null }, stage: { current: HTMLElement | null }, on: boolean, onEsc: () => void, page = "") {
  const pz = usePanZoom(stage, (st) => st);
  const zoomed = pz.view.scale > 1 + 1e-3;
  const escRef = useRef(onEsc);
  escRef.current = onEsc;
  const pzRef = useRef(pz);
  pzRef.current = pz;
  const tell = () => frame.current?.contentWindow?.postMessage({ fyrZoom: 1, t: "state", on, zoomed: pzRef.current.ref.current.scale > 1 + 1e-3 }, "*");
  const tellRef = useRef(tell);
  tellRef.current = tell;

  useEffect(() => {
    if (!on) {
      pzRef.current.reset();
      setPageOn(false);
    }
    tell();
  }, [on, zoomed]); // eslint-disable-line react-hooks/exhaustive-deps
  // another page in the same viewer (the next document) starts at fit
  useEffect(() => pzRef.current.reset(), [page]);

  // The page's script says it is there once it runs (before or after full screen); every other message counts only
  // while on.
  const [ready, setReady] = useState(false);
  // what the page last said it has from the viewer: on, once it got the viewer's word that it zooms
  const [pageOn, setPageOn] = useState(false);
  const onRef = useRef(on);
  onRef.current = on;
  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      const m = zoomMessage(e.source, frame.current?.contentWindow, e.data);
      if (!m) return;
      if (m.t === "ready") {
        setReady(true);
        setPageOn(false);
        tellRef.current();
        return;
      }
      if (m.t === "state") {
        const fr = frame.current;
        const sized = !m.on || !fr || frameSizeMatches(m.size, { width: fr.clientWidth, height: fr.clientHeight });
        setPageOn(m.on && sized);
        return;
      }
      if (!onRef.current) return;
      const z = pzRef.current;
      const g = z.geom();
      const at = (x: number, y: number) => frameToStage({ x, y }, z.ref.current, g.st);
      switch (m.t) {
        case "pinch":
          // The anchor from where the fingers are on the page; the spread and the move from the screen, which does
          // not move with the page (the page's own coordinates do, under the fingers, as it zooms).
          if (m.start) {
            const a = at(m.client[0].x, m.client[0].y);
            const b = at(m.client[1].x, m.client[1].y);
            z.pinchStart({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, m.screen[0], m.screen[1]);
          } else z.pinchMove(m.screen[0], m.screen[1]);
          break;
        case "end":
          z.pinchEnd();
          break;
        case "pan": {
          const s = z.ref.current.scale;
          const left = z.pan(m.dx, m.dy);
          if (Math.abs(left.x) + Math.abs(left.y) > 0.5) frame.current?.contentWindow?.postMessage({ fyrZoom: 1, t: "scroll", dx: -left.x / s, dy: -left.y / s, x: m.x, y: m.y }, "*");
          break;
        }
        case "wheel":
          z.wheel(m.dy, m.m, true, at(m.x, m.y));
          break;
        case "dbl":
          z.toggle(at(m.x, m.y), 0);
          break;
        case "key":
          if (m.k === "esc") escRef.current();
          else if (m.k === "reset") z.reset();
          else z.zoomBy(stepZoom(z.ref.current.scale, m.k === "in" ? 1 : -1) / z.ref.current.scale);
          break;
      }
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const v = pz.view;
  return {
    view: v,
    control: pz.control(`${Math.round(v.scale * 100)} %`),
    /** the frame's style while on: the stage's size, scaled about its centre */
    style: { width: "100%", height: "100%", transform: `translate(${v.x}px, ${v.y}px) scale(${v.scale})`, transformOrigin: "50% 50%" } as Record<string, string>,
    /** the frame's data-zoom: "ready" once the page's zoom script has run, "on" once the page has the viewer's word
     *  that it zooms (full screen) and has committed a frame at the full-screen size (V0.viewer-zoom-commit), so a
     *  pinch or ctrl+wheel routes to the page and zooms from then on. Only a sign for the tests and the inspector:
     *  nothing waits on it. */
    ready: on && pageOn ? "on" : ready ? "ready" : undefined,
    /** tell a page that (re)loaded whether it zooms */
    onLoad: () => tellRef.current(),
  };
}
