// V0.state-colors: the four state hues (beam, signal, harbour, calm) are used through their emphasis tiers, every
// custom property a stylesheet reads exists, and the nine row states keep their colours: four hues, the rest neutral.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const src = new URL("../src/", import.meta.url).pathname;
function files(dir: string, ext: RegExp): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name), ext) : ext.test(e.name) ? [join(dir, e.name)] : [],
  );
}
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");
const css = files(src, /\.css$/).map((p) => ({ name: p.slice(src.length), text: strip(readFileSync(p, "utf8")) }));
const ts = files(src, /\.tsx?$/).map((p) => readFileSync(p, "utf8")).join("\n");

test("a state hue is mixed only where its tiers are defined (base.css, the skins)", () => {
  const bad = css
    .filter((s) => s.name !== "base.css" && s.name !== "ui/themes.css")
    .flatMap((s) => [...s.text.matchAll(/color-mix\(in srgb, ?var\(--(signal-ink|harbour|calm|beam)\)[^)]*\)/g)].map((m) => `${s.name}: ${m[0]}`));
  assert.deepEqual(bad, [], "write var(--<hue>-wash|tint|border) (design/system/README.md, Colour)");
});

test("every custom property a stylesheet reads is defined in a stylesheet or set by the client", () => {
  const defined = new Set([
    ...css.flatMap((s) => [...s.text.matchAll(/(--[\w-]+)\s*:/g)].map((m) => m[1])),
    ...[...ts.matchAll(/["'`](--[\w-]+)["'`]|(--[\w-]+)\s*:/g)].map((m) => m[1] ?? m[2]),
  ]);
  const missing = [...new Set(css.flatMap((s) => [...s.text.matchAll(/var\((--[\w-]+)/g)].map((m) => `${s.name}: ${m[1]}`)))].filter(
    (u) => !defined.has(u.split(": ")[1]),
  );
  assert.deepEqual(missing, [], "an undefined property silently falls back (or draws nothing)");
});

test("the row states: four hues, the rest neutral", () => {
  const base = css.find((s) => s.name === "base.css")!.text;
  const colour = (cls: string) => base.match(new RegExp(`\\.${cls}(?:,[^{]*)?\\{color:var\\((--[\\w-]+)\\)`))?.[1];
  assert.deepEqual(
    { ask: colour("s-ask"), fail: colour("s-fail"), block: colour("s-block"), done: colour("s-done"), set: colour("s-set"), work: colour("s-work") },
    { ask: "--beam-icon", fail: "--signal-ink", block: "--harbour", done: "--ink", set: "--calm", work: "--ink-muted" },
  );
  assert.match(base, /\.s-work,\.s-wait,\.s-seen,\.s-snz,\.s-arch\{color:var\(--ink-muted\)\}/);
});

// V0.calm-chrome: red (signal) means something failed and needs the owner, amber (beam) means needs you. Every rule
// outside the palette's own definitions (base.css :root and the themes, the kit's tones in ui/) that reads either hue is
// named here with what it means; a new use must say which of these it is, and a use that goes away leaves the list.
// A colour that is always on stops meaning anything: load, CPU, quota and the Settings and Changes counts are neutral.
const FAILED = [
  ".s-fail", ".crash", ".runmark.fail .rm", ".dbn.fail", ".dbn.fail .dbn-dot", ".dbn-b.dbn-now", ".chc.fail", ".chcond li.fail",
  ".chsens", ".offrun.fail", ".bderr", ".chst.failed", ".bdtrain.fail", ".bdtrain.fail .bdtst", ".bdtdot.fail", ".bdtms.fail",
  ".err", ".tk.failed .tkl", ".att-chip.error", ".att-chip.error .att-m", ".tlt.err,.tlerr", ".tlout.err", ".ql.fail .qlh", ".mst.fail .msth",
  ".snzy", ".pform input[aria-invalid=true]", ".sqerr", ".sys.stuck", ".runc.failed", ".runc-res.failed", ".g-short", ".lftb-b .err",
  ".st-k.failed", ".invc", ".invc-n .err", ".m-toast.err", ".m-chip.prc.fail", ".chip.prc.fail", ".tdst.fail", ".m-kvrow .tdst.fail", ".pbrun .warn", ".pbstate.bad::before",
  ".pbp.bad .pbp-n::before", ".pbp.bad", ".pbp.bad .pbp-w,.pbp.ask .pbp-w", ".rail .foot.offline i", ".pr.fail", ".hostf .srcl.hbad",
  ".sg-f.err", ".sr-d.err", ".sr-d .cwarn", ".sr.bad", ".note-err", ".hdot.warn", ".note.bad", ".seterr", ".tag.mcpst.failed",
  ".hj.w .hj-w", ".sg-sum.bad", ".sg-rval.bad" /* V0.project-settings-summary: the row of a shut section, as .sg-sum */, ".fldfail", ".chg-empty.fail,.chg-note.fail", ".chg-ci.fail", ".chg-rr.dropped .chg-rk",
  ".prv-swb.fail", ".prv-swb.on.fail", ".prv-status.fail", ".prv-status.fail .prv-st", ".prv-note.fail,.prv-sub.fail,.prv-empty.fail",
  ".prv-ck.fail .prv-ckn", ".prv-rv.changes_requested", ".al .err", ".sys.fail", ".toast.err", ".hq-err", ".tile:has(.s-fail)",
  ":is(.pr,.chip.pr,.m-chip.prc).fail", ".st-off .st-ch", ".st-down" /* the host cannot be reached */, ".bdqp.fail",
];
/** a press that destroys or removes, and a diff's removed lines: red by convention, not a state */
const DESTROYS = [
  ".btn.bad", ".chpark:hover", ".btn.p.danger,.m-bt.p.danger", ".pbe .sbar .btn.pbrm:hover", ".danger-z .sg-c", ".btn.danger",
  ".hq-acts .btn.danger", ".chg", ".chg-st.deleted", ".chg-n .d", ".dl.del .sg", ".prv-size .d",
  ".mb-diff .r" /* V0.merge-brief: a removed line in a merge card's hunk */,
];
const NEEDS_YOU = [
  ".s-ask", ".chneed", ".pbe-f" /* V0.project-settings-summary: what in a playbook entry waits for the owner */, ".beamdot", ".bdcol.needs h3", ".cv-jn", ".runc", ".runc-root.no", ".runc-anchor-go", ".runc-anchor:hover" /* V0.one-decision: the line that points at a waiting Run card */, ".und-ic", ".tund",
  ".rail .rund", ".undb", ".undb-b b", ".ql.und .qlh", ".m-bdg", ".m-ah:not(.ui-card-h)", ".m-ah b", ".m-dots i", ".m-dots i.on", ".m-lsheet .mlsl li.und", ".ri.att .n", ".sti.att,.sti.att .stc",
  ".sti.att .n", ".pst.needs-login,.pst.needs-key", ".ah", ".ah b", ".ah .qn", ".ap-badge", ".ah:not(.ui-card-h),.m-ah:not(.ui-card-h)",
  ".tile:has(.s-ask)", "from" /* @keyframes arr-wash: an arrived ask's wash fades */,
  ".st-cnt", ".st-cs b.s-ask,.st-nls.s-ask" /* the status screen's next decision */, ".pfd", ".lc.att" /* a project or lens that waits for you */, ".cu-ask .cu-k" /* the catch-up line of what a thread asks */,
  '.lamp-halo[data-lit="on"]' /* the logo's lamp while Your move is above zero */,
  // the memory guard froze or held a job: Run now or Cancel is the owner's (guard-ui.tsx, heavy-queue-ui.tsx)
  ".g-hatch-bg", ".g-hatch", ".g-frozen", ".g-n", ".g-dot.live", ".hqc.hq-held,.hqc.hq-killed,.hqc.hq-paused",
  ".hq-r.hq-held .hq-s,.hq-r.hq-killed .hq-s,.hq-r.hq-paused .hq-s",
];
/** uses left for the threads that own those surfaces (the conversation, the timeline, the heavy queue): each is a
 *  known exception to "beam means needs you", to be moved, not copied */
const LATER = [
  ".you" /* the owner's own message */, ".tl.rec .ic.s-fail", ".tl.rec .tlerr" /* a failure the group got past (#91) */,
  ".hq-f" /* "moved first" in the heavy queue */,
];

test("signal and beam are used only where something failed or needs the owner (the allowlist)", () => {
  const allowed = new Set([...FAILED, ...DESTROYS, ...NEEDS_YOU, ...LATER]);
  const used = new Map<string, string>();
  for (const s of css) {
    if (s.name.startsWith("ui/")) continue; // the kit's tones (err, beam) are chosen per use in the components
    for (const m of s.text.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      const sel = m[1].trim().replace(/\s+/g, " ");
      if (/^:root|data-theme|^\[data-skin|^html\[/.test(sel)) continue; // the palette's definitions
      if (/var\(--(signal|beam)[\w-]*\)/.test(m[2])) used.set(sel, s.name);
    }
  }
  const stray = [...used].filter(([sel]) => !allowed.has(sel)).map(([sel, f]) => `${f}: ${sel}`);
  assert.deepEqual(stray, [], "red is for failed, amber for needs you; load, CPU and counts stay neutral (design/system/README.md, State colour)");
  const stale = [...allowed].filter((sel) => !used.has(sel));
  assert.deepEqual(stale, [], "the selector no longer uses signal or beam: take it off the list");
});

test("the Settings and Changes counts are neutral, never red or amber", () => {
  const read = (p: string) => readFileSync(join(src, p), "utf8");
  for (const p of ["inbox.tsx", "settings/settings-entry.tsx"]) assert.doesNotMatch(read(p), /<Badge tone="(err|beam)"[^>]*class="rb"/, p);
  assert.doesNotMatch(read("settings/settings-ui.tsx"), /pst needs-login">\{badges/, "the nav's counts");
});
