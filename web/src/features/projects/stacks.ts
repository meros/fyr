// Decision 0054, V0.workspace-stacks-ui: optional, Settings-only, strictly owner-only Stacks and HostLiveSlot
// decoding, EnvSlug validation/suggestion, and owner-facing summaries. Pure.

import { arr, obj, str } from "../../api/decode.ts";
import type { HostId } from "../../state/hostid.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import type { Project } from "../../state/types/project.ts";
import type { Ask } from "../../ui/confirm.ts";
import { findProject, recordOf } from "./projects.ts";

export interface StackProject {
  projectId: string;
  envSlug: string;
}

export interface Stack {
  id: string;
  hostId: HostId;
  name: string;
  projects: StackProject[];
  tryCmd?: string;
  tryAllowed?: boolean;
  rollbackCmd?: string;
  rollbackAllowed?: boolean;
  notes?: string;
  updatedAt: string;
}

export interface HostLiveSlot {
  stackId: string;
  workspaceId: string;
  hostId: HostId;
  heads?: Record<string, string>;
  branchHeads?: Record<string, string>;
  at: string;
}

export const MAX_STACK_NAME = 80;
export const MAX_STACK_NOTES = 500;
export const MAX_STACK_CMD = 4000;
export const MAX_STACK_ENV_SLUG = 64;
export const ENV_SLUG_RE = /^[A-Z][A-Z0-9_]*$/;

export function validEnvSlug(s: string): boolean {
  return s.length > 0 && s.length <= MAX_STACK_ENV_SLUG && ENV_SLUG_RE.test(s);
}

/** Exported shell variable name for a StackProject's EnvSlug (paths are passed exclusively via exec.Cmd.Env). */
export function envVarName(slug: string): string {
  return `FYR_WS_DIR_${slug || "…"}`;
}

/** V0.stack-explains-itself: what a stack is for, the same words wherever one is made. */
export const STACK_INTRO = "A stack saves a list of projects for other workspaces. A workspace works without one.";

/** What is wrong with each project's folder name, in the order of items; null when it is fine. */
export function stackNameProblems(items: readonly StackProject[]): (string | null)[] {
  const slugs = items.map((it) => it.envSlug.trim());
  return slugs.map((s) => {
    if (!s) return "Give it a name.";
    if (!validEnvSlug(s)) return "Start with a letter, then use only A–Z, 0–9 and _.";
    return slugs.filter((x) => x === s).length > 1 ? `Two projects are named ${s}. Change one.` : null;
  });
}

/** Whether the folder names show: always when one is wrong, else as the owner pressed, else when a command is typed. */
export function stackNamesOpen(bad: boolean, hasCommand: boolean, pressed: boolean | null): boolean {
  return bad || (pressed ?? hasCommand);
}

/** The project whose normal folder a stack's commands start in, by name (workspace_try.go: the first of the stack). */
function startsIn(items: readonly StackProject[], projects: readonly Project[]): string {
  const [first] = stackProjectNames({ projects: items.slice(0, 1) }, projects);
  return first ? `the normal folder of ${first}, the first project` : "the normal folder of the first project";
}

export function tryCommandHelp(items: readonly StackProject[], projects: readonly Project[]): string {
  return `Try combines each project’s unfinished branches in a copy, then runs this in ${startsIn(items, projects)}. It needs your permission first.`;
}

export function rollbackCommandHelp(items: readonly StackProject[], projects: readonly Project[]): string {
  return `Undoes a Try. It runs in ${startsIn(items, projects)}, and needs your permission first.`;
}

/** A sample command that runs the changed script: it goes to the first project's combined copy, not its normal folder. */
export function stackSampleCommand(items: readonly StackProject[], script: string): string {
  const slug = items[0]?.envSlug.trim() ?? "";
  return `cd "$${envVarName(validEnvSlug(slug) ? slug : "NAME")}" && ${script}`;
}

/** Derive a valid, unique shell-safe EnvSlug (^[A-Z][A-Z0-9_]*$) from a project name, matching internal/core/stack.go. */
export function suggestEnvSlug(name: string, used: ReadonlySet<string> = new Set()): string {
  let out = "";
  let prevUnderscore = false;
  for (const ch of name.trim().toUpperCase()) {
    if ((ch >= "A" && ch <= "Z") || (ch >= "0" && ch <= "9")) {
      out += ch;
      prevUnderscore = false;
    } else if (!prevUnderscore && out.length > 0) {
      out += "_";
      prevUnderscore = true;
    }
  }
  let base = out.replace(/^_+|_+$/g, "");
  if (!base) base = "PROJ";
  if (base[0] < "A" || base[0] > "Z") base = `P_${base}`;
  if (base.length > MAX_STACK_ENV_SLUG - 4) base = base.slice(0, MAX_STACK_ENV_SLUG - 4).replace(/_+$/g, "");
  let cand = base;
  for (let i = 2; used.has(cand); i++) cand = `${base}_${i}`;
  return cand;
}

/** Auto-suggest ordered StackProjects with unique EnvSlugs for a list of project IDs. */
export function buildStackProjects(projectIds: readonly string[], projects: readonly Project[]): StackProject[] {
  const used = new Set<string>();
  const out: StackProject[] = [];
  for (const pid of projectIds) {
    if (!pid || out.some((x) => x.projectId === pid)) continue;
    const pr = recordOf(projects as Project[], pid) ?? findProject(projects as Project[], pid);
    const slug = suggestEnvSlug(pr?.name || pid, used);
    used.add(slug);
    out.push({ projectId: pid, envSlug: slug });
  }
  return out;
}

