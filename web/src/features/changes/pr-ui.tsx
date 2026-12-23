// The PR tab (SPEC 0.5 V0.43), one component for desktop and phone: the header, one merge status line, the actions,
// then checks (failed first), reviews, unresolved review threads, labels and the description. Merge… opens a small
// dialog; "Ask the agent" buttons send the owner's message through thread.send.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import type { PullRequest, Thread } from "../../state/types/thread.ts";
import { findMergeDecision, hasMultipleRepos, prChip, shortRepo, checkDuration, checksSection, chipStatus, fixCheckMessage, groupChecks, mergeStatus, passedLabel, reviewAskLabel, reviewMessage, reviewWord, threadsByFile, updatedLabel, type MergeMethod, type MergeStatus, type PrCheck, type PrDetail, type PrThread } from "./pr.ts";
import { renderMarkdown } from "../thread/markdown.ts";
import { relTime } from "../../ui/format.ts";
import { isAvailable, unavailableReason } from "../../state/store.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { SensitiveCallout, useMerge } from "./merge-ui.tsx";
import { MergeBrief } from "./merge-brief-ui.tsx";
import { decisionDone } from "./sensitive.ts";
import { SlideMark } from "../../ui/motion-ui.tsx";
import { stepTabIndex } from "../hosts/host-tabs.ts";
import { Button, cx } from "../../ui/index.ts";
import { useDirectory } from "../thread/thread-context.ts";
import { openThreadLink, useThreadLinks } from "../thread/thread-links-ui.tsx";
import { useFront } from "../../app/front.ts";
import { Chevron } from "../../ui/Glyphs.tsx";


interface PrViewProps {
  t: Thread;
  /** all non-dismissed PRs of the thread (V0.multi-pr); the switcher shows when length > 1 */
  prs: PullRequest[];
  /** the currently selected PR */
  pr: PullRequest;
  onSelect(url: string): void;
  now: number;
  /** sends an owner message to the thread (thread.send); resolves true when it was accepted */
  onSend(text: string): Promise<boolean>;
  onDismiss(url: string): unknown;
  /** opens the Changes tab */
  onChanges(): void;
}

type Load = { kind: "loading" } | { kind: "error"; error: string } | { kind: "ok"; d: PrDetail };

const STATE_WORD: Record<string, string> = { OPEN: "Open", MERGED: "Merged", CLOSED: "Closed" };

