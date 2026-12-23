// The mock host's projects (V0.23, V0.55), its home folder for the folder picker (V0.42) and the quiet hours'
// end on the device's clock (V0.46).

import type { Project, QuietHours } from "../state/types/project.ts";
import { quietList } from "../features/snooze-quiet/quiet.ts";
import { LONG_PROJECT } from "./mock-util.ts";
import { iso } from "./mock-events.ts";

// ---- projects (V0.23, V0.55): every colour and icon kind, one folder each, and a label without a folder ----
export function mockProjects(now: number): Project[] {
  const ago = (h: number) => iso(now - h * 3600_000);
  return [
    // V0.116: an image icon the setup agent set (name and colour too); the glyph stays the fallback.
    { id: "p_web", name: "acme/web", color: "teal", icon: { kind: "line", value: "Globe" }, image: "nb1", by: { name: "owner", color: "agent", image: "agent" }, setup: { at: ago(20), thread: "t_setup" }, folder: "/home/owner/src/acme/web", profile: "claude", model: "claude-sonnet-5-5", threads: 9, lastUsed: ago(0.1),
      // V0.project-playbook
      playbookAt: ago(30),
      playbook: [
        { slot: "stage", name: "staging", how: "Automatic on merge, about 6 minutes.", url: "https://staging.example.com", probe: 'git merge-base --is-ancestor {sha} "$(curl -fsS https://staging.example.com/version)"', probeOk: true, last: { state: "waiting", exit: 1, note: "fatal: Not a valid object name", at: ago(1) }, ownerChecks: true, by: "agent", thread: "t_setup", evidence: ".github/workflows/deploy.yml", at: ago(30) },
        { slot: "stage", name: "production", how: "A release tag, cut by hand on weekdays.", url: "https://example.com", deployCmd: "gh workflow run release.yml -f sha={sha}", by: "owner", at: ago(30),
          // V0.playbook-moments
          suggest: { how: "The release workflow, started by hand.", url: "https://example.com", deployCmd: "gh workflow run release.yml -f sha={sha}", probe: 'test "$(curl -fsS https://example.com/version)" = {sha}', evidence: ".github/workflows/release.yml", thread: "t_setup", at: ago(2) } },
        { slot: "verify", how: "The owner looks at staging with the demo login; the agent runs the smoke test first.", by: "agent", thread: "t_setup", at: ago(30) },
        { slot: "issue", how: "GitHub issues in acme/web, with the Bug or Feature form.", by: "agent", thread: "t_setup", evidence: ".github/ISSUE_TEMPLATE", at: ago(30) },
      ] },
    { id: "p_ops", name: "acme/ops", color: "rose", icon: { kind: "emoji", value: "🚀" }, folder: "/home/owner/src/acme/ops", threads: 2, lastUsed: ago(1) },
    { id: "p_long", name: LONG_PROJECT, color: "indigo", icon: { kind: "monogram" }, folder: "/home/owner/src/" + LONG_PROJECT, threads: 3, lastUsed: ago(5) },
    { id: "p_dot", name: "dotfiles", color: "olive", icon: { kind: "line", value: "terminal" }, folder: "/home/owner/dotfiles", threads: 1, lastUsed: ago(2) },
    { id: "p_api", name: "acme/api", color: "sky", icon: { kind: "line", value: "server" }, folder: "/home/owner/src/acme/api", threads: 0, lastUsed: ago(30) },
    { id: "p_fyr", name: "Fyr", color: "brown", icon: { kind: "line", value: "FolderGit2" }, image: "fy1", by: { name: "agent", color: "agent", image: "agent" }, setup: { at: ago(48), thread: "t_setup" }, folder: "/home/owner/git/fyr", threads: 0, lastUsed: ago(48) },
    { id: "p_home", name: "Garden", color: "green", icon: { kind: "emoji", value: "🏡" }, threads: 1, lastUsed: ago(3) },
    { id: "p_infra", name: "acme/infra", color: "slate", icon: { kind: "line", value: "no-such-icon" }, folder: "/home/owner/src/acme/infra", threads: 1, lastUsed: ago(10) },
    { id: "p_maplab", name: "Map perf lab", color: "blue", icon: { kind: "line", value: "map" }, folder: "/home/owner/src/maplab", threads: 0, lastUsed: ago(70) },
    { id: "p_book", name: "Bokföring åt Åsa", icon: { kind: "monogram" }, color: "brown", folder: "/home/owner/ekonomi", threads: 0, lastUsed: ago(200) },
  ];
}