export function stackNameError(name: string): string | null {
  const trimmed = name.trim().replace(/\s+/g, " ");
  if (!trimmed) return "A stack needs a name.";
  if ([...trimmed].length > MAX_STACK_NAME) return `Stack name is at most ${MAX_STACK_NAME} characters.`;
  return null;
}

export function stackNotesError(notes: string): string | null {
  const trimmed = notes.trim();
  if ([...trimmed].length > MAX_STACK_NOTES) return `Notes are at most ${MAX_STACK_NOTES} characters.`;
  return null;
}

export function stackCmdError(cmd: string, label: string): string | null {
  const trimmed = cmd.trim();
  if ([...trimmed].length > MAX_STACK_CMD) return `${label} is at most ${MAX_STACK_CMD} characters.`;
  return null;
}

/** Validate ordered StackProjects: non-empty, unique projects, valid & unique EnvSlugs. Returns first error or null. */
export function stackProjectsError(items: readonly StackProject[]): string | null {
  if (!items.length) return "A stack needs at least one project.";
  const seenProj = new Set<string>();
  const seenSlug = new Set<string>();
  for (const it of items) {
    const pid = it.projectId.trim();
    const slug = it.envSlug.trim();
    if (!pid) return "Each stack project needs a project.";
    if (seenProj.has(pid)) return "Each project can appear only once in a stack.";
    seenProj.add(pid);
    if (!validEnvSlug(slug)) return slug ? `The folder name “${slug}” must start with a letter and use only A–Z, 0–9 and _.` : "Each project needs a folder name.";
    if (seenSlug.has(slug)) return `Two projects have the folder name “${slug}”.`;
    seenSlug.add(slug);
  }
  return null;
}

function decodeStringMap(raw: unknown): Record<string, string> | undefined {
  const o = obj(raw);
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(o)) if (typeof v === "string" && v) out[k] = v;
  return Object.keys(out).length ? out : undefined;
}

export function decodeStacks(raw: unknown, host: HostId): Stack[] {
  const list = Array.isArray(raw) ? raw : arr<unknown>(obj(raw).stacks);
  return list.flatMap((x): Stack[] => {
    const s = obj(x);
    const id = str(s.id);
    if (!id) return [];
    const projects = arr<unknown>(s.projects).flatMap((p): StackProject[] => {
      const po = obj(p);
      const projectId = str(po.projectId);
      const envSlug = str(po.envSlug);
      return projectId ? [{ projectId, envSlug }] : [];
    });
    const tryCmd = str(s.tryCmd);
    const rollbackCmd = str(s.rollbackCmd);
    const notes = str(s.notes);
    return [
      {
        id,
        hostId: host,
        name: str(s.name),
        projects,
        ...(tryCmd ? { tryCmd } : {}),
        ...(s.tryAllowed === true ? { tryAllowed: true } : {}),
        ...(rollbackCmd ? { rollbackCmd } : {}),
        ...(s.rollbackAllowed === true ? { rollbackAllowed: true } : {}),
        ...(notes ? { notes } : {}),
        updatedAt: str(s.updatedAt),
      },
    ];
  });
}

export function decodeLiveSlots(raw: unknown, host: HostId): HostLiveSlot[] {
  const list = Array.isArray(raw) ? raw : arr<unknown>(obj(raw).liveSlots);
  return list.flatMap((x): HostLiveSlot[] => {
    const s = obj(x);
    const stackId = str(s.stackId);
    const workspaceId = str(s.workspaceId);
    if (!stackId || !workspaceId) return [];
    const heads = decodeStringMap(s.heads);
    const branchHeads = decodeStringMap(s.branchHeads);
    return [
      {
        stackId,
        workspaceId,
        hostId: host,
        ...(heads ? { heads } : {}),
        ...(branchHeads ? { branchHeads } : {}),
        at: str(s.at),
      },
    ];
  });
}

export function stackProjectNames(stack: Pick<Stack, "projects">, projects: readonly Project[]): string[] {
  return stack.projects.map((sp) => {
    const pr = recordOf(projects as Project[], sp.projectId) ?? findProject(projects as Project[], sp.projectId);
    return pr?.name ?? sp.envSlug ?? sp.projectId;
  });
}

/** Friendly host name for owner-facing copy (INFORMATION.md Rule 3: never hardcoded "laptop"). */
export function hostDisplayName(hostId: HostId | string | undefined, hosts: readonly Pick<HostInfo, "id" | "name">[] | undefined): string {
  if (hostId && hosts?.length) {
    const found = hosts.find((h) => h.id === hostId)?.name;
    if (found) return found;
  }
  return "this host";
}

/** Compact owner-facing summary for a Stack row in Settings → Projects. */
export function stackSummary(stack: Stack, projects: readonly Project[], liveSlot?: HostLiveSlot): string {
  const names = stackProjectNames(stack, projects).join(" · ");
  const parts: string[] = [];
  if (names) parts.push(names);
  if (liveSlot) parts.push("Live now");
  if (stack.tryCmd) parts.push(stack.tryAllowed ? "Try allowed" : "Try needs approval");
  if (stack.rollbackCmd) parts.push(stack.rollbackAllowed ? "Rollback allowed" : "Rollback needs approval");
  return parts.join(" · ") || "No projects";
}

/** Danger confirmation ask for deleting a Stack. */
export function deleteStackAsk(stack: Pick<Stack, "name">, liveSlot: HostLiveSlot | undefined, hostName: string): Ask {
  const bits = [
    liveSlot ? `This stack is currently live on ${hostName}; deleting it clears its live slot record.` : "",
    "Workspaces that used this stack stay open with their projects intact, without a stack attached.",
  ].filter(Boolean);
  return {
    title: `Delete stack “${stack.name}”?`,
    text: bits.join(" "),
    confirm: "Delete stack",
    danger: true,
  };
}
