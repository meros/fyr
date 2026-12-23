// The pinned live view tab (SPEC 0.5 V0.37, V0.56, Decision 0049 Pillar 1), desktop and phone. The page runs in
// the same sandbox as HTML previews (no origin; CDN libraries only, V0.47); the app sends it the full state on load
// and on every change, and a press in it becomes a message `from: "view"`.

import { useEffect, useRef, useState } from "preact/hooks";
import { framePage } from "../../app/no-interrupt.ts";
import { bridgeMessage, liveViewOf, pressReply, staleLabel, stateMessage, viewDimmed } from "./view.ts";
import { FRAME_ALLOW } from "./previews.ts";
import { FsBar, FsButton, useFrameFullscreen } from "./preview-ui.tsx";
import { useApi } from "../../api/api-context.ts";
import type { Thread } from "../../state/types/thread.ts";
import type { Offer } from "../../state/types/change.ts";

/** V0.no-interrupt-rest (1): whether the thread had a live view when it was opened here (defaultTab's third
 *  argument). Read in the render the thread opens in, and kept while it stays open. Desktop and phone. */
export function useOpenedWithView(t: Thread | null | undefined): boolean {
  const id = t?.id ?? "";
  const has = !!t && !!liveViewOf(t);
  const [opened, setOpened] = useState({ id, has });
  if (opened.id === id) return opened.has;
  setOpened({ id, has });
  return has;
}

/** V0.37, V0.56: the live view tab, always full-height (the View tab is the way in; dead collapse state removed). */
export function LiveViewPanel({ t, now, onPress, onAction }: { t: Thread; now: number; onPress(text: string): Promise<boolean>; /** V0.60: run one of the view's actions */ onAction?(o: Offer): Promise<boolean> }) {
  const api = useApi();
  const v = liveViewOf(t);
  const frame = useRef<HTMLIFrameElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const stateJson = JSON.stringify(v?.state ?? {});
  const pressRef = useRef(onPress);
  pressRef.current = onPress;
  const actionRef = useRef({ onAction, offers: t.live?.offers });
  actionRef.current = { onAction, offers: t.live?.offers };
  const stateRef = useRef(v?.state ?? {});
  // V0.165: full screen in place, the same frame (its bridge and state stay).
  const stage = useRef<HTMLDivElement>(null);
  const fs = useFrameFullscreen(box, frame, stage);
  stateRef.current = v?.state ?? {};

  const sendState = () => frame.current?.contentWindow?.postMessage(stateMessage(stateRef.current), "*");

  // V0.no-interrupt-rest (2): a republished page waits while the owner is in the frame (it has the focus), so what
  // they type or pick there is not lost to a reload; the header offers it, and it comes once they leave the frame.
  const latest = v?.pageId ?? "";
  const [shown, setShown] = useState({ id: t.id, page: latest });
  const page = shown.id === t.id && shown.page ? shown.page : latest;
  const newer = page !== latest;
  useEffect(() => {
    if (!newer) return;
    const take = () => {
      const next = framePage(page, latest, !!frame.current && document.activeElement === frame.current);
      if (next !== page) setShown({ id: t.id, page: next });
    };
    take();
    const iv = setInterval(take, 1000);
    return () => clearInterval(iv);
  }, [newer, page, latest, t.id]);

  useEffect(() => {
    const on = (e: MessageEvent) => {
      const m = bridgeMessage(e.source, frame.current?.contentWindow, e.data);
      if (!m) return;
      if (m.kind === "ready") sendState();
      else if (m.kind === "press") {
        const id = m.id;
        void pressRef.current(m.text).then((ok) => {
          if (id !== null) frame.current?.contentWindow?.postMessage(pressReply(id, ok), "*");
        });
      } else if (m.kind === "action") {
        // V0.60: only an action the agent declared on the view runs; the press carries its digest.
        const id = m.id;
        const { onAction: run, offers } = actionRef.current;
        const o = offers?.find((x) => x.id === m.action);
        void (o && run ? run(o) : Promise.resolve(false)).then((ok) => {
          if (id !== null) frame.current?.contentWindow?.postMessage(pressReply(id, ok), "*");
        });
      }
    };
    window.addEventListener("message", on);
    return () => window.removeEventListener("message", on);
  }, []);

  useEffect(sendState, [stateJson, v?.pageId]);

  if (!v) return null;
  const dim = viewDimmed(t);
  const stamp = staleLabel(v.updatedAt, now);
  return (
    <div class={`lv full${dim ? " dim" : ""}${fs.on ? " isfs" : ""}`} ref={box} data-testid="live-view">
      {fs.on ? (
        <FsBar key="bar" title={v.headline || "Live view"} fs={fs} />
      ) : (
        <div key="top" class="lv-top">
          <div class="lv-h" title={v.updatedAt}>
            <span class="lv-k">Live view</span>
            <span class="lv-s" title={dim ? "The agent is working; this may change" : v.updatedAt}>
              {dim ? `${stamp} · agent working` : stamp}
            </span>
          </div>
          {newer && (
            <button type="button" class="lv-up" onClick={() => setShown({ id: t.id, page: latest })} title="The agent published a new version; it loads when you leave the view">
              New version · Show
            </button>
          )}
          <FsButton onPress={fs.enter} />
        </div>
      )}
      {/* keyed: the header's swap with the bar must never take this wrapper, or the frame reloads and loses its state */}
      <div key="frame" class="fzw" ref={stage}>
        <iframe
          ref={frame}
          class="lv-f"
          src={api.previewUrl(t.hostId, page)}
          sandbox="allow-scripts"
          allow={FRAME_ALLOW}
          allowFullScreen
          title={v.headline || "Live view"}
          style={fs.frameStyle(undefined)}
          data-zoom={fs.zoomReady}
          onLoad={() => {
            sendState();
            fs.onFrameLoad();
          }}
        />
      </div>
    </div>
  );
}
