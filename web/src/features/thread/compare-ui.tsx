// V0.merge-brief-compare: the full-screen compare viewer of a merge brief's before/after pairs, the same on desktop and
// phone. Five ways to see a change: side by side, a swipe line, one faded over the other, a blink in the same place,
// and the changed pixels marked with the areas to step through. One zoom and pan holds in every mode and both halves,
// so a mode change keeps the place the owner looks at. It opens only on the owner's press (U26) and takes no focus
// from anything outside it; its keys work only while it is open.
// The phone differs in size only (chrome.css, pointer: coarse): 44 px buttons and the tools wrap under the modes; a
// finger drags the swipe line, so pairs change by their tabs rather than a swipe of the picture.

import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { requestFullscreen, useLayer } from "../../ui/fullscreen.ts";
import { BLINK_SPEEDS, COMPARE_MODES, diffSummary, focusView, isCompareMode, pixelDiff, stepIndex, swipeAt, swipeFraction, type CompareMode, type PixelDiff, type Pixels } from "./image-compare.ts";
import { reducedMotion } from "../../ui/motion-ui.tsx";
import { storedGet, storedSet } from "../../state/prefs.ts";
import { cx } from "../../ui/index.ts";
import { ViewerBar, usePanZoom, useZoomKeys } from "./viewer-ui.tsx";
import { doubleTap, type Point, type Size, type Tap } from "../../ui/zoom.ts";

export interface CompareShot {
  src: string;
  title: string;
}
/** One pair the viewer compares: "desktop", "phone", or a screen's name. */
export interface ComparePair {
  name: string;
  before: CompareShot;
  after: CompareShot;
}

type Open = { pairs: ComparePair[]; at: number } | null;
let setOpenGlobal: ((o: Open) => void) | null = null;

const MODE_KEY = "fyr.compareMode";
const storedMode = (): CompareMode => {
  const m = storedGet(MODE_KEY);
  return isCompareMode(m) ? m : "swipe";
};

/** Open the compare viewer on `pairs[at]`, full screen where the browser can (call it inside the press). */
export function openCompare(pairs: ComparePair[], at: number) {
  if (!pairs[at]) return;
  requestFullscreen(document.documentElement);
  setOpenGlobal?.({ pairs, at });
}

const ZERO: Size = { width: 0, height: 0 };
/** The largest picture this page reads pixel by pixel (about 4000 × 4000); a larger pair is compared by eye only. */
const MAX_DIFF_PIXELS = 16e6;

type DiffState = { key: string; status: "working" } | { key: string; status: "done"; d: PixelDiff } | { key: string; status: "error"; why: string };
/** The last few differences, so a mode or pair change back is at once. */
const diffCache = new Map<string, DiffState>();

async function readPixels(src: string): Promise<Pixels> {
  const img = new Image();
  img.crossOrigin = "anonymous"; // same-origin sends its cookies as before; another origin must allow the read
  img.decoding = "async";
  img.src = src;
  await img.decode();
  const width = img.naturalWidth;
  const height = img.naturalHeight;
  const c = document.createElement("canvas");
  c.width = width;
  c.height = height;
  const g = c.getContext("2d", { willReadFrequently: true });
  if (!g) throw new Error("no canvas");
  g.drawImage(img, 0, 0);
  return { data: g.getImageData(0, 0, width, height).data, width, height };
}

async function computeDiff(p: ComparePair): Promise<DiffState> {
  const key = pairKey(p);
  try {
    const [b, a] = await Promise.all([readPixels(p.before.src), readPixels(p.after.src)]);
    if (Math.max(b.width, a.width) * Math.max(b.height, a.height) > MAX_DIFF_PIXELS) return { key, status: "error", why: "Too large to mark here; compare by eye" };
    return { key, status: "done", d: pixelDiff(b, a) };
  } catch {
    return { key, status: "error", why: "Fyr cannot read these pictures' pixels" };
  }
}

const pairKey = (p: ComparePair) => `${p.before.src}\n${p.after.src}`;

