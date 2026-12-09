// V0.merge-brief: the merge card's brief, one component for the desktop's card and the phone's (decision-card.tsx
// EffectBody is both fronts' body). What Fyr knows (its read of the PR: size, kinds of files, sensitive paths) stands
// apart from what the agent says (what, risk, what it ran, its shots, the places to look at). Its depth follows the
// risk: low is one line; pictures come as before/after pairs, a press opens them full screen; a high risk shows the
// named hunks open. Nothing here takes the focus or opens by itself (U26): the viewer opens on the owner's press only.
// The phone differs in its stylesheet only (cards.css .m-eff: 44 px hunk rows for touch, taller pictures); a before
// and its after stay side by side on both, since the pair is the point.

import { useApi } from "./api-context.ts";
import { briefView, lookAtRef, riskLine, type BriefView, type ShotPair } from "./decision.ts";
import type { HostId } from "./hostid.ts";
import { openImages, type ViewerImage } from "./preview-ui.tsx";
import type { BriefShot, Decision } from "./types.ts";
import { cx } from "./ui/index.ts";

function shotTitle(s: BriefShot, pair: string): string {
  return s.title || [pair, s.label].filter(Boolean).join(" · ") || "Evidence";
}

/** The pictures of the brief in reading order, for the full-screen viewer to swipe through. */
function viewerItems(pairs: readonly ShotPair[], src: (id: string) => string): { items: ViewerImage[]; at: Map<BriefShot, number> } {
  const items: ViewerImage[] = [];
  const at = new Map<BriefShot, number>();
  for (const p of pairs) {
    for (const s of [p.before, p.after, ...p.other]) {
      if (!s?.attachment) continue;
      at.set(s, items.length);
      items.push({ key: `mb-${s.attachment}-${items.length}`, src: src(s.attachment), title: shotTitle(s, p.name) });
    }
  }
  return { items, at };
}

export function MergeBrief({ d, hostId }: { d: Pick<Decision, "effect">; /** the thread's host, whose store holds the pictures */ hostId?: HostId }) {
  const v = briefView(d);
  if (!v || (!v.says && !v.known)) return null;
  return <BriefBody v={v} hostId={hostId} />;
}

function BriefBody({ v, hostId }: { v: BriefView; hostId?: HostId }) {
  const { attachmentUrl } = useApi();
  const s = v.says;
  const risk = s ? riskLine(s.risk, s.riskWhy) : "";
  const src = (id: string) => attachmentUrl(hostId, id);
  const { items, at } = viewerItems(s?.pairs ?? [], src);
  const open = (shot: BriefShot) => openImages(items, at.get(shot) ?? 0);
  return (
    <div class={cx("mb", `mb-${v.depth}`)} data-depth={v.depth} data-risk={s?.risk || undefined}>
      {v.known && (
        <div class="mb-row mb-known">
          <span class="mb-src">Fyr</span>
          <span class="mb-t">{v.known}</span>
        </div>
      )}
      {v.sensitive.length > 0 && (
        <div class="mb-row mb-sens">
          <span class="mb-src">Look</span>
          <span class="mb-t">{v.sensitive.join(", ")}</span>
        </div>
      )}
      {s && (
        <div class="mb-row mb-says">
          <span class="mb-src">Agent</span>
          <span class="mb-t">
            {s.what && <b class="mb-what">{s.what}</b>}
            {risk && <span class={cx("mb-risk", s.risk)}>{risk}</span>}
            {v.depth === "line" && s.verified.length > 0 && <span class="mb-ran">ran {s.verified.join(", ")}</span>}
          </span>
        </div>
      )}
      {s && v.depth === "full" && s.verified.length > 0 && (
        <div class="mb-row mb-verified">
          <span class="mb-src">Ran</span>
          <ul class="mb-t mb-list">
            {s.verified.map((x, i) => (
              <li key={i}>{x}</li>
            ))}
          </ul>
        </div>
      )}
      {s && s.pairs.length > 0 && (
        <div class="mb-pairs">
          {s.pairs.map((p) => (
            <div class="mb-pair" key={p.name || "-"}>
              {p.name && <div class="mb-pn">{p.name}</div>}
              <div class={cx("mb-shots", (p.before ? 1 : 0) + (p.after ? 1 : 0) + p.other.length > 1 && "two")}>
                {[p.before, p.after, ...p.other].map(
                  (x, i) =>
                    x?.attachment && (
                      <button type="button" class="mb-shot" key={i} title={`${shotTitle(x, p.name)}: open full screen`} onClick={() => open(x)}>
                        <img src={src(x.attachment)} alt={shotTitle(x, p.name)} loading="lazy" decoding="async" />
                        <span class="mb-lab">{x.label || x.title || ""}</span>
                      </button>
                    ),
                )}
              </div>
            </div>
          ))}
        </div>
      )}
      {s && s.links.length > 0 && (
        <div class="mb-row mb-links">
          <span class="mb-src">Links</span>
          <span class="mb-t">
            {s.links.map((l, i) => (
              <a key={i} href={l.url} target="_blank" rel="noreferrer">
                {l.title || l.label || l.url}
              </a>
            ))}
          </span>
        </div>
      )}
      {s && s.lookAt.length > 0 && (
        <div class="mb-look">
          {s.lookAt.map((l, i) => (
            <details class="mb-hunk eff-det" key={i} open={v.hunksOpen}>
              <summary>
                <span class="mb-ref">{lookAtRef(l)}</span>
                {l.why && <span class="mb-why">{l.why}</span>}
              </summary>
              {l.hunk ? (
                <pre class="mb-diff">
                  {l.hunk.split("\n").map((ln, j) => (
                    <span key={j} class={ln.startsWith("@@") ? "h" : ln.startsWith("+") ? "a" : ln.startsWith("-") ? "r" : undefined}>
                      {ln + "\n"}
                    </span>
                  ))}
                </pre>
              ) : (
                <p class="mb-nohunk">Fyr did not find this range in the diff; open the PR to read it.</p>
              )}
            </details>
          ))}
        </div>
      )}
    </div>
  );
}
