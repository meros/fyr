// The state icons from design/screens-v1.html (shape-distinct, readable in grayscale).
// `--knock` is the surface colour used for cut-outs.

import type { AttentionState, Thread } from "../state/types/thread.ts";
import { GLYPH_LABEL, glyphOf, type Glyph } from "./glyph.ts";
import { stateLabel } from "../features/inbox/rows.ts";

const CLS: Record<AttentionState, string> = {
  asking: "s-ask",
  failed: "s-fail",
  blocked: "s-block",
  done: "s-done",
  working: "s-work",
  waiting: "s-wait",
  seen: "s-seen",
  snoozed: "s-snz",
  settled: "s-set",
  archived: "s-arch",
};

export function stateClass(s: AttentionState): string {
  return CLS[s] ?? "";
}

function shape(s: AttentionState | "stopped" | "workspaces") {
  switch (s) {
    case "workspaces":
      return (
        <g fill="none" stroke="currentColor" stroke-width="1.5">
          <rect x="2" y="2" width="4.8" height="4.8" rx="1" />
          <rect x="9.2" y="2" width="4.8" height="4.8" rx="1" />
          <rect x="2" y="9.2" width="4.8" height="4.8" rx="1" />
          <rect x="9.2" y="9.2" width="4.8" height="4.8" rx="1" />
        </g>
      );
    case "asking":
      return (
        <>
          <circle cx="8" cy="8" r="7" fill="currentColor" />
          <path d="M6.2 6.1a1.9 1.9 0 1 1 2.6 1.8c-.5.2-.8.6-.8 1.1v.4" fill="none" stroke="var(--knock)" stroke-width="1.5" stroke-linecap="round" />
          <circle cx="8" cy="11.6" r=".9" fill="var(--knock)" />
        </>
      );
    case "failed":
      return (
        <>
          <path d="M8 .9 15.1 8 8 15.1.9 8Z" fill="currentColor" />
          <path d="M8 4.6v4.2" stroke="var(--knock)" stroke-width="1.7" stroke-linecap="round" />
          <circle cx="8" cy="11.2" r=".95" fill="var(--knock)" />
        </>
      );
    case "blocked":
      return (
        <>
          <rect x="2" y="2" width="12" height="12" rx="3" fill="none" stroke="currentColor" stroke-width="1.7" />
          <rect x="5" y="7" width="6" height="2" rx="1" fill="currentColor" />
        </>
      );
    case "done":
      return <circle cx="8" cy="8" r="4" fill="currentColor" />;
    case "working":
      return (
        <>
          <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-opacity=".3" stroke-width="1.7" />
          <path d="M8 2.5a5.5 5.5 0 0 1 5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
        </>
      );
    case "waiting":
      return <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.2 2.1" />;
    case "seen":
      return <rect x="4" y="4" width="8" height="8" rx="2" fill="none" stroke="currentColor" stroke-width="1.5" />;
    case "stopped":
      return (
        <>
          <circle cx="8" cy="8" r="6.2" fill="none" stroke="currentColor" stroke-width="1.5" />
          <rect x="5.8" y="5.8" width="4.4" height="4.4" rx=".8" fill="currentColor" />
        </>
      );
    case "snoozed":
      return <path d="M10.5 2.6a5.6 5.6 0 1 0 3 8.9A4.6 4.6 0 0 1 10.5 2.6Z" fill="currentColor" />;
    case "settled":
      return <path d="M3.2 8.4 6.5 11.6 12.8 4.6" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" />;
    case "archived":
      return (
        <>
          <rect x="2" y="3" width="12" height="3.5" rx="1" fill="none" stroke="currentColor" stroke-width="1.4" />
          <path d="M3.2 6.5V12a1 1 0 0 0 1 1h7.6a1 1 0 0 0 1-1V6.5M6.3 9h3.4" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
        </>
      );
    default:
      return null;
  }
}

/** `stopped` (V0.hold-and-stopped) is the section's own icon, in the ink of a seen thread; the rows in it keep the dot or
 *  the square that says unread or seen. `workspaces` (V0.workspace-section) is that section's, and a workspace's mark. */
export function StateIcon({ state, size = 16 }: { state: AttentionState | "stopped" | "workspaces"; size?: number }) {
  const own = state === "stopped" || state === "workspaces";
  return (
    <svg class={`ic ${stateClass(own ? "seen" : state)}`} width={size} height={size} viewBox="0 0 16 16" aria-label={state === "stopped" ? "Stopped" : state === "workspaces" ? "Workspaces" : stateLabel(state)} role="img">
      {shape(state)}
    </svg>
  );
}

