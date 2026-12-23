// V0.message-links-files: a file path in a message is a link when the thread's host has the file, and a press opens
// it: text in the file viewer (at its line), an image in the image viewer, an STL model drawn in the image viewer
// (V0.stl-preview). One viewer for desktop and phone, with the
// bar and zoom every viewer shares (V0.viewer-zoom).

import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { formatSize } from "./attach.ts";
import { MAX_VIEW_BYTES, fileLines, knownFile, learnFiles, type FileStat } from "./filelinks.ts";
import { useLayer } from "../../ui/fullscreen.ts";
import type { HostId } from "../../state/hostid.ts";
import { baseName, tildePath } from "../projects/paths.ts";
import { DownloadLink, openImages } from "./preview-ui.tsx";
import { CopyButton } from "../../ui/index.ts";
import { ViewerBar, useZoomKeys, type ZoomControl } from "./viewer-ui.tsx";
import { TEXT_ZOOMS, anchorScroll, stepZoom, textZoom, wheelFactor, type Point } from "../../ui/zoom.ts";

/** The file the viewer shows. */
interface OpenFile {
  host: HostId;
  threadId: string;
  /** the path as the message wrote it */
  path: string;
  stat: FileStat;
  /** where its bytes are read (Download) */
  src: string;
  line?: number;
}

let setOpenGlobal: ((o: OpenFile | null) => void) | null = null;

/** How long a new path waits before the host is asked: a streaming message names a path a character at a time. */
const ASK_DELAY_MS = 250;

function activate(el: HTMLElement, stat: FileStat) {
  if (el.classList.contains("on")) return;
  el.classList.add("on");
  el.setAttribute("role", "link");
  el.tabIndex = 0;
  el.title = `Open ${tildePath(stat.abs)}`;
}

/**
 * Turns the marked paths (`.md-path`, markdown.ts) inside `box` into links, for those the thread's host has. The
 * markup is set as HTML, so the links are made on the elements; `html` names the render they belong to.
 */