// V0.42: the mock folders that are git repositories (the folder picker's "Repos found").
const MOCK_REPOS = [
  "/home/owner/src/acme/web",
  "/home/owner/src/acme/web-docs",
  "/home/owner/src/acme/ops",
  "/home/owner/src/acme/api",
  "/home/owner/src/acme/infra",
  "/home/owner/src/" + LONG_PROJECT,
  "/home/owner/src/lasso-app",
  "/home/owner/dotfiles",
  "/home/owner/git/fyr",
  "/home/owner/git/fyr-folders",
  "/home/owner/git/solidcraft",
];

export const MOCK_HOME = "/home/owner";
/** A small home folder for the folder picker (V0.42). */
export function mockTree(extra: string[]): { dirs: Set<string>; repos: Set<string> } {
  const repos = new Set(MOCK_REPOS);
  const dirs = new Set<string>();
  const add = (p: string) => {
    for (let at = p; at.startsWith(MOCK_HOME); at = at.slice(0, at.lastIndexOf("/"))) dirs.add(at);
  };
  for (const p of [...repos, ...extra]) add(p);
  for (const p of ["Documents", "Downloads", "notes", "ekonomi", "git/fyr/web", "git/fyr/internal", "src/maplab", ".config/nvim", ".local/share/fyr/scratch", "src/acme/web/node_modules"]) add(`${MOCK_HOME}/${p}`);
  return { dirs, repos };
}


/** The host's QuietUntil (internal/core/quiet.go) on the device's clock, for the mock only: any window holds, and
 *  windows that follow on join, at most a week ahead. */
export function mockQuietUntil(q: Project["quiet"], now: number, manual?: string): string | undefined {
  const hm = (s: string) => /^(\d{1,2}):(\d\d)$/.exec(s ?? "");
  const keys = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
  const one = (w: QuietHours, at: number): number | null => {
    const f = hm(w.from), t = hm(w.to);
    if (!f || !t) return null;
    const span = +t[1] * 60 + +t[2] <= +f[1] * 60 + +f[2] ? 1 : 0;
    const d = new Date(at);
    for (const back of [1, 0]) {
      const day = new Date(d.getFullYear(), d.getMonth(), d.getDate() - back, 12);
      if (w.days?.length && !w.days.includes(keys[day.getDay()])) continue;
      const start = new Date(d.getFullYear(), d.getMonth(), d.getDate() - back, +f[1], +f[2]).getTime();
      const end = new Date(d.getFullYear(), d.getMonth(), d.getDate() - back + span, +t[1], +t[2]).getTime();
      if (at >= start && at < end) return end;
    }
    return null;
  };
  const list = quietList(q);
  const window = (at: number): number | null => {
    let best: number | null = null;
    for (const w of list) {
      const e = one(w, at);
      if (e !== null && (best === null || e > best)) best = e;
    }
    return best;
  };
  const stretch = (from: number): number | null => {
    let end = window(from);
    if (end === null) return null;
    for (let i = 0; i < 64 && end - from < 7 * 24 * 3600_000; i++) {
      const next = window(end);
      if (next === null || next <= end) break;
      end = next;
    }
    return end;
  };
  let end = stretch(now);
  // V0.quiet-now: a stretch started by hand, joined with a window that holds when it ends, as the host does.
  const m = manual ? Date.parse(manual) : NaN;
  if (m > now && (end === null || m > end)) {
    const next = stretch(m);
    end = next !== null && next > m ? next : m;
  }
  return end === null ? undefined : new Date(end).toISOString();
}