/** The Fyr logo (V0.93): the rendered lighthouse, 128 px, shown smaller. The rail (32 px) and the phone's
 * inbox header (28 px, V0.103) share it; neither shows the word "Fyr" (V0.113), so `alt` is the name.
 * V0.beam-halo: `lit` (Your move > 0) lights a still beam halo behind it (base.css `.lamp-halo`); it is a signal in the
 * corner of the eye, not a count, and it never moves. */
export function BrandMark({ size, alt = "Fyr", lit = false }: { size: number; alt?: string; lit?: boolean }) {
  return (
    <span class="lamp-halo" data-lit={lit ? "on" : "off"}>
      <img class="brandmark" src="/logo.png" alt={alt} width={size} height={size} />
    </span>
  );
}

/* V0.state-glyphs: one glyph per thing a moving thread does or waits for, on the state icon's 16 px grid and in its ink.
 * A working glyph moves (glyphs.css), because the agent does something now; a waiting glyph stands still, because
 * nothing happens until what it waits for does, and it moves only for a few rounds when it changes (V0.idle-cpu).
 * Motion stops under prefers-reduced-motion. */
const S = { fill: "none", stroke: "currentColor", "stroke-width": 1.5, "stroke-linecap": "round", "stroke-linejoin": "round" } as const;