export function PrView(p: PrViewProps) {
  const { phone } = useFront();
  const { t, prs, pr } = p;
  const source = useApi();
  const multiRepo = hasMultipleRepos(prs);
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [busy, setBusy] = useState(false);
  const [rerunning, setRerunning] = useState(false);
  const [dismissing, setDismissing] = useState(false);
  const [asking, setAsking] = useState<string | null>(null);
  const [note, setNote] = useState<{ text: string; fail?: boolean } | null>(null);
  const askMerge = useMerge();
  const gen = useRef(0);
  const later = useRef<ReturnType<typeof setTimeout> | null>(null);
  const swRef = useRef<HTMLDivElement>(null);
  const [swFade, setSwFade] = useState(false);
  useEffect(() => {
    const el = swRef.current;
    if (!el || !phone) {
      setSwFade(false);
      return;
    }
    const sync = () => setSwFade(el.scrollWidth - el.scrollLeft - el.clientWidth > 2);
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    el.addEventListener("scroll", sync, { passive: true });
    return () => {
      ro.disconnect();
      el.removeEventListener("scroll", sync);
    };
  }, [prs.length, phone]);
  const onSwKeyDown = (e: KeyboardEvent) => {
    const idx = prs.findIndex((item) => item.url === pr.url);
    const next = stepTabIndex(prs.length, idx < 0 ? 0 : idx, e.key);
    if (next === null) return;
    e.preventDefault();
    e.stopPropagation();
    p.onSelect(prs[next].url);
    swRef.current?.querySelectorAll<HTMLButtonElement>(".prv-swb")?.[next]?.focus();
  };

  const fetchDetail = (fresh: boolean) => {
    const g = ++gen.current;
    setBusy(true);
    source.prDetail(t.hostId, t.id, fresh, pr.url).then((r) => {
      if (g !== gen.current) return;
      setBusy(false);
      if ("error" in r) {
        // Data already shown stays; the failed refresh says so.
        setLoad((cur) => (cur.kind === "ok" ? cur : { kind: "error", error: r.error }));
        if (load.kind === "ok") setNote({ text: `Could not refresh: ${r.error}`, fail: true });
      } else setLoad({ kind: "ok", d: r });
    });
  };

  const snap = `${pr.state}|${pr.checks}|${pr.conflict}|${pr.review}`;
  const lastSnap = useRef(snap);
  /* eslint-disable react-hooks/exhaustive-deps -- a new PR or thread loads from scratch; fetchDetail is new each render and snap is recorded as the baseline here; gen and later are a counter and a timer, not elements, so the cleanup wants their newest values */
  useEffect(() => {
    lastSnap.current = snap;
    setLoad({ kind: "loading" });
    setNote(null);
    fetchDetail(false);
    return () => {
      gen.current++;
      if (later.current) clearTimeout(later.current);
    };
  }, [t.id, pr.url]);
  /* eslint-enable react-hooks/exhaustive-deps */
  // The poller's snapshot changed (checks finished, merged elsewhere): read again.
  /* eslint-disable react-hooks/exhaustive-deps -- refreshes when the PR's snapshot changes; fetchDetail is a new function each render */
  useEffect(() => {
    if (lastSnap.current === snap) return;
    lastSnap.current = snap;
    fetchDetail(true);
  }, [snap]);
  /* eslint-enable react-hooks/exhaustive-deps */

  const refreshSoon = (ms: number) => {
    if (later.current) clearTimeout(later.current);
    later.current = setTimeout(() => fetchDetail(true), ms);
  };

  const run = async (action: string, args: Record<string, unknown>, sent: string) => {
    const r = await source.command(t.hostId, action, t.id, args);
    setNote(r.ok ? { text: sent } : { text: r.error ?? "Failed", fail: true });
    if (r.ok) refreshSoon(4000);
    return r.ok;
  };
  /** V0.dialogs-review (27): the merge's own error goes back to the Merge dialog, which stays open with it; a merge
   *  that started is the tab's note. */
  const merge = async (m: MergeMethod, n: number): Promise<string | null> => {
    const r = await source.command(t.hostId, "pr.merge", t.id, { pr: pr.url, method: m, head });
    if (!r.ok) return r.error ?? "The merge did not start.";
    setNote({ text: `Merging #${n}. The result shows in the conversation.` });
    refreshSoon(4000);
    return null;
  };

  const ask = async (key: string, text: string, what: string) => {
    if (asking !== null) return;
    setAsking(key);
    try {
      const ok = await p.onSend(text);
      setNote(ok ? { text: `Sent to the agent: ${what}.` } : { text: "The message was not sent.", fail: true });
    } finally {
      setAsking(null);
    }
  };

  const d = load.kind === "ok" ? load.d : null;
  const status: MergeStatus = d ? mergeStatus(d) : chipStatus(pr);
  const open = (d?.state ?? pr.state ?? "OPEN") === "OPEN";
  const done = !open;
  const hostReason = unavailableReason(t, "pr.merge");
  // V0.97: a merge is bound to the head shown here; the host refuses it when the head moved.
  const head = d?.headSha || pr.head;
  const mergeReason = !open ? undefined : !status.canMerge ? status.reason : (hostReason ?? (head ? undefined : "Fyr has not read the PR's head yet"));
  const groups = useMemo(() => groupChecks(d?.checks ?? []), [d]);
  const sendReason = unavailableReason(t, "thread.send");
  const title = d?.title || pr.title || t.title;
  const number = d?.number ?? pr.number;
  // V0.sensitive-pr, Decision 0049 Pillar 4: unified SensitiveCallout, MergeBrief & MergeDialog confirmation across ActionCard, ChangeCard, PrView & MergeDialog.
  const change = t.changes.find((c) => c.pr?.url === pr.url);
  const sensitive = change?.sensitive ?? "";
  const mergeDec = findMergeDecision(t.decisions, { changeId: change?.id, prUrl: pr.url });
  const mergeDone = mergeDec ? decisionDone(mergeDec) || undefined : undefined;

  return (
    <div class={`prv${phone ? " ph" : ""}`}>
      {prs.length > 1 && (
        <div class={`prv-sw${swFade ? " fade-r" : ""}`} role="tablist" aria-label="Pull requests" ref={swRef} onKeyDown={onSwKeyDown}>
          <SlideMark at={pr.url} />
          {prs.map((item) => {
            const chip = prChip(item);
            const on = item.url === pr.url;
            const repo = multiRepo ? shortRepo(item.repo) : "";
            return (
              <button
                key={item.url}
                type="button"
                role="tab"
                aria-selected={on}
                tabIndex={on ? 0 : -1}
                class={`prv-swb ${chip.cls}${on ? " on" : ""}`}
                title={chip.title}
                onClick={() => p.onSelect(item.url)}
              >
                {repo && <span class="prv-swr">{repo}</span>}
                <span>{chip.text}</span>
              </button>
            );
          })}
        </div>
      )}
      <header class="prv-h">
        <h2 class="prv-t">
          <a href={pr.url} target="_blank" rel="noopener noreferrer">
            {title}
          </a>{" "}
          <span class="prv-num">{multiRepo && (d?.repo || pr.repo) ? `${d?.repo || pr.repo}#${number}` : `#${number}`}</span>
        </h2>
        <div class="prv-meta">
          <span class={`prv-pill ${(d?.state ?? pr.state ?? "OPEN").toLowerCase()}`}>{STATE_WORD[d?.state ?? pr.state ?? "OPEN"] ?? d?.state}</span>
          {d?.draft && <span class="prv-pill draft">Draft</span>}
          {d?.head && (
            <span class="prv-br" title={`${d.head} → ${d.base}`}>
              <span class="ell">{d.head}</span>
              <span class="arr">→</span>
              <span>{d.base}</span>
            </span>
          )}
          {d?.author && <span class="prv-by">by {d.author}</span>}
          {d && d.changedFiles !== undefined && (
            <button class="prv-size" title="Open the Changes tab" onClick={p.onChanges}>
              <span class="a">+{d.additions}</span> <span class="d">−{d.deletions}</span> · {d.changedFiles === 1 ? "1 file" : `${d.changedFiles} files`}
            </button>
          )}
        </div>
      </header>

      <div class={`prv-status ${status.tone}`} role="status">
        <span class={status.tone === "busy" ? "spin icw" : "icw"}>
          <StateIcon state={toneIcon(status.tone)} size={16} />
        </span>
        <b class="prv-st">{status.text}</b>
        <span class="prv-upd">{busy ? "Updating…" : d ? updatedLabel(d.fetchedAt, p.now) : ""}</span>
        <Button class="btn prv-ref" disabled={busy} onClick={() => fetchDetail(true)}>
          Refresh
        </Button>
      </div>

      {open && <SensitiveCallout sensitive={sensitive} done={mergeDone} />}
      {open && mergeDec && <MergeBrief d={mergeDec} hostId={t.hostId} />}

      <div class="prv-acts">
        {open && (
          <Button
            variant="primary"
            class="btn p prv-merge"
            disabled={!!mergeReason}
            title={mergeReason ?? "Choose how to merge"}
            onClick={() =>
              void askMerge({
                number: d?.number ?? pr.number,
                title,
                repo: d?.repo ?? pr.repo ?? "",
                head: d?.head,
                base: d?.base,
                sha: head,
                sensitive,
                done: mergeDone,
                decision: mergeDec,
                hostId: t.hostId,
                choose: true,
                run: (m) => merge(m ?? "squash", d?.number ?? pr.number),
              })
            }
          >
            Merge…
          </Button>
        )}
        {open && groups.failed.length > 0 && (
          <Button
            class={cx("btn", rerunning && "busy")}
            disabled={!isAvailable(t, "pr.rerunFailed") || rerunning}
            aria-busy={rerunning || undefined}
            title={rerunning ? "Re-running failed checks…" : (unavailableReason(t, "pr.rerunFailed") ?? "Re-run the failed workflow runs of the head commit")}
            onClick={() => {
              if (rerunning) return;
              setRerunning(true);
              void run("pr.rerunFailed", { pr: pr.url }, "Re-running the failed checks. The result shows in the conversation.").finally(() => setRerunning(false));
            }}
          >
            {rerunning ? "Re-running…" : "Re-run failed"}
          </Button>
        )}
        <a class="ui-btn btn" href={pr.url} target="_blank" rel="noopener noreferrer">
          Open on GitHub
        </a>
        {done && isAvailable(t, "thread.dismissPR") && (
          <Button
            class={cx("btn", dismissing && "busy")}
            disabled={dismissing}
            aria-busy={dismissing || undefined}
            title={dismissing ? "Dismissing PR…" : "The thread goes on; this PR is no longer shown"}
            onClick={() => {
              if (dismissing) return;
              setDismissing(true);
              void Promise.resolve(p.onDismiss(pr.url)).finally(() => setDismissing(false));
            }}
          >
            {dismissing ? "Dismissing…" : "Dismiss PR"}
          </Button>
        )}
      </div>
      {open && mergeReason && mergeReason !== status.text && <div class="prv-why">Merge is off: {mergeReason}.</div>}
      {note && <div class={`prv-note${note.fail ? " fail" : ""}`}>{note.text}</div>}

      {load.kind === "loading" && (
        <div class="skel-list" role="status" aria-label="Loading the PR from GitHub">
          <div class="skel-row"><span class="skel-bar w60" /><span class="skel-bar w20" /></div>
          <div class="skel-row"><span class="skel-bar w45" /><span class="skel-bar w25" /></div>
          <div class="skel-row"><span class="skel-bar w70" /><span class="skel-bar w15" /></div>
        </div>
      )}
      {load.kind === "error" && (
        <div class="prv-empty fail">
          PR details could not be loaded: {load.error}
          <div class="prv-sub">The status above comes from Fyr's last check.</div>
        </div>
      )}
      {d && (
        <>
          <Checks groups={groups} state={d.state} now={p.now} sendReason={sendReason} asking={asking} onAsk={(c, key) => void ask(key, fixCheckMessage(c), `fix ${c.name}`)} />
          {d.reviews && d.reviews.length > 0 && (
            <section class="prv-sec">
              <h3>Reviews</h3>
              <ul class="prv-revs">
                {d.reviews.map((r) => (
                  <li key={r.author}>
                    <span class={`prv-rv ${r.state.toLowerCase()}`}>
                      <b>{r.author}</b> {reviewWord(r.state)}
                    </span>
                    {r.at && <span class="prv-age">{relTime(r.at, p.now)} ago</span>}
                  </li>
                ))}
              </ul>
            </section>
          )}
          <Threads threads={d.threads} error={d.threadsError} now={p.now} sendReason={sendReason} asking={asking} onAsk={() => void ask("reviews", reviewMessage(d.threads), d.threads.length === 1 ? "address 1 review comment" : `address ${d.threads.length} review comments`)} />
          {d.labels && d.labels.length > 0 && (
            <section class="prv-sec">
              <h3>Labels</h3>
              <div class="prv-labels">
                {d.labels.map((l) => (
                  <span class="prv-label" key={l.name}>
                    <i style={l.color ? { background: `#${l.color}` } : undefined} />
                    {l.name}
                  </span>
                ))}
              </div>
            </section>
          )}
          <Description body={d.body ?? ""} />
        </>
      )}
    </div>
  );
}

