// SPEC 8.4, V0.merge-train: a host's merge trains. Fyr runs one when PRs pile up on a repo; the line says which PRs
// it holds, in merge order, and where it stands.

export interface TrainMember {
  pr: string;
  number: number;
  thread: string;
}

export interface TrainInfo {
  /** the host it runs on; a host's own state leaves it out */
  host?: string;
  repo: string;
  name: string;
  members: TrainMember[];
  /** waiting (for a heavy slot), running, bisecting, passed, broke or error */
  state: string;
  passed: number[];
  left: number[];
  culprit: number;
  note: string;
  runs: number;
  started: string;
  updated: string;
}

const nums = (v: unknown): number[] => (Array.isArray(v) ? v.filter((x): x is number => typeof x === "number") : []);
const str = (v: unknown): string => (typeof v === "string" ? v : "");

/** A host's trains from the wire (its state's `trains`, or a frame's `{trains}`), each named by the host. */
export function decodeTrains(raw: unknown, host?: string): TrainInfo[] {
  const list = Array.isArray(raw) ? raw : raw && typeof raw === "object" && Array.isArray((raw as { trains?: unknown }).trains) ? (raw as { trains: unknown[] }).trains : [];
  const out: TrainInfo[] = [];
  for (const x of list) {
    if (!x || typeof x !== "object") continue;
    const r = x as Record<string, unknown>;
    if (typeof r.name !== "string" || typeof r.state !== "string") continue;
    const members = (Array.isArray(r.members) ? r.members : [])
      .filter((m): m is Record<string, unknown> => !!m && typeof m === "object" && typeof (m as { number?: unknown }).number === "number")
      .map((m) => ({ pr: str(m.pr), number: m.number as number, thread: str(m.thread) }));
    const h = str(r.host) || host;
    out.push({
      ...(h ? { host: h } : {}),
      repo: str(r.repo),
      name: r.name,
      members,
      state: r.state,
      passed: nums(r.passed),
      left: nums(r.left),
      culprit: typeof r.culprit === "number" ? r.culprit : 0,
      note: str(r.note),
      runs: typeof r.runs === "number" ? r.runs : 0,
      started: str(r.started),
      updated: str(r.updated),
    });
  }
  return out;
}

const list = (ns: number[]): string => ns.map((n) => `#${n}`).join(" ");

/** The one train the banner shows: a running one first, else the newest. */
export function shownTrain(all: TrainInfo[]): TrainInfo | null {
  const live = (t: TrainInfo) => t.state === "waiting" || t.state === "running" || t.state === "bisecting";
  let best: TrainInfo | null = null;
  for (const t of all) {
    if (!best || (live(t) && !live(best)) || (live(t) === live(best) && Date.parse(t.updated) > Date.parse(best.updated))) best = t;
  }
  return best;
}

/** The banner's sentence and its details. `fail`: the train broke or could not run. */
export function trainLine(t: TrainInfo, multiHost: boolean): { text: string; more: string; fail: boolean; busy: boolean } {
  const where = multiHost && t.host ? ` on ${t.host}` : "";
  const repo = t.repo.split("/").pop() || t.repo;
  const all = list(t.members.map((m) => m.number));
  const head = `Merge train ${repo} ${all}${where}`;
  let state: string;
  switch (t.state) {
    case "waiting":
      state = "waiting for a build slot";
      break;
    case "running":
      state = "gate running";
      break;
    case "bisecting":
      state = `red, finding the PR that breaks it (run ${t.runs})`;
      break;
    case "passed":
      state = `passed; merge in order ${list(t.passed)}`;
      break;
    case "broke":
      state = t.culprit ? `broke on #${t.culprit}` + (t.passed.length ? `; ${list(t.passed)} passed` : "") : t.note || "broke";
      break;
    default:
      state = `could not run: ${t.note || t.state}`;
  }
  const more = [
    `Repo: ${t.repo}`,
    `In order: ${all}`,
    t.passed.length ? `Passed (merge in this order): ${list(t.passed)}` : "",
    t.left.length ? `Left out for a conflict (rebase after the train lands): ${list(t.left)}` : "",
    t.culprit ? `Breaks it: #${t.culprit}${t.note ? ` (${t.note})` : ""}` : "",
    `Gate runs: ${t.runs}`,
  ]
    .filter(Boolean)
    .join("\n");
  return { text: `${head}: ${state}`, more, fail: t.state === "broke" || t.state === "error", busy: t.state === "waiting" || t.state === "running" || t.state === "bisecting" };
}
