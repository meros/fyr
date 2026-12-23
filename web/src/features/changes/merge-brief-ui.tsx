// V0.merge-brief: the merge card's brief, one component for the desktop's card and the phone's (decision-card.tsx
// EffectBody is both fronts' body). What Fyr knows (its read of the PR: size, kinds of files, sensitive paths) stands
// apart from what the agent says (what, risk, what it ran, its shots, the places to look at). Its depth follows the
// risk: low is one line; pictures come as before/after pairs, a press opens them full screen; a high risk shows the
// named hunks open. Nothing here takes the focus or opens by itself (U26): the viewer opens on the owner's press only.
// V0.merge-brief-compare: a press on a picture of a whole pair, or its Compare button, opens the compare viewer
// (compare-ui.tsx: side by side, swipe, fade, blink, diff); a picture without its partner opens the image viewer.
// The phone differs in its stylesheet only (cards.css .m-eff: 44 px hunk rows and Compare button for touch, taller
// pictures); a before and its after stay side by side on both, since the pair is the point.

import { useContext } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { RoundPlaceContext } from "../thread/decision-ui.tsx";
import { briefView, lookAtRef, prWords, riskLine, type BriefView, type ShotPair } from "../thread/decision.ts";
import type { HostId } from "../../state/hostid.ts";
import { openCompare, type ComparePair } from "../thread/compare-ui.tsx";
import { openImages, type ViewerImage } from "../thread/preview-ui.tsx";
import type { BriefShot, Decision, PullRequest } from "../../state/types/thread.ts";
import { Disclosure, cx } from "../../ui/index.ts";
import { ThreadText } from "../thread/thread-links-ui.tsx";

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

/** The pairs with both a before and an after, for the compare viewer, and where each brief pair is among them. */
function comparePairs(pairs: readonly ShotPair[], src: (id: string) => string): { list: ComparePair[]; at: Map<ShotPair, number> } {
  const list: ComparePair[] = [];
  const at = new Map<ShotPair, number>();
  for (const p of pairs) {
    if (!p.before?.attachment || !p.after?.attachment) continue;
    at.set(p, list.length);
    list.push({ name: p.name, before: { src: src(p.before.attachment), title: shotTitle(p.before, p.name) }, after: { src: src(p.after.attachment), title: shotTitle(p.after, p.name) } });
  }
  return { list, at };
}

/** V0.round: what a merge does, first and large: the agent's word when it gave one, with the PR's title under it. */
export function MergeLead({ d, title, hostId }: { d: Partial<Pick<Decision, "effect">>; title: string; hostId?: HostId }) {
  const what = d.effect?.brief?.what ?? "";
  if (!what && !title) return null;
  return (
    <div class="rd-lead">
      <h2 class="rd-what">
        <ThreadText text={what || title} host={hostId} />
      </h2>
      {what && (
        <p class="rd-from">
          The agent's words{title && title !== what ? ` · ${title}` : ""}
        </p>
      )}
    </div>
  );
}

/** V0.round: what Fyr read of the merge, apart from what the agent says, and the way to the changes themselves. */
export function MergeFactRows({ pr, known, sensitive = [], onChanges }: { pr?: Pick<PullRequest, "checks" | "review"> | null; known?: string; sensitive?: readonly string[]; onChanges(): void }) {
  const facts = [prWords(pr), known].filter(Boolean).join(" · ");
  return (
    <div class="mb-read">
      <div class="mb-row mb-known">
        <span class="mb-src">Fyr</span>
        <span class="mb-t">
          {facts && <span>{facts}</span>}
          <button type="button" class="mb-go" onClick={onChanges}>
            See the changes ›
          </button>
        </span>
      </div>
      {sensitive.length > 0 && <LookRow paths={sensitive} />}
    </div>
  );
}

function LookRow({ paths }: { paths: readonly string[] }) {
  return (
    <div class="mb-row mb-sens">
      <span class="mb-src">Look</span>
      <span class="mb-t">{paths.join(", ")}</span>
    </div>
  );
}

export function MergeBrief({ d, hostId, pr }: { d: Pick<Decision, "effect">; /** the thread's host, whose store holds the pictures */ hostId?: HostId; pr?: PullRequest | null }) {
  const round = useContext(RoundPlaceContext);
  const v = briefView(d);
  if (!v || (!round && !v.says && !v.known)) return null;
  return <BriefBody v={v} hostId={hostId} pr={pr} onChanges={round?.onChanges} />;
}

