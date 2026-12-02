// SPEC 8.4, V0.merge-train: a host's merge trains. Fyr runs one when PRs pile up on a repo. V0.train-home: they show in the
// Changes board (train-ui.tsx), with a mark on the rail's Changes button (the phone's More) while one runs.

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
  /** waiting (for a heavy slot), testing, bisecting, passed, broke or error */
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

const isLive = (t: TrainInfo) => t.state === "waiting" || t.state === "testing" || t.state === "bisecting";

/** V0.train-home: a train that runs now (waiting for a slot, testing or bisecting): the rail's mark on Changes. */
export function liveTrain(all: TrainInfo[]): TrainInfo | null {
  return all.find(isLive) ?? null;
}

/** The trains the Changes board shows: running ones first, then the newest. The host keeps an ended train only while a
 * member is still open on its tested head (V0.train-home). */
export function boardTrains(all: TrainInfo[]): TrainInfo[] {
  return [...all].sort((a, b) => Number(isLive(b)) - Number(isLive(a)) || Date.parse(b.updated) - Date.parse(a.updated));
}

/** Where the train stands, in a few words. `fail`: it broke or could not run; `busy`: it runs. */
export function trainState(t: TrainInfo): { text: string; fail: boolean; busy: boolean } {
  let text: string;
  switch (t.state) {
    case "waiting":
      text = "waiting for a build slot";
      break;
    case "testing":
      text = "gate running";
      break;
    case "bisecting":
      text = `red, finding the PR that breaks it (run ${t.runs})`;
      break;
    case "passed":
      text = `passed; merges in order ${list(t.passed)}`;
      break;
    case "broke":
      text = t.culprit ? `broke on #${t.culprit}` + (t.passed.length ? `; ${list(t.passed)} passed` : "") : t.note || "broke";
      break;
    default:
      text = `could not run: ${t.note || t.state}`;
  }
  return { text, fail: t.state === "broke" || t.state === "error", busy: isLive(t) };
}

/** One member's place in the train: passed, breaks it, left out for a conflict, or waiting for the gate. */
export function memberState(t: TrainInfo, n: number): { text: string; tone: "ok" | "fail" | "wait" } {
  if (t.passed.includes(n)) return { text: "passed", tone: "ok" };
  if (t.culprit === n) return { text: "breaks it", tone: "fail" };
  if (t.left.includes(n)) return { text: "conflict: rebase after it lands", tone: "fail" };
  if (isLive(t)) return { text: "in the gate", tone: "wait" };
  return { text: "joins the next train", tone: "wait" };
}

/** The rail's and the phone menu's words for a running train. */
export function trainMark(t: TrainInfo, multiHost: boolean): string {
  const repo = t.repo.split("/").pop() || t.repo;
  const where = multiHost && t.host ? ` on ${t.host}` : "";
  return `Merge train ${repo} ${list(t.members.map((m) => m.number))}${where}: ${trainState(t).text}`;
}