export function CompareViewer() {
  const [open, setOpen] = useState<Open>(null);
  const [mode, setModeState] = useState<CompareMode>(storedMode);
  const [line, setLine] = useState(0.5);
  const [fade, setFade] = useState(0.5);
  const [showBefore, setShowBefore] = useState(false);
  const [auto, setAuto] = useState(() => !reducedMotion());
  const [speed, setSpeed] = useState(1);
  const [nat, setNat] = useState<{ before: Size; after: Size }>({ before: ZERO, after: ZERO });
  const [diff, setDiff] = useState<DiffState | null>(null);
  const [focus, setFocus] = useState(-1);
  const [, setTick] = useState(0);
  const stage = useRef<HTMLDivElement>(null);
  const half = useRef<HTMLDivElement>(null); // the stage the zoom is measured on: the left half when side by side
  const canvas = useRef<HTMLCanvasElement>(null);
  const pointers = useRef(new Map<number, Point>());
  const gesture = useRef<{ p0: Point; last: Point; pinched: boolean; moved: boolean; swiping: boolean } | null>(null);
  const lastTap = useRef<Tap | null>(null);
  const lastPointer = useRef("mouse");

  const frame: Size = { width: Math.max(nat.before.width, nat.after.width), height: Math.max(nat.before.height, nat.after.height) };
  const fitted = (st: Size): Size => {
    if (!(frame.width > 0 && frame.height > 0)) return st;
    const f = Math.min(1, st.width / frame.width, st.height / frame.height);
    return { width: frame.width * f, height: frame.height * f };
  };
  const pz = usePanZoom(half, fitted);
  const view = pz.view;

  const setMode = (m: CompareMode) => {
    setModeState(m);
    storedSet(MODE_KEY, m);
  };
  const reset = () => {
    pz.reset();
    setNat({ before: ZERO, after: ZERO });
    setFocus(-1);
  };
  useEffect(() => {
    setOpenGlobal = (o) => {
      reset();
      setLine(0.5);
      setOpen(o);
    };
    return () => {
      setOpenGlobal = null;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const close = useLayer(!!open, () => setOpen(null));
  const pair = open?.pairs[open.at];
  const key = pair ? pairKey(pair) : "";
  const side = mode === "side";

  // The stage's size, so the frame and the swipe line follow a resize or a mode that splits it.
  useLayoutEffect(() => {
    const el = stage.current;
    if (!open || !el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => setTick((t) => t + 1));
    ro.observe(el);
    return () => ro.disconnect();
  }, [!!open]); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => setTick((t) => t + 1), [mode]);

  // The blink: before and after in turn, at the chosen speed, while the owner leaves it running.
  useEffect(() => {
    if (!open || mode !== "blink" || !auto) return;
    const id = setInterval(() => setShowBefore((b) => !b), BLINK_SPEEDS[speed]);
    return () => clearInterval(id);
  }, [!!open, mode, auto, speed]); // eslint-disable-line react-hooks/exhaustive-deps

  // The difference is read when the owner first asks for it, after the frame that says it is working.
  useEffect(() => {
    if (!open || !pair || mode !== "diff") return;
    const known = diffCache.get(key);
    if (known && known.status !== "working") {
      setDiff(known);
      return;
    }
    setDiff({ key, status: "working" });
    let live = true;
    const t = setTimeout(() => {
      void computeDiff(pair).then((s) => {
        diffCache.set(key, s);
        while (diffCache.size > 6) diffCache.delete(diffCache.keys().next().value as string);
        if (live) setDiff(s);
      });
    }, 30);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [!!open, key, mode]); // eslint-disable-line react-hooks/exhaustive-deps
  const d = diff?.key === key && diff.status === "done" ? diff.d : null;
  useLayoutEffect(() => {
    const c = canvas.current;
    if (!c || !d) return;
    c.width = d.width;
    c.height = d.height;
    c.getContext("2d")?.putImageData(new ImageData(new Uint8ClampedArray(d.mask), d.width, d.height), 0, 0);
  }, [d, mode]);

  const fit = pz.geom().fit;
  const zoom = pz.control(`${Math.round((frame.width > 0 ? (view.scale * fit.width) / frame.width : view.scale) * 100)} %`);
  useZoomKeys(!!open, zoom);

  const goPair = (dir: 1 | -1) => {
    if (!open || open.pairs.length < 2) return;
    reset();
    setOpen({ ...open, at: stepIndex(open.at, dir, open.pairs.length) });
  };
  const goChange = (dir: 1 | -1) => {
    if (!d || d.regions.length === 0) return;
    const i = stepIndex(focus, dir, d.regions.length);
    const g = pz.geom();
    setFocus(i);
    pz.set(focusView(d.regions[i], frame, g.st, g.fit));
  };
  const blinkNow = () => {
    setAuto(false);
    setShowBefore((b) => !b);
  };

  // The viewer's keys, only while it is open; a key in its own slider stays the slider's.
  const keys = useRef<(e: KeyboardEvent) => void>(() => {});
  keys.current = (e: KeyboardEvent) => {
    const t = e.target as HTMLElement | null;
    if (e.ctrlKey || e.metaKey || e.altKey || (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable))) return;
    const m = COMPARE_MODES[Number(e.key) - 1];
    const step = e.shiftKey ? 0.1 : 0.02;
    if (m && /^[1-5]$/.test(e.key)) setMode(m.mode);
    else if (e.key === " ") {
      if (mode !== "blink") setMode("blink");
      blinkNow();
    } else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      const dir = e.key === "ArrowRight" ? 1 : -1;
      if (mode === "swipe") setLine((l) => Math.min(1, Math.max(0, l + dir * step)));
      else if (mode === "onion") setFade((f) => Math.min(1, Math.max(0, f + dir * step * 5)));
      else if (mode === "diff" && d?.regions.length) goChange(dir);
      else goPair(dir);
    } else if (e.key === "]" || e.key === "[") goPair(e.key === "]" ? 1 : -1);
    else if ((e.key === "n" || e.key === "p") && mode === "diff") goChange(e.key === "n" ? 1 : -1);
    else return;
    e.preventDefault();
    e.stopImmediatePropagation();
  };
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => keys.current(e);
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [!!open]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!open || !pair) return null;

  const g = pz.geom();
  const halfOf = (clientX: number) => (side && clientX - g.left > g.st.width ? 1 : 0);
  const local = (e: { clientX: number; clientY: number }): Point => {
    const gap = (stage.current?.getBoundingClientRect().width ?? 0) - g.st.width * 2;
    const x = e.clientX - g.left;
    return { x: halfOf(e.clientX) ? x - g.st.width - gap : x, y: e.clientY - g.top };
  };
  const swipeTo = (clientX: number) => setLine(swipeAt(clientX - g.left, g.st.width));
  const lineX = line * g.st.width;

  const start = () => {
    const ps = [...pointers.current.values()];
    const was = gesture.current;
    if (ps.length >= 2) {
      pz.pinchStart({ x: (ps[0].x + ps[1].x) / 2 - g.left, y: (ps[0].y + ps[1].y) / 2 - g.top }, ps[0], ps[1]);
    } else pz.pinchEnd();
    gesture.current = { p0: ps[0], last: ps[0], pinched: (was?.pinched ?? false) || ps.length >= 2, moved: was?.moved ?? false, swiping: (was?.swiping ?? false) && ps.length < 2 };
  };
  const down = (e: PointerEvent) => {
    lastPointer.current = e.pointerType;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
    if (pointers.current.size === 0) gesture.current = null;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    start();
    // The swipe line follows a drag that starts on its handle, or anywhere while the picture is at fit.
    const onHandle = !!(e.target as HTMLElement).closest?.(".cmp-handle");
    if (mode === "swipe" && pointers.current.size === 1 && (onHandle || pz.ref.current.scale <= 1.01) && gesture.current) {
      gesture.current.swiping = true;
      swipeTo(e.clientX);
    }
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
      if (gs.swiping) swipeTo(e.clientX);
      else if (pz.ref.current.scale > 1) pz.pan(e.clientX - gs.last.x, e.clientY - gs.last.y);
      gs.last = { x: e.clientX, y: e.clientY };
    }
  };
  const up = (e: PointerEvent) => {
    if (!pointers.current.has(e.pointerId)) return;
    const gs = gesture.current;
    pointers.current.delete(e.pointerId);
    if (pointers.current.size > 0) {
      start();
      return;
    }
    gesture.current = null;
    pz.pinchEnd();
    if (!gs || gs.swiping) return;
    if (e.pointerType !== "mouse" && !gs.moved && e.type === "pointerup") {
      const tap = { t: e.timeStamp, x: e.clientX, y: e.clientY };
      if (doubleTap(lastTap.current, tap)) {
        lastTap.current = null;
        pz.toggle(local(e), frame.width);
      } else {
        lastTap.current = tap;
        if (mode === "blink") blinkNow(); // a tap on the blink shows the other picture
      }
    } else if (e.pointerType === "mouse" && !gs.moved && mode === "blink") blinkNow();
  };
  const dbl = (e: MouseEvent) => {
    if (lastPointer.current !== "mouse") return;
    pz.toggle(local(e), frame.width);
  };
  const wheel = (e: WheelEvent) => {
    e.preventDefault();
    pz.wheel(e.deltaY, e.deltaMode, e.ctrlKey, local(e));
  };

  // The frame holds both pictures at the top left of the larger one's size, fitted, then zoomed and moved.
  const frameStyle = {
    left: `${(g.st.width - fit.width) / 2}px`,
    top: `${(g.st.height - fit.height) / 2}px`,
    width: `${fit.width}px`,
    height: `${fit.height}px`,
    transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})`,
  };
  const shot = (which: "before" | "after", extra?: Record<string, string>) => {
    const s = pair[which];
    const n = nat[which];
    return (
      <img
        key={`${which}-${s.src}`}
        class={`cmp-img cmp-${which}`}
        src={s.src}
        alt={`${which}: ${s.title}`}
        draggable={false}
        onLoad={(e) => {
          const i = e.currentTarget as HTMLImageElement;
          setNat((x) => ({ ...x, [which]: { width: i.naturalWidth, height: i.naturalHeight } }));
        }}
        style={{
          width: frame.width > 0 && n.width > 0 ? `${(n.width / frame.width) * 100}%` : "100%",
          height: frame.height > 0 && n.height > 0 ? `${(n.height / frame.height) * 100}%` : "auto",
          ...extra,
        }}
      />
    );
  };
  const clip = swipeFraction(lineX, view, g.st, fit);
  const shown = showBefore ? "before" : "after";
  const blinkHidden = { visibility: "hidden" };

  const tag = (text: string, where: "l" | "r" | "c") => <span class={`cmp-tag ${where}`}>{text}</span>;

  const regionBoxes =
    d && frame.width > 0
      ? d.regions.map((r, i) => (
          <span
            key={i}
            class={cx("cmp-region", i === focus && "on")}
            style={{ left: `${(r.x / frame.width) * 100}%`, top: `${(r.y / frame.height) * 100}%`, width: `${(r.width / frame.width) * 100}%`, height: `${(r.height / frame.height) * 100}%` }}
          />
        ))
      : null;

  // With more than one pair their tabs name them, so the title does not.
  const title = `${open.pairs.length === 1 && pair.name ? `${pair.name} · ` : ""}Before → after`;
  return (
    <div class="pv-full cmp-full" role="dialog" aria-label={`Compare ${pair.name ? `${pair.name} ` : ""}before and after`} data-mode={mode}>
      <ViewerBar title={title} zoom={zoom} onClose={close}>
      {open.pairs.length > 1 && (
        <div class="cmp-pairs" role="group" aria-label="Pairs">
          {open.pairs.map((p, i) => (
            <button
              type="button"
              key={i}
              class={cx("cmp-pair", i === open.at && "on")}
              aria-pressed={i === open.at}
              title="Pair ([ ])"
              onClick={() => {
                if (i === open.at) return;
                reset();
                setOpen({ ...open, at: i });
              }}
            >
              {p.name || `Pair ${i + 1}`}
            </button>
          ))}
        </div>
      )}
      </ViewerBar>
      <div class="cmp-tools">
        <div class="cmp-modes" role="group" aria-label="How to compare">
          {COMPARE_MODES.map((m) => (
            <button type="button" key={m.mode} class={cx("cmp-mode", m.mode === mode && "on")} aria-pressed={m.mode === mode} title={m.title} onClick={() => setMode(m.mode)}>
              {m.label}
            </button>
          ))}
        </div>
        <div class="cmp-opt">
          {mode === "swipe" && <span class="cmp-hint">Drag the line · ← → move it</span>}
          {mode === "side" && <span class="cmp-hint">Zoom and pan move both</span>}
          {mode === "onion" && (
            <label class="cmp-fade">
              <span>Before</span>
              <input type="range" min={0} max={100} value={Math.round(fade * 100)} aria-label="How much of after shows" onInput={(e) => setFade(Number((e.currentTarget as HTMLInputElement).value) / 100)} />
              <span>After</span>
            </label>
          )}
          {mode === "blink" && (
            <>
              <button type="button" class={cx("cmp-btn cmp-which", showBefore && "before")} title="Show the other picture (Space)" onClick={blinkNow}>
                {showBefore ? "Before" : "After"}
              </button>
              <button type="button" class="cmp-btn cmp-auto" aria-pressed={auto} title={auto ? "Stop blinking" : "Blink by itself"} onClick={() => setAuto((a) => !a)}>
                {auto ? "❚❚ Pause" : "▶ Blink"}
              </button>
              <button type="button" class="cmp-btn cmp-speed" title="Blink speed" onClick={() => setSpeed((s) => (s + 1) % BLINK_SPEEDS.length)}>
                {BLINK_SPEEDS[speed] / 1000} s
              </button>
            </>
          )}
          {mode === "diff" && (
            <>
              <span class="cmp-sum" aria-live="polite">
                {diff?.key !== key || diff.status === "working" ? "Marking the changed pixels…" : diff.status === "error" ? diff.why : diffSummary(diff.d)}
              </span>
              {d && d.regions.length > 0 && (
                <span class="cmp-steps">
                  <button type="button" class="cmp-btn" aria-label="Previous change" title="Previous change (p)" onClick={() => goChange(-1)}>
                    ‹
                  </button>
                  <span class="cmp-at">{focus < 0 ? `${d.regions.length}` : `${focus + 1} / ${d.regions.length}`}</span>
                  <button type="button" class="cmp-btn" aria-label="Next change" title="Next change (n)" onClick={() => goChange(1)}>
                    ›
                  </button>
                </span>
              )}
            </>
          )}
        </div>
      </div>
      <div
        class={cx("pv-stage cmp-stage", view.scale > 1 && "zoomed", side && "split", mode === "swipe" && "swipe", mode === "blink" && "blink")}
        ref={stage}
        data-scale={String(Math.round(view.scale * 1000) / 1000)}
        onPointerDown={down}
        onPointerMove={move}
        onPointerUp={up}
        onPointerCancel={up}
        onDblClick={dbl}
        onWheel={wheel}
      >
        {side ? (
          <>
            <div class="cmp-half" ref={half}>
              <div class="cmp-frame" style={frameStyle}>
                {shot("before")}
              </div>
              {tag("Before", "l")}
            </div>
            <div class="cmp-half">
              <div class="cmp-frame" style={frameStyle}>
                {shot("after")}
              </div>
              {tag("After", "l")}
            </div>
          </>
        ) : (
          <div class="cmp-half" ref={half}>
            <div class="cmp-frame" style={{ ...frameStyle, "--inv": String(1 / view.scale) }}>
              {shot("before", mode === "blink" && !showBefore ? blinkHidden : mode === "diff" ? blinkHidden : undefined)}
              {shot(
                "after",
                mode === "swipe"
                  ? { clipPath: `inset(0 0 0 ${clip * 100}%)` }
                  : mode === "onion"
                    ? { opacity: String(fade) }
                    : mode === "blink" && showBefore
                      ? blinkHidden
                      : {},
              )}
              {mode === "diff" && d && <canvas ref={canvas} class={cx("cmp-mask", view.scale * (fit.width / Math.max(1, frame.width)) > 2 && "px")} />}
              {mode === "diff" && regionBoxes}
            </div>
            {mode === "swipe" && (
              <>
                {tag("Before", "l")}
                {tag("After", "r")}
                <div class="cmp-line" style={{ left: `${lineX}px` }}>
                  <span class="cmp-handle" role="slider" aria-label="Swipe line" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(line * 100)}>
                    ‹›
                  </span>
                </div>
              </>
            )}
            {mode === "blink" && tag(shown === "before" ? "Before" : "After", "c")}
            {mode === "onion" && tag(`After ${Math.round(fade * 100)} %`, "l")}
          </div>
        )}
      </div>
    </div>
  );
}