/** `onChanges` (V0.round): the round's order. The card's lead says what it does, so the pictures come first, then the
 *  risk and what was run, and what Fyr read stands last on its own with the link to the changes. */
function BriefBody({ v, hostId, pr, onChanges }: { v: BriefView; hostId?: HostId; pr?: PullRequest | null; onChanges?(): void }) {
  const inRound = !!onChanges;
  const { attachmentUrl } = useApi();
  const s = v.says;
  const risk = s ? riskLine(s.risk, s.riskWhy) : "";
  const src = (id: string) => attachmentUrl(hostId, id);
  const { items, at } = viewerItems(s?.pairs ?? [], src);
  const cmp = comparePairs(s?.pairs ?? [], src);
  const open = (shot: BriefShot, p: ShotPair) => {
    const i = cmp.at.get(p);
    if (i !== undefined && (shot === p.before || shot === p.after)) openCompare(cmp.list, i);
    else openImages(items, at.get(shot) ?? 0);
  };
  const pictures = s && s.pairs.length > 0 && (
    <div class="mb-pairs">
      {s.pairs.map((p) => (
        <div class="mb-pair" key={p.name || "-"}>
          {(p.name || cmp.at.has(p)) && (
            <div class="mb-ph">
              {p.name && <span class="mb-pn">{p.name}</span>}
              {cmp.at.has(p) && (
                <button type="button" class="mb-cmp" title="Compare before and after: side by side, swipe, fade, blink, diff" onClick={() => openCompare(cmp.list, cmp.at.get(p) ?? 0)}>
                  Compare
                </button>
              )}
            </div>
          )}
          <div class={cx("mb-shots", (p.before ? 1 : 0) + (p.after ? 1 : 0) + p.other.length > 1 && "two")}>
            {[p.before, p.after, ...p.other].map(
              (x, i) =>
                x?.attachment && (
                  <button type="button" class="mb-shot" key={i} title={`${shotTitle(x, p.name)}: ${cmp.at.has(p) && (x === p.before || x === p.after) ? "compare" : "open"} full screen`} onClick={() => open(x, p)}>
                    <img src={src(x.attachment)} alt={shotTitle(x, p.name)} loading="lazy" decoding="async" />
                    <span class="mb-lab">{x.label || x.title || ""}</span>
                  </button>
                ),
            )}
          </div>
        </div>
      ))}
    </div>
  );
  return (
    <div class={cx("mb", `mb-${v.depth}`)} data-depth={v.depth} data-risk={s?.risk || undefined}>
      {inRound && pictures}
      {!inRound && v.known && (
        <div class="mb-row mb-known">
          <span class="mb-src">Fyr</span>
          <span class="mb-t">{v.known}</span>
        </div>
      )}
      {!inRound && v.sensitive.length > 0 && <LookRow paths={v.sensitive} />}
      {s && (!inRound || risk || (v.depth === "line" && s.verified.length > 0)) && (
        <div class="mb-row mb-says">
          <span class="mb-src">Agent</span>
          <span class="mb-t">
            {!inRound && s.what && (
              <b class="mb-what">
                <ThreadText text={s.what} host={hostId} />
              </b>
            )}
            {risk && (
              <span class={cx("mb-risk", s.risk)}>
                <ThreadText text={risk} host={hostId} />
              </span>
            )}
            {v.depth === "line" && s.verified.length > 0 && (
              <span class="mb-ran">
                ran <ThreadText text={s.verified.join(", ")} host={hostId} />
              </span>
            )}
          </span>
        </div>
      )}
      {s && v.depth === "full" && s.verified.length > 0 && (
        <div class="mb-row mb-verified">
          <span class="mb-src">Ran</span>
          <ul class="mb-t mb-list">
            {s.verified.map((x, i) => (
              <li key={i}>
                <ThreadText text={x} host={hostId} />
              </li>
            ))}
          </ul>
        </div>
      )}
      {!inRound && pictures}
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
            <Disclosure
              key={i}
              variant="card"
              chevronAt="start"
              defaultOpen={v.hunksOpen}
              class="mb-hunk eff-det"
              summary={
                <>
                  <span class="mb-ref">{lookAtRef(l)}</span>
                  {l.why && <span class="mb-why">{l.why}</span>}
                </>
              }
            >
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
            </Disclosure>
          ))}
        </div>
      )}
      {onChanges && <MergeFactRows pr={pr} known={v.known} sensitive={v.sensitive} onChanges={onChanges} />}
    </div>
  );
}