function toneIcon(tone: MergeStatus["tone"]) {
  return tone === "ok" ? "settled" : tone === "fail" ? "failed" : tone === "busy" ? "working" : tone === "warn" ? "blocked" : "seen";
}

const CHECK_ICON = { fail: "failed", running: "working", pass: "settled", skipped: "seen" } as const;

function CheckRow({ c, now, children }: { c: PrCheck; now: number; children?: any }) {
  const dur = checkDuration(c, now);
  return (
    <li class={`prv-ck ${c.state}`}>
      <div class="prv-ckl">
        <span class={c.state === "running" ? "spin icw" : "icw"}>
          <StateIcon state={CHECK_ICON[c.state]} size={14} />
        </span>
        <span class="prv-ckn ell" title={c.workflow ? `${c.workflow} / ${c.name}` : c.name}>
          {c.name}
          {c.workflow && <span class="prv-wf"> · {c.workflow}</span>}
        </span>
        {dur && <span class="prv-dur">{dur}</span>}
        {c.url && (
          <a class="prv-det" href={c.url} target="_blank" rel="noopener noreferrer" aria-label={`Details of ${c.name}`}>
            Details
          </a>
        )}
      </div>
      {children}
    </li>
  );
}

function Checks({ groups, state, now, sendReason, asking, onAsk }: { groups: ReturnType<typeof groupChecks>; state?: string; now: number; sendReason?: string; asking: string | null; onAsk(c: PrCheck, key: string): void }) {
  const [showPassed, setShowPassed] = useState(false);
  const rest = [...groups.passed, ...groups.skipped];
  const total = groups.failed.length + groups.running.length + rest.length;
  const sec = checksSection(state);
  if (!total)
    return (
      <section class="prv-sec">
        <h3>{sec.heading}</h3>
        <div class="prv-sub">No checks on this PR.</div>
      </section>
    );
  return (
    <section class="prv-sec">
      <h3>{sec.heading}</h3>
      <ul class={`prv-cks${sec.history ? " history" : ""}`}>
        {groups.failed.map((c) => {
          const key = `f${c.workflow}/${c.name}`;
          return (
            <CheckRow key={key} c={c} now={now}>
              {!sec.history && (
                <button class="prv-ask" disabled={!!sendReason || asking !== null} aria-busy={asking === key || undefined} title={sendReason ?? "Sends a message to the agent with the check's link"} onClick={() => onAsk(c, key)}>
                  {asking === key ? "Sending…" : "Ask the agent to fix this check"}
                </button>
              )}
            </CheckRow>
          );
        })}
        {groups.running.map((c) => (
          <CheckRow key={`r${c.workflow}/${c.name}`} c={c} now={now} />
        ))}
        {rest.length > 0 && (
          <li class="prv-ck prv-foldrow">
            <button class="prv-ckl prv-more" aria-expanded={showPassed} onClick={() => setShowPassed(!showPassed)}>
              <span class="icw">
                <StateIcon state="settled" size={14} />
              </span>
              <span>
                {passedLabel(groups)} <span class={`prv-chev${showPassed ? " open" : ""}`} aria-hidden="true"><Chevron /></span>
              </span>
            </button>
          </li>
        )}
        {showPassed && rest.map((c) => <CheckRow key={`p${c.workflow}/${c.name}`} c={c} now={now} />)}
      </ul>
    </section>
  );
}