export function useFileLinks(box: { current: HTMLElement | null }, html: string, host: HostId | undefined, threadId: string) {
  const api = useApi();
  useEffect(() => {
    const el = box.current;
    if (!el || !host || !threadId) return;
    // V0.forwarded-ports: a link to a server on the thread's host opens through the front.
    if (html.includes("md-local")) {
      for (const a of el.querySelectorAll<HTMLAnchorElement>("a.md-local[data-port]")) {
        const port = Number(a.dataset.port);
        if (!port) continue;
        a.href = api.forwardUrl(host, threadId, port, a.dataset.rest ?? "/");
        a.title = `Opens port ${port} of the thread's host through Fyr`;
      }
    }
    if (!html.includes("md-path")) return;
    const nodes = [...el.querySelectorAll<HTMLElement>(".md-path[data-path]")];
    if (!nodes.length) return;
    const mark = () => {
      const missing: string[] = [];
      for (const n of nodes) {
        const stat = knownFile(host, threadId, n.dataset.path ?? "");
        if (stat) activate(n, stat);
        else if (stat === undefined) missing.push(n.dataset.path ?? "");
      }
      return missing;
    };
    const missing = mark();
    if (!missing.length) return;
    let live = true;
    const timer = setTimeout(() => {
      void learnFiles(host, threadId, missing, (paths) => api.fileStat(host, threadId, paths)).then(() => {
        if (live) mark();
      });
    }, ASK_DELAY_MS);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [html, host, threadId]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** A press (or Enter) on a path link opens its file. Put on the element that holds the rendered markdown. */
export function openFileLink(e: Event, host: HostId | undefined, threadId: string, fileUrl: (host: HostId | undefined, threadId: string, path: string) => string): void {
  if (e instanceof KeyboardEvent && e.key !== "Enter") return;
  const el = (e.target as Element | null)?.closest?.(".md-path.on") as HTMLElement | null;
  const path = el?.dataset.path;
  if (!el || !path || !host) return;
  const stat = knownFile(host, threadId, path);
  if (!stat) return;
  e.preventDefault();
  e.stopPropagation();
  const src = fileUrl(host, threadId, path);
  const name = baseName(stat.abs);
  if (stat.kind === "image") openImages([{ key: src, src, title: name, name }], 0);
  else if (stat.kind === "model") openImages([{ key: src, src, title: name, name, frame: "stl", size: stat.size }], 0); // V0.stl-preview
  else setOpenGlobal?.({ host, threadId, path, stat, src, line: Number(el.dataset.line) || undefined });
}

type Body = { state: "loading" } | { state: "text"; lines: string[] } | { state: "note"; note: string };

/** V0.viewer-zoom: the text's last zoom, for the next file opened on this page. */
let lastTextZoom = 1;

/**
 * The file viewer, mounted once beside the image viewer. V0.viewer-zoom: the viewers' one bar; the text zooms by
 * pinch, ctrl+wheel (a trackpad pinch), the keys and the bar's buttons, about the fingers or the pointer. Text scales
 * as it is (it never wraps), so its size is its zoom.
 */
export function FileViewer() {
  const api = useApi();
  const [open, setOpen] = useState<OpenFile | null>(null);
  const [body, setBody] = useState<Body>({ state: "loading" });
  const [tz, setTz] = useState(lastTextZoom);
  const tzRef = useRef(tz);
  const anchor = useRef<Point | null>(null);
  const hit = useRef<HTMLElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setOpenGlobal = setOpen;
    return () => {
      setOpenGlobal = null;
    };
  }, []);
  const close = useLayer(!!open, () => setOpen(null));

  /** Zoom the text to `next`, keeping what is under `pt` (in the scroller; default its middle) in place. */
  const zoomText = (next: number, pt?: Point) => {
    const prev = tzRef.current;
    next = textZoom(next, 1);
    if (Math.abs(next - prev) < 1e-3) return;
    const box = scroller.current;
    if (box) anchor.current = anchorScroll({ x: box.scrollLeft, y: box.scrollTop }, pt ?? { x: box.clientWidth / 2, y: box.clientHeight / 2 }, next / prev);
    tzRef.current = lastTextZoom = next;
    setTz(next);
  };
  useLayoutEffect(() => {
    const box = scroller.current;
    const a = anchor.current;
    anchor.current = null;
    if (box && a) {
      box.scrollLeft = a.x;
      box.scrollTop = a.y;
    }
  }, [tz]);
  const zoom: ZoomControl = {
    label: `${Math.round(tz * 100)} %`,
    canIn: tz < TEXT_ZOOMS[TEXT_ZOOMS.length - 1] - 1e-3,
    canOut: tz > TEXT_ZOOMS[0] + 1e-3,
    zoomed: Math.abs(tz - 1) > 1e-3,
    zoomIn: () => zoomText(stepZoom(tzRef.current, 1, TEXT_ZOOMS)),
    zoomOut: () => zoomText(stepZoom(tzRef.current, -1, TEXT_ZOOMS)),
    reset: () => zoomText(1),
  };
  useZoomKeys(!!open, zoom);

  // A pinch on the text and ctrl+wheel zoom it; one finger still scrolls natively.
  useEffect(() => {
    const box = scroller.current;
    if (!box || body.state !== "text") return;
    let p0: { d: number; z: number } | null = null;
    const spread = (t: TouchList) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
    const at = (x: number, y: number): Point => {
      const r = box.getBoundingClientRect();
      return { x: x - r.left, y: y - r.top };
    };
    const ts = (e: TouchEvent) => {
      if (e.touches.length !== 2) return;
      p0 = { d: spread(e.touches) || 1, z: tzRef.current };
      e.preventDefault();
    };
    const tm = (e: TouchEvent) => {
      if (!p0 || e.touches.length !== 2) return;
      if (e.cancelable) e.preventDefault();
      zoomText(textZoom(p0.z, spread(e.touches) / p0.d), at((e.touches[0].clientX + e.touches[1].clientX) / 2, (e.touches[0].clientY + e.touches[1].clientY) / 2));
    };
    const te = (e: TouchEvent) => {
      if (e.touches.length < 2) p0 = null;
    };
    const wh = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      zoomText(textZoom(tzRef.current, wheelFactor(e.deltaY, e.deltaMode, true)), at(e.clientX, e.clientY));
    };
    box.addEventListener("touchstart", ts, { passive: false });
    box.addEventListener("touchmove", tm, { passive: false });
    box.addEventListener("touchend", te);
    box.addEventListener("touchcancel", te);
    box.addEventListener("wheel", wh, { passive: false });
    return () => {
      box.removeEventListener("touchstart", ts);
      box.removeEventListener("touchmove", tm);
      box.removeEventListener("touchend", te);
      box.removeEventListener("touchcancel", te);
      box.removeEventListener("wheel", wh);
    };
  }, [body.state]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!open) return;
    const { stat } = open;
    if (stat.kind !== "text") return setBody({ state: "note", note: "This file is not text. Download it to open it." });
    if (stat.size > MAX_VIEW_BYTES) return setBody({ state: "note", note: `This file is ${formatSize(stat.size)}, too large to show here. Download it to read it.` });
    setBody({ state: "loading" });
    const stop = new AbortController();
    void api.fileText(open.host, open.threadId, open.path, stop.signal).then((r) => {
      if (stop.signal.aborted) return;
      setBody(r.ok ? { state: "text", lines: fileLines(r.data) } : { state: "note", note: "The file could not be read: it is gone, or its host does not answer." });
    });
    return () => stop.abort();
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps

  // The line the message points at is in the middle of the screen once the text is there.
  useLayoutEffect(() => {
    // Only down: scrollIntoView would also scroll sideways to the end of a long line. Measured on screen, so the zoom
    // counts.
    const box = scroller.current;
    if (body.state === "text" && box && hit.current) box.scrollTop += hit.current.getBoundingClientRect().top - box.getBoundingClientRect().top - box.clientHeight / 2;
  }, [body]);

  if (!open) return null;
  const { stat, src, line } = open;
  const shown = tildePath(stat.abs);
  const at = body.state === "text" && line && line <= body.lines.length ? line : 0;
  const z = { zoom: String(tz) };
  return (
    <div class="pv-full fv" role="dialog" aria-label={baseName(stat.abs)}>
      <ViewerBar
        title={
          <span class="fv-path" title={stat.abs}>
            {/* the name stays in view when the path is cut: the folder shortens from its start (it is laid out right to
                left; the marks keep a leading ~ and the last / in their places) */}
            <span class="fv-dir">{"\u200e" + shown.slice(0, shown.length - baseName(shown).length) + "\u200e"}</span>
            <span class="fv-name">
              {baseName(shown)}
              {line ? `:${line}` : ""}
            </span>
          </span>
        }
        zoom={body.state === "text" ? zoom : null}
        onClose={close}
      >
        <CopyButton text={stat.abs} ariaLabel="Copy path" size="xs" class="cpy fv-cp" />
        <DownloadLink cls="pv-dl pv-x" src={src} name={baseName(stat.abs)} />
      </ViewerBar>
      {body.state === "text" ? (
        <div class="fv-body" tabIndex={0} ref={scroller}>
          <pre class="fv-nums" aria-hidden="true" style={z}>
            {body.lines.map((_, i) => i + 1).join("\n")}
          </pre>
          <pre class="fv-text" style={z}>
            {at ? (
              <>
                {at > 1 ? body.lines.slice(0, at - 1).join("\n") + "\n" : ""}
                <mark class="fv-hit" ref={hit}>
                  {body.lines[at - 1] || " "}
                </mark>
                {at < body.lines.length ? "\n" + body.lines.slice(at).join("\n") : ""}
              </>
            ) : (
              body.lines.join("\n")
            )}
          </pre>
        </div>
      ) : (
        <div class="fv-note">{body.state === "loading" ? "Loading…" : body.note}</div>
      )}
    </div>
  );
}
