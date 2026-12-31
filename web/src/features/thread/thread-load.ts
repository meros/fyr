// V0.thread-load-header: the thread header's two meters (CPU in cores and memory with its peak, each with a ten-minute
// sparkline) and the breakdown a press opens (the processes in the thread's cgroup). Pure.
import { cpuText, gbText, HOT_MEM_BYTES, type HostLoad } from "../hosts/host-load.ts";

/** One point of a thread's history as its host keeps it: mean cores over the point, memory at its end. */
export interface LoadPoint {
  at: string;
  cpu?: number;
  memory: number;
}

/** The processes of one command in one leaf of the thread's cgroup ("cli", "job", ...; "" for the cgroup itself). */
export interface ProcLoad {
  name: string;
  command: string;
  group?: string;
  count: number;
  cpu?: number;
  memory: number;
}

/** supported is false on a host without the cgroup tree: it has no breakdown. */
export interface ThreadProcs {
  supported: boolean;
  at?: string;
  procs: ProcLoad[];
}

/** GET /api/threads/{id}/load. */
export interface ThreadLoadReply {
  /** seconds between two points */
  every: number;
  history: LoadPoint[];
  peak?: number;
  procs?: ThreadProcs;
}

const num = (v: unknown): number | undefined => (typeof v === "number" && Number.isFinite(v) ? v : undefined);
const str = (v: unknown): string => (typeof v === "string" ? v : "");
const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" ? (v as Record<string, unknown>) : {});

/** The reply as the front reads it: lists are lists, a missing figure is absent. */
export function decodeThreadLoad(raw: unknown): ThreadLoadReply {
  const o = rec(raw);
  const history = (Array.isArray(o.history) ? o.history : []).map((x) => {
    const p = rec(x);
    return { at: str(p.at), cpu: num(p.cpu), memory: num(p.memory) ?? 0 };
  });
  let procs: ThreadProcs | undefined;
  if (o.procs !== undefined && o.procs !== null) {
    const p = rec(o.procs);
    procs = {
      supported: p.supported === true,
      at: str(p.at) || undefined,
      procs: (Array.isArray(p.procs) ? p.procs : []).map((x) => {
        const r = rec(x);
        return { name: str(r.name), command: str(r.command), group: str(r.group) || undefined, count: num(r.count) ?? 1, cpu: num(r.cpu), memory: num(r.memory) ?? 0 };
      }),
    };
  }
  return { every: num(o.every) ?? 15, history, peak: num(o.peak), procs };
}

type ThreadRow = HostLoad["threads"][number];

/** A thread's row in any host's load; null when no host reads it (a host without cgroups or a process tree). */
export function threadRow(list: HostLoad[], id: string): ThreadRow | null {
  for (const h of list) {
    const t = h.threads?.find((x) => x.id === id);
    if (t) return t;
  }
  return null;
}

/** A thread at or above this many cores is coloured, as on its inbox row (host-load.ts HOT_CORES). */
const HOT_CORES = 2;

/** V0.calm-5x: whether a thread's resource usage warrants surfacing in the thread header (hot CPU, high memory,
 *  memory-guard pause, or sustained CPU pressure). Calm threads show their sparklines inside Details instead. */
export function isThreadLoadAbnormal(row: ThreadRow | null): boolean {
  if (!row) return false;
  return (row.cpu ?? 0) >= HOT_CORES || row.memory >= HOT_MEM_BYTES || !!row.paused || (row.cpuPressure ?? 0) >= 20;
}

export interface Meter {
  text: string;
  /** the label over the figure */
  label: string;
  hot: boolean;
  /** the sparkline's values, oldest first; undefined is a gap */
  spark: (number | undefined)[];
  /** the value the sparkline's top stands for */
  max: number;
}

/** "6.1 GB", "380 MB": memory as the header shows it. */
export function memText(b: number): string {
  return b >= 1e9 ? gbText(b) : `${Math.round(b / 1e6)} MB`;
}