function Threads({ threads, error, now, sendReason, asking, onAsk }: { threads: PrThread[]; error?: string; now: number; sendReason?: string; asking: string | null; onAsk(): void }) {
  const files = useMemo(() => threadsByFile(threads), [threads]);
  const [open, setOpen] = useState<Set<string>>(() => new Set(threads.length <= 3 ? files.map((f) => f.path) : []));
  if (error)
    return (
      <section class="prv-sec">
        <h3>Review comments</h3>
        <div class="prv-sub fail">Review threads could not be loaded: {error}</div>
      </section>
    );
  if (!threads.length) return null;
  const toggle = (path: string) => {
    const n = new Set(open);
    if (n.has(path)) n.delete(path);
    else n.add(path);
    setOpen(n);
  };
  return (
    <section class="prv-sec">
      <h3>{threads.length === 1 ? "1 unresolved review comment" : `${threads.length} unresolved review comments`}</h3>
      <Button class={cx("btn prv-askall", asking === "reviews" && "busy")} disabled={!!sendReason || asking !== null} aria-busy={asking === "reviews" || undefined} title={sendReason ?? "Sends one message that lists every comment"} onClick={onAsk}>
        {asking === "reviews" ? "Sending…" : reviewAskLabel(threads.length)}
      </Button>
      <div class="prv-files">
        {files.map((f) => (
          <div class={`prv-file${open.has(f.path) ? " open" : ""}`} key={f.path}>
            <button class="prv-fh" aria-expanded={open.has(f.path)} onClick={() => toggle(f.path)} title={f.path}>
              <span class="prv-fp ell">{f.path}</span>
              <span class="prv-fc">{f.threads.length}</span>
              <span class={`prv-chev${open.has(f.path) ? " open" : ""}`} aria-hidden="true"><Chevron /></span>
            </button>
            {open.has(f.path) &&
              f.threads.map((th, i) => (
                <div class="prv-th" key={i}>
                  <div class="prv-thh">
                    <span>{th.line ? `line ${th.line}` : "file"}</span>
                    {th.outdated && <span class="prv-out">outdated</span>}
                    {th.url && (
                      <a href={th.url} target="_blank" rel="noopener noreferrer">
                        On GitHub
                      </a>
                    )}
                  </div>
                  {th.comments.map((c, k) => (
                    <div class="prv-cm" key={k}>
                      <div class="prv-cma">
                        <b>{c.author}</b>
                        {c.at && <span class="prv-age">{relTime(c.at, now)} ago</span>}
                      </div>
                      <PrCommentBody body={c.body} />
                    </div>
                  ))}
                </div>
              ))}
          </div>
        ))}
      </div>
    </section>
  );
}