function glyphShape(g: Glyph) {
  switch (g) {
    case "thinking":
      return (
        <>
          <path class="g-a" d="M7 3Q7.6 8.4 13 9 7.6 9.6 7 15 6.4 9.6 1 9 6.4 8.4 7 3Z" fill="currentColor" />
          <path class="g-b" d="M13 .8Q13.3 2.7 15.2 3 13.3 3.3 13 5.2 12.7 3.3 10.8 3 12.7 2.7 13 .8Z" fill="currentColor" />
        </>
      );
    case "command":
    case "background":
      return (
        <>
          <rect x="1.5" y="2.5" width="13" height="11" rx="2.5" {...S} />
          <path d="M4.5 6.2 6.8 8.2 4.5 10.2" {...S} />
          {g === "command" ? (
            <path class="g-a" d="M8.6 10.4h2.9" {...S} />
          ) : (
            <>
              <circle cx="9" cy="10.2" r=".8" fill="currentColor" />
              <circle cx="11.6" cy="10.2" r=".8" fill="currentColor" />
            </>
          )}
        </>
      );
    case "edit":
      return (
        <>
          <g class="g-a">
            <path d="M10.4 2.8a1.7 1.7 0 0 1 2.4 0l.4.4a1.7 1.7 0 0 1 0 2.4L6.4 12.4 3 13.2l.8-3.4Z" {...S} />
            <path d="M9.2 4l2.8 2.8" {...S} />
          </g>
          <path class="g-b" d="M8.5 15h6" {...S} stroke-opacity=".45" />
        </>
      );
    case "read":
      return (
        <>
          <path d="M4 1.8h5.4l3.1 3.1v9.3H4Z" {...S} />
          <path d="M6.2 7.4h4.1M6.2 9.9h4.1M6.2 12.3h2.6" {...S} stroke-width="1.2" stroke-opacity=".6" />
          <rect class="g-a" x="3.4" y="5.6" width="9.7" height="1.6" rx=".8" fill="currentColor" fill-opacity=".35" />
        </>
      );
    case "search":
      return (
        <g class="g-a">
          <circle cx="6.8" cy="6.8" r="4.3" {...S} />
          <path d="M10 10l4 4" {...S} />
        </g>
      );
    case "web":
      return (
        <>
          <circle cx="8" cy="8" r="6.3" {...S} />
          <ellipse class="g-a" cx="8" cy="8" rx="2.7" ry="6.3" {...S} />
          <path d="M1.9 8h12.2" {...S} stroke-opacity=".6" />
        </>
      );
    case "agent":
    case "agents":
      return (
        <>
          <path d="M7 5.1 4.4 10.7M9 5.1l2.6 5.6" {...S} stroke-opacity=".6" />
          <circle cx="8" cy="3.4" r="2" fill="currentColor" />
          <circle class="g-a" cx="3.6" cy="12.5" r="2" {...(g === "agent" ? { fill: "currentColor" } : S)} />
          <circle class="g-b" cx="12.4" cy="12.5" r="2" {...(g === "agent" ? { fill: "currentColor" } : S)} />
        </>
      );
    case "tool":
      return <path class="g-a" d="M9.2 1.6 3.6 9.1h4.1l-.9 5.3 5.6-7.5H8.3Z" {...S} />;
    case "approval":
      return (
        <>
          <path d="M8 1.8l5 1.9v4.1c0 3.2-2.1 5.6-5 6.6-2.9-1-5-3.4-5-6.6V3.7Z" {...S} />
          <path class="g-a" d="M5.8 8.1 7.4 9.7 10.3 6.6" {...S} />
        </>
      );
    case "starting":
    case "working":
      return (
        <g class="g-a">
          <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-opacity=".3" stroke-width="1.7" />
          <path d="M8 2.5a5.5 5.5 0 0 1 5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
        </g>
      );
    case "timer":
      return (
        <>
          <circle cx="8" cy="8.6" r="5.9" {...S} />
          <path d="M8 8.6V5.4M8 8.6l2.2 1.4M6.4 1.2h3.2" {...S} />
        </>
      );
    case "quota":
      return (
        <>
          <path d="M3.8 1.6h8.4M3.8 14.4h8.4M5 1.6c0 3.1 3 4.3 3 6.4s-3 3.3-3 6.4M11 1.6c0 3.1-3 4.3-3 6.4s3 3.3 3 6.4" {...S} />
          <path d="M6 14.4c.4-1.6 1.2-2.3 2-2.3s1.6.7 2 2.3Z" fill="currentColor" />
        </>
      );
    case "ci":
      return (
        <>
          <path d="M4.8 8h1.4M9.8 8h1.4" {...S} stroke-opacity=".6" />
          <circle cx="3" cy="8" r="1.8" fill="currentColor" />
          <circle cx="8" cy="8" r="1.8" {...S} />
          <circle cx="13" cy="8" r="1.8" {...S} stroke-opacity=".5" />
        </>
      );
    case "merge":
      return (
        <>
          <circle cx="4.5" cy="3.2" r="1.7" {...S} />
          <circle cx="4.5" cy="12.8" r="1.7" {...S} />
          <circle cx="11.5" cy="8" r="1.7" fill="currentColor" />
          <path d="M4.5 4.9v6.2M4.5 5.2c0 2.2 1.6 2.8 5.3 2.8" {...S} />
        </>
      );
    case "machine":
      return (
        <>
          <rect x="3.8" y="3.8" width="8.4" height="8.4" rx="1.6" {...S} />
          <rect x="6.4" y="6.4" width="3.2" height="3.2" rx=".6" fill="currentColor" />
          <path d="M6.3 1.5v2.3M9.7 1.5v2.3M6.3 12.2v2.3M9.7 12.2v2.3M1.5 6.3h2.3M1.5 9.7h2.3M12.2 6.3h2.3M12.2 9.7h2.3" {...S} stroke-width="1.2" />
        </>
      );
    case "queue":
      return (
        <>
          <path d="M3 4.2h10" {...S} />
          <path d="M3 8h7.2M3 11.8h4.4" {...S} stroke-opacity=".55" />
        </>
      );
    case "frozen":
      return <path d="M8 1.5v13M2.4 4.75l11.2 6.5M2.4 11.25l11.2-6.5M6.2 2.6 8 4.2l1.8-1.6M6.2 13.4 8 11.8l1.8 1.6" {...S} stroke-width="1.3" />;
    case "handover":
      return <path d="M2.5 5.2h9.5M9.6 2.8 12 5.2 9.6 7.6M13.5 10.8H4M6.4 8.4 4 10.8l2.4 2.4" {...S} />;
    case "hold":
      return (
        <>
          <circle cx="8" cy="8" r="6.2" {...S} />
          <path d="M6.3 5.8v4.4M9.7 5.8v4.4" {...S} stroke-width="1.7" />
        </>
      );
    case "watch":
      return (
        <>
          <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.2 2.1" />
          <circle cx="8" cy="8" r="1.6" fill="currentColor" />
        </>
      );
    case "waiting":
    default:
      return <circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.2 2.1" />;
  }
}

/** V0.state-glyphs: a thread's icon, one component on desktop and phone. A thread that moves without the owner shows
 *  what it does (thinking, a command, a timer, CI); every other state keeps its state icon. `still` holds the motion
 *  (a dense list where the owner reads, not watches). */
export function ThreadIcon({ t, size = 16, still = false, as }: { t: Thread; size?: number; still?: boolean; as?: "working" | "waiting" }) {
  const g = glyphOf(t, as);
  const st = as ?? t.attention.state;
  if (!g) return <StateIcon state={st} size={size} />;
  // V0.idle-cpu: keyed by the glyph, so a new activity mounts a fresh icon and its few rounds of motion play again.
  return <GlyphIcon key={g} glyph={g} state={st} size={size} still={still} />;
}

export function GlyphIcon({ glyph, state, size = 16, still = false }: { glyph: Glyph; state: AttentionState; size?: number; still?: boolean }) {
  return (
    <svg class={`ic gl gl-${glyph} ${stateClass(state)}${still ? " still" : ""}`} width={size} height={size} viewBox="0 0 16 16" aria-label={GLYPH_LABEL[glyph]} role="img" data-glyph={glyph}>
      {glyphShape(glyph)}
    </svg>
  );
}