/** The two meters from the live row (the load every client polls) and the host's history; the live reading is the
 *  sparkline's last point, so it moves with every poll. null before the host reads the thread. */
export function headerMeters(row: ThreadRow | null, reply: ThreadLoadReply | null): { cpu: Meter; mem: Meter } | null {
  if (!row) return null;
  const h = reply?.history ?? [];
  const cpuSpark = [...h.map((p) => p.cpu), row.cpu];
  const memSpark = [...h.map((p) => p.memory), row.memory];
  const peak = Math.max(row.peak ?? 0, reply?.peak ?? 0);
  const cpuMax = Math.max(HOT_CORES, ...cpuSpark.map((v) => v ?? 0));
  const memMax = Math.max(peak, ...memSpark);
  return {
    cpu: { label: "CPU · 10 min", text: row.cpu === undefined ? "…" : cpuText(row.cpu), hot: (row.cpu ?? 0) >= HOT_CORES, spark: cpuSpark, max: cpuMax },
    mem: { label: peak > 0 ? `Memory · peak ${memText(peak)}` : "Memory · 10 min", text: memText(row.memory), hot: false, spark: memSpark, max: memMax },
  };
}

/** The sparkline as SVG polyline segments over w×h (a gap breaks the line); the newest point at the right edge, one
 *  slot per point of a full ten minutes, so a short history starts part way in. */
export function sparkLines(values: (number | undefined)[], w: number, h: number, max: number, slots = 41): string[] {
  const n = Math.max(slots, values.length);
  const step = w / Math.max(1, n - 1);
  const off = n - values.length;
  const out: string[] = [];
  let cur: string[] = [];
  values.forEach((v, i) => {
    if (v === undefined) {
      if (cur.length) out.push(cur.join(" "));
      cur = [];
      return;
    }
    const x = (off + i) * step;
    const y = h - 1 - (max > 0 ? Math.min(1, Math.max(0, v / max)) : 0) * (h - 2);
    cur.push(`${x.toFixed(1)},${y.toFixed(1)}`);
  });
  if (cur.length) out.push(cur.join(" "));
  // A single point draws a short tick so it shows.
  return out.map((s) => (s.includes(" ") ? s : `${(Number(s.split(",")[0]) - 1).toFixed(1)},${s.split(",")[1]} ${s}`));
}

/** The leaf a process runs in, in the owner's words. */
export function groupText(g: string | undefined): string {
  if (!g) return "";
  const leaf = g.split("/")[0];
  if (leaf === "cli") return "agent";
  if (leaf === "job") return "heavy job";
  if (leaf === "undeclared") return "undeclared";
  return leaf.replace(/\.(service|scope)$/, "");
}

export interface ProcRow {
  /** "go ×3" */
  name: string;
  /** "agent", "heavy job", a service's name; "" for the thread's own cgroup */
  where: string;
  /** the first command line, for its tooltip */
  command: string;
  cpu: string;
  mem: string;
  hot: boolean;
}

/** The breakdown's rows, as the host sorted them (CPU, then memory). */
export function procRows(p: ThreadProcs): ProcRow[] {
  return p.procs.map((x) => ({
    name: x.count > 1 ? `${x.name} ×${x.count}` : x.name,
    where: groupText(x.group),
    command: x.command,
    cpu: x.cpu === undefined ? "…" : x.cpu.toFixed(1),
    mem: memText(x.memory),
    hot: (x.cpu ?? 0) >= HOT_CORES,
  }));
}

/** The breakdown's line when there are no rows. */
export function procsEmpty(p: ThreadProcs | undefined, failed: boolean): string | null {
  if (failed) return "The host did not answer.";
  if (!p) return "Reading the processes…";
  if (!p.supported) return "This host cannot track processes per thread.";
  if (p.procs.length === 0) return "No processes run in this thread now.";
  return null;
}