function PrCommentBody({ body }: { body: string }) {
  const api = useApi();
  const dir = useDirectory();
  const box = useRef<HTMLDivElement>(null);
  const html = renderMarkdown(body, undefined, api.attachmentUrl);
  useThreadLinks(box, html);
  const onOpen = (e: Event) => openThreadLink(e, dir.openThread);
  return <div ref={box} class="md prose" onClick={onOpen} onKeyDown={onOpen} dangerouslySetInnerHTML={{ __html: html }} />;
}

function Description({ body }: { body: string }) {
  const api = useApi();
  const dir = useDirectory();
  const text = body.replace(/<!--[\s\S]*?-->/g, "").trim();
  const html = useMemo(() => (text ? renderMarkdown(text, undefined, api.attachmentUrl) : ""), [text, api.attachmentUrl]);
  const ref = useRef<HTMLDivElement>(null);
  const [all, setAll] = useState(false);
  const [long, setLong] = useState(false);
  useThreadLinks(ref, html);
  useLayoutEffect(() => {
    const el = ref.current;
    if (el) setLong(el.scrollHeight > el.clientHeight + 4);
  }, [html]);
  const onOpen = (e: Event) => openThreadLink(e, dir.openThread);
  return (
    <section class="prv-sec">
      <h3>Description</h3>
      {text ? (
        <>
          <div ref={ref} class={`md prose prv-desc${all ? "" : " cut"}`} onClick={onOpen} onKeyDown={onOpen} dangerouslySetInnerHTML={{ __html: html }} />
          {(long || all) && (
            <button class="prv-fold" onClick={() => setAll(!all)}>
              {all ? "Show less" : "Show all"} <Chevron open={!all} />
            </button>
          )}
        </>
      ) : (
        <div class="prv-sub">No description.</div>
      )}
    </section>
  );
}
