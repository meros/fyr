// SPEC 0.5 V0.50: Settings → Providers, as words and command arguments. Pure.
import type { Profile, Project } from "./types.ts";
import { move } from "./reorder.ts";
import { ago, shortModel } from "./format.ts";

interface ProviderModel {
  id: string;
  name?: string;
  efforts?: string[];
}

type ProviderKind = "claude-account" | "agy-account" | "pi-account" | "endpoint";

export interface ProviderDTO {
  id: string;
  /** the project ids on its host it is limited to; none is every project */
  projects?: string[];
  /** Decision 0047, V0.project-groups: the group ids it is limited to */
  groups?: string[];
  name: string;
  kind: ProviderKind;
  cli: string;
  color?: string;
  auth: string;
  configDir?: string;
  baseURL?: string;
  modelEnv?: Record<string, string>;
  models: ProviderModel[];
  defaultModel?: string;
  defaultEffort?: string;
  efforts: string[];
  quota: string;
  status: "ready" | "needs-login" | "needs-key";
  need?: string;
  keySet: boolean;
  keyLast4?: string;
  keyFrom?: string;
  imported?: string;
  /** an account that logs in with a token from `claude setup-token` only */
  tokenLogin?: boolean;
  threads: number;
  /** V0.53: a Claude account; it can log in through Fyr */
  canLogin?: boolean;
  /** V0.53: its current or recent login (never a token or the code) */
  login?: LoginDTO;
  /** V0.120: what the provider reports; `models` is the part that is on, in the owner's order */
  catalog?: CatalogModel[];
  /** V0.120: the last successful check (absent: never), why the last one failed, and whether one runs now */
  checkedAt?: string;
  checkError?: string;
  /** the last check is only Fyr's known list: the CLI named its aliases only (found live 16 Nov) */
  checkNote?: string;
  checking?: boolean;
  /** V0.provider-mcp: the MCP servers its CLI keeps; absent when its CLI has none Fyr can manage (Antigravity) */
  mcp?: MCPDTO;
}

/** V0.provider-mcp: one MCP server as the provider's CLI sees it. Never a header or env value. */
export interface MCPServer {
  name: string;
  scope: "user" | "local" | "project" | "plugin" | "connector" | "other";
  transport: "stdio" | "http" | "sse";
  /** the URL or the command line, secrets redacted */
  target?: string;
  status: "connected" | "needs-auth" | "failed" | "pending" | "unknown";
  reason?: string;
  /** names only */
  headers?: string[];
  env?: string[];
}

/** V0.provider-mcp: a provider's MCP section. */
export interface MCPDTO {
  servers: MCPServer[];
  /** when the last list ended (absent: never this run of the host) */
  checkedAt?: string;
  error?: string;
  listing?: boolean;
  /** the CLI's user config file the servers are kept in, e.g. ~/.claude.json */
  config: string;
  /** the other providers that read the same config */
  sharedWith?: string[];
  /** a server's sign-in that runs or just ended */
  login?: LoginDTO;
}

/** V0.120: one model the provider reports. `new` already has its 14 days applied. */
export interface CatalogModel {
  id: string;
  name?: string;
  efforts?: string[];
  firstSeen: string;
  new?: boolean;
  gone?: boolean;
  manual?: boolean;
}

/** V0.53: a login Fyr runs with the CLI. */
export interface LoginDTO {
  kind: "token" | "folder" | "mcp";
  state: "starting" | "waiting" | "checking" | "done" | "failed" | "cancelled" | "timeout";
  /** V0.provider-mcp: the MCP server a "mcp" sign-in is for */
  server?: string;
  url?: string;
  message?: string;
  expires: string;
}

export interface FoundDTO {
  id: string;
  name: string;
  kind: ProviderKind;
  cli?: string;
  source: string;
  configDir?: string;
  baseURL?: string;
  models: ProviderModel[];
  defaultModel?: string;
  quotaKind?: string;
  keyFrom?: string;
  loggedIn?: boolean;
  status: ProviderDTO["status"];
  note?: string;
  imported: boolean;
}

export const STATUS_TEXT: Record<ProviderDTO["status"], string> = {
  ready: "Ready",
  "needs-login": "Needs a login",
  "needs-key": "Needs a key",
};

export function kindLabel(kind: string, cli?: string): string {
  if (kind === "endpoint") return cli === "agy" ? "Antigravity (API key)" : cli === "pi" ? "Pi (API key)" : "Claude (custom endpoint)";
  if (kind === "agy-account") return "Antigravity account";
  if (kind === "pi-account") return "Pi account";
  return "Claude account";
}

/** "~/.claude" or "~/.gemini" for the main account, the folder otherwise, or the endpoint's host (a pi key without
 *  one: the pi provider it is for). */
export function whereText(p: { kind: string; cli?: string; configDir?: string; baseURL?: string; tokenLogin?: boolean; modelEnv?: Record<string, string> }): string {
  if (p.kind === "endpoint") {
    if (!p.baseURL && p.cli === "agy") return "Gemini API";
    if (!p.baseURL && p.cli === "pi") return p.modelEnv?.PI_PROVIDER || "pi";
    try {
      return p.baseURL ? new URL(p.baseURL).host : "no endpoint";
    } catch {
      return p.baseURL ?? "";
    }
  }
  if (p.kind === "agy-account") return p.configDir || "~/.gemini";
  if (p.kind === "pi-account") {
    const plan = p.modelEnv?.PI_PROVIDER;
    return (plan ? piPlanLabel(plan) + " · " : "") + (p.configDir || "~/.pi/agent");
  }
  if (p.tokenLogin) return "token login"; // V0.50: the token is the account, not the folder
  return p.configDir || "~/.claude";
}

/** The API key or login token row's line: "Set · ••••4f2a", "From OPENROUTER_API_KEY · ••••4f2a"; "" when none is set.
 *  What the owner sees of a key: never the key. */
export function keySetLine(p: Pick<ProviderDTO, "keySet" | "keyLast4" | "keyFrom">): string {
  if (!p.keySet) return "";
  const tail = p.keyLast4 ? ` · ••••${p.keyLast4}` : "";
  return p.keyFrom ? `From ${p.keyFrom}${tail}` : `Set${tail}`;
}

/** V0.settings-ia: the Kind choice of Add provider says what the owner has in hand (an endpoint and a key), where the
 *  list's kindLabel says what it runs on. */
export function kindChoiceLabel(kind: string, cli?: string): string {
  if (kind === "endpoint") return cli === "agy" ? "Gemini API with a key (Antigravity)" : cli === "pi" ? "A model provider's key (pi)" : "API endpoint with a key (Anthropic-compatible)";
  return kindLabel(kind, cli);
}

/** V0.settings-ia: the provider Add provider just made, so the form lands on its page: the one id the list has now and
 *  had not before; with several (another device added one meanwhile) the one of that name; none when it cannot tell. */
export function newProviderId(before: string[], after: { id: string; name: string }[], name: string): string | undefined {
  const fresh = after.filter((p) => !before.includes(p.id));
  if (fresh.length === 1) return fresh[0].id;
  return fresh.find((p) => p.name === name.trim())?.id;
}

/** One id per line or comma; blanks and repeats dropped, order kept. */
export function parseModelIds(text: string): string[] {
  const out: string[] = [];
  for (const raw of text.split(/[\n,]/)) {
    const id = raw.trim();
    if (id && !out.includes(id)) out.push(id);
  }
  return out;
}

/** The effort levels a profile's model takes; [] when none (effort is then not shown). */
export function effortsFor(p: Profile | undefined, model: string): string[] {
  return p?.modelCaps?.find((m) => m.id === model)?.efforts ?? [];
}

/** The effort a picker starts at: the asked one if the model takes it, else the provider's default, else "". */
export function startEffort(p: Profile | undefined, model: string, asked = ""): string {
  const es = effortsFor(p, model);
  if (asked && es.includes(asked)) return asked;
  if (p?.defaultEffort && es.includes(p.defaultEffort)) return p.defaultEffort;
  return "";
}

/** V0.pi-account-plans: the plans pi 1.9.0 signs in to with an account (pi docs/subscriptions.md), as pi's provider id
 *  and the plan's name. A pi account picks one; Log in signs in to it and its models are the plan's. */
export const PI_PLANS: { id: string; label: string }[] = [
  { id: "google-ai-ultra", label: "Google AI Ultra plan" },
  { id: "openai-codex", label: "ChatGPT plan (Codex)" },
  { id: "openai", label: "ChatGPT plan (OpenAI models)" },
  { id: "github-copilot", label: "GitHub Copilot" },
  { id: "kimi-coding", label: "Kimi Code" },
  { id: "xai", label: "SuperGrok or X Premium" },
  { id: "meta", label: "Meta Muse" },
];

/** The plan's name for a pi provider id, or the id. */
export function piPlanLabel(id: string): string {
  return PI_PLANS.find((p) => p.id === id)?.label ?? id;
}

export interface ProviderForm {
  kind: ProviderKind;
  cli?: "claude" | "agy" | "pi";
  name: string;
  /** V0.pi-adapter: the pi model provider (pi's id: "anthropic", "openrouter") a pi key is for, or a pi account signs in to */
  piProvider?: string;
  /** V0.pi-account-plans: a pi account's provider is typed (Another pi provider…), not one of PI_PLANS */
  piOther?: boolean;
  configDir: string;
  baseURL: string;
  key: string;
  models: string;
}

export const EMPTY_FORM: ProviderForm = { kind: "claude-account", name: "", configDir: "", baseURL: "", key: "", models: "" };

/** provider.create arguments, or what is missing. */
export function createArgs(f: ProviderForm): { args: Record<string, unknown> } | { error: string } {
  const name = f.name.trim();
  if (!name) return { error: "Give it a name" };
  const args: Record<string, unknown> = { kind: f.kind, name };
  if (f.kind === "endpoint" && f.cli) args.cli = f.cli;
  const models = parseModelIds(f.models);
  if (models.length) args.models = models;
  const piProvider = (f.piProvider ?? "").trim();
  if (piProvider && !/^[a-z0-9][a-z0-9._-]*$/.test(piProvider)) return { error: "The pi provider is an id like anthropic or openrouter" };
  if (f.kind === "claude-account" || f.kind === "agy-account" || f.kind === "pi-account") {
    if (f.configDir.trim()) args.configDir = f.configDir.trim();
    if (f.kind === "pi-account" && piProvider) args.modelEnv = { PI_PROVIDER: piProvider };
    return { args };
  }
  const url = f.baseURL.trim();
  if (f.cli === "pi") {
    if (!piProvider) return { error: "Name the pi provider the key is for" };
    args.modelEnv = { PI_PROVIDER: piProvider };
  }
  if (f.cli === "agy" || f.cli === "pi") {
    if (url && !/^https?:\/\/\S+$/.test(url)) return { error: "The base URL starts with https://" };
    if (url) args.baseURL = url;
  } else {
    if (!/^https?:\/\/\S+$/.test(url)) return { error: "The base URL starts with https://" };
    args.baseURL = url;
  }
  // V0.120: optional; Fyr asks the endpoint for its models as soon as it is added.
  if (f.key.trim()) args.key = f.key.trim();
  return { args };
}

/** The finds worth an Import button: not imported yet. */
export function importable(fs: FoundDTO[]): FoundDTO[] {
  return fs.filter((f) => !f.imported);
}

/** V0.53: the login still runs. */
export function loginActive(l?: LoginDTO): boolean {
  return !!l && (l.state === "starting" || l.state === "waiting" || l.state === "checking");
}

/** V0.53: the button that starts a login, or null (an endpoint, or a login runs). */
export function loginButton(p: Pick<ProviderDTO, "canLogin" | "status" | "tokenLogin" | "login">): string | null {
  if (!p.canLogin || loginActive(p.login)) return null;
  if (p.status === "needs-login") return "Log in";
  return p.tokenLogin ? "Get a new token" : "Log in again";
}

/** V0.53: what the login is doing, in a line. */
export function loginLine(l: LoginDTO, cli?: string): string {
  if (l.kind === "mcp") return mcpLoginLine(l);
  const isAgy = cli === "agy";
  switch (l.state) {
    case "starting":
      return isAgy ? "Starting agy…" : cli === "pi" ? "Starting pi…" : "Starting claude…";
    case "waiting":
      return "Open the sign-in page, sign in, then paste the code it shows here.";
    case "checking":
      return "Checking the code…";
    case "done":
      return l.kind === "token"
        ? "Logged in. Fyr keeps the token on this host."
        : isAgy
          ? "Logged in. Antigravity keeps the login in this account's folder."
          : cli === "pi"
            ? "Logged in. Pi keeps the login in this account's folder."
            : "Logged in. Claude keeps the login in this account's folder.";
    case "cancelled":
      return "Login cancelled.";
    case "timeout":
      return l.message || "The login timed out. Start it again.";
    case "failed":
      return l.message || "The login did not finish. Start it again.";
  }
}

// ---- V0.119: the Providers page and a provider's page ----

/** The list row's line: "Claude account · ~/.claude · 3 models". V0.settings-ia: a provider that needs a login does not
 *  say how it logs in ("token login" beside "Needs a login" contradicted the page, which offers the browser sign-in). */
export function listLine(p: { kind: string; cli?: string; configDir?: string; baseURL?: string; tokenLogin?: boolean; modelEnv?: Record<string, string>; models: unknown[]; catalog?: CatalogModel[]; status?: string }): string {
  const n = p.models.length;
  const fresh = newCount(p);
  // V0.120: once checked, how many of what the provider reports are on (found live 16 Nov: "3 models" hid it).
  const total = modelParts({ models: p.models as ProviderModel[], catalog: p.catalog }).total;
  const count = p.catalog?.length ? `${n} of ${total} models on` : n ? `${n} model${n === 1 ? "" : "s"}` : "no models";
  const where = p.status === "needs-login" && p.tokenLogin ? "" : ` · ${whereText(p)}`;
  return `${kindLabel(p.kind, p.cli)}${where} · ${count}${fresh ? ` · ${fresh} new` : ""}`;
}

const USAGE: Record<string, string> = {
  "anthropic-oauth": "Read from the Claude login",
  agy: "Read from the Antigravity login",
  deepseek: "Read from the DeepSeek balance",
  openrouter: "Read from the OpenRouter credits",
};

/** The Usage group's line: where the reading comes from, where the provider was imported from, who uses it. */
export function usageLine(p: { quota: string; imported?: string; threads: number }): string {
  const src = !p.quota || p.quota === "none" ? "This provider reports no usage." : (USAGE[p.quota] ?? `Read from the provider (${p.quota})`);
  const parts = [src];
  if (p.imported) parts.push(`imported from ${p.imported}`);
  if (p.threads) parts.push(`used by ${p.threads} thread${p.threads === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

/** The Remove provider row's line. */
export function removeLine(threads: number): string {
  if (!threads) return "No thread uses it.";
  return threads === 1 ? "1 thread uses it. Hand it over first." : `${threads} threads use it. Hand them over first.`;
}

export type ModelsOp = { add: string } | { remove: string } | { move: [number, number] } | { order: string[] } | { star: string } | { on: string } | { off: string } | { forget: string };

/** A provider's model ids after one edit of the Models rows, or why not. Each edit sends the whole list (and, for ★,
 *  the default). The default is not removed: star another first. */
export function modelsAfter(ids: string[], def: string | undefined, op: ModelsOp): { models: string[]; defaultModel?: string } | { forget: string[] } | { error: string } {
  // V0.120: a switch. On goes to the end of On; the default's switch is locked.
  if ("on" in op) return ids.includes(op.on) ? { models: ids } : { models: [...ids, op.on] };
  if ("off" in op) return op.off === def ? { error: "Star another model first." } : { models: ids.filter((x) => x !== op.off) };
  if ("forget" in op) return ids.includes(op.forget) ? { error: "Turn it off first." } : { forget: [op.forget] };
  if ("add" in op) {
    const id = op.add.trim();
    if (!id) return { error: "Write a model id." };
    if (ids.includes(id)) return { error: `${id} is already in the list.` };
    return { models: [...ids, id] };
  }
  if ("remove" in op) {
    if (op.remove === def) return { error: "Star another model first." };
    return { models: ids.filter((x) => x !== op.remove) };
  }
  if ("move" in op) return { models: move(ids, op.move[0], op.move[1]) };
  // V0.reorder-one: the whole order the reorder control made; it may only reorder, never add or drop a model
  if ("order" in op) return op.order.length === ids.length && op.order.every((x) => ids.includes(x)) ? { models: [...op.order] } : { error: "The list changed. Try again." };
  if (!ids.includes(op.star)) return { error: `${op.star} is not in the list.` };
  return { models: ids, defaultModel: op.star };
}

// ---- V0.120: the model chooser ----

/** One row of the Models group. */
export interface ModelRow {
  id: string;
  name: string;
  on: boolean;
  star: boolean;
  isNew: boolean;
  gone: boolean;
  manual: boolean;
}

/** How many New models a provider has (the Providers row says " · 4 new"). */
export function newCount(p: { catalog?: CatalogModel[] }): number {
  return (p.catalog ?? []).filter((m) => m.new).length;
}

/** Off shows this many before "Show N more": eight, three while searching. */
export function offLimit(searching: boolean): number {
  return searching ? 3 : 8;
}

/** The Models group's two parts: On in the owner's order (★ on the default), Off by name; both filtered by the search
 *  over name and id. Before the first check the catalog is empty: the stored list is On and nothing is Off. A model
 *  that is off and gone has left the catalog on the host. */
export function modelParts(p: Pick<ProviderDTO, "models" | "defaultModel" | "catalog">, q = ""): { on: ModelRow[]; off: ModelRow[]; total: number; matched: number } {
  const cat = new Map((p.catalog ?? []).map((m) => [m.id, m]));
  const onIds = new Set(p.models.map((m) => m.id));
  const row = (id: string, name: string | undefined, on: boolean): ModelRow => {
    const c = cat.get(id);
    return { id, name: name || c?.name || id, on, star: on && id === p.defaultModel, isNew: !!c?.new, gone: !!c?.gone, manual: !!c?.manual };
  };
  const on = p.models.map((m) => row(m.id, m.name, true));
  const off = (p.catalog ?? [])
    .filter((m) => !onIds.has(m.id))
    .map((m) => row(m.id, m.name, false))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }));
  const total = on.length + off.length;
  const s = q.trim().toLowerCase();
  if (!s) return { on, off, total, matched: total };
  const hit = (m: ModelRow) => m.id.toLowerCase().includes(s) || m.name.toLowerCase().includes(s);
  const on2 = on.filter(hit);
  const off2 = off.filter(hit);
  return { on: on2, off: off2, total, matched: on2.length + off2.length };
}

const pad = (n: number) => String(n).padStart(2, "0");
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** "today", "yesterday" or "14 Nov" for a time, in this device's time zone. */
function dayWord(t: Date, now: number): string {
  const d0 = new Date(now);
  d0.setHours(0, 0, 0, 0);
  const day = new Date(t);
  day.setHours(0, 0, 0, 0);
  const diff = Math.round((d0.getTime() - day.getTime()) / 86_400_000);
  return diff === 0 ? "today" : diff === 1 ? "yesterday" : `${t.getDate()} ${MONTHS[t.getMonth()]}`;
}

/** When a check was: "just now", "12 min ago", "today 09:10", "yesterday 14:02", "14 Nov 14:02". */
function checkedWhen(at: string, now: number): string {
  const t = new Date(at);
  const ms = now - t.getTime();
  if (ms < 60_000) return "just now";
  if (ms < 3600_000) return `${ago(ms)} ago`;
  return `${dayWord(t, now)} ${pad(t.getHours())}:${pad(t.getMinutes())}`;
}

/** The Models header's line: checking, when it was checked, or why it is not. */
export function checkLine(p: Pick<ProviderDTO, "status" | "checkedAt" | "checkError" | "checking">, now: number): string {
  if (p.status === "needs-login") return "Not checked: needs a login";
  if (p.status === "needs-key") return "Not checked: needs a key";
  if (p.checking) return "Checking…";
  if (!p.checkedAt) return "Not checked yet";
  return `${p.checkError ? "Last checked" : "Checked"} ${checkedWhen(p.checkedAt, now)}`;
}

/** The foot's line in red after a failed check, or null. */
export function checkErrorLine(p: Pick<ProviderDTO, "checkedAt" | "checkError">, now: number): string | null {
  if (!p.checkError) return null;
  const err = p.checkError.replace(/\.$/, "");
  if (!p.checkedAt) return `Could not list the models: ${err}.`;
  return `Could not list the models: ${err}. The list below is the one from ${dayWord(new Date(p.checkedAt), now)}; it still works.`;
}

/** The page asks the provider when it opens and the last check is over 10 minutes old; never for one that needs a
 *  login or a key, and not while a check runs. */
export function needsCheck(p: Pick<ProviderDTO, "status" | "checkedAt" | "checking">, now: number): boolean {
  if (p.status !== "ready" || p.checking) return false;
  return !p.checkedAt || now - Date.parse(p.checkedAt) > 10 * 60_000;
}

/** V0.120 (5): every other model picker lists what is on; a thread, job or project whose model is off still shows
 *  it, as "opus 5.4 (off)", until another is picked. */
export function withCurrent<T extends { value: string; label: string }>(options: T[], value: string | undefined): T[] {
  if (!value || options.some((o) => o.value === value)) return options;
  return [...options, { value, label: offLabel(value) } as T];
}

export function offLabel(model: string): string {
  return `${shortModel(model)} (off)`;
}

/** V0.120 (5): a project whose default model is off says so on its row (C12), or null. */
export function projectModelOff(pr: Pick<Project, "name" | "profile" | "model">, profiles: Profile[]): string | null {
  const prof = profiles.find((x) => x.id === pr.profile);
  if (!prof || !pr.model || prof.models.includes(pr.model)) return null;
  return `${shortModel(pr.model)} is turned off in ${prof.name}. New threads here start on ${prof.name}'s default until you pick another.`;
}

/** The Models group's foot: a failed check's reason (red), else the note that the list is only Fyr's known one, else
 *  what the group does. Never a quiet fallback (found live 16 Nov). */
/** V0.settings-ia: what ★ does, as new-thread.ts profileFor picks: the project's default provider, else the provider
 *  picked or last used on this device, else the first that can run; the model is the project's or the last pick's when
 *  one is named and still offered, else this provider's ★. So ★ never chooses the provider. */
export const STAR_LINE = "★ is the model a new thread starts on when it runs on this provider and neither its project nor your last pick on this device names another.";

export function modelsFoot(p: Pick<ProviderDTO, "checkedAt" | "checkError" | "checkNote">, now: number): { text: string; error: boolean } {
  const failed = checkErrorLine(p, now);
  if (failed) return { text: failed, error: true };
  if (p.checkNote) return { text: p.checkNote, error: false };
  return { text: STAR_LINE, error: false };
}

/** V0.settings-calm: the Models group's How it works, one step away from the one-sentence foot. */
export const MODELS_HOW = "Fyr asks the provider for its models when you open this page and once a day.";

// ---- V0.provider-mcp: a provider's MCP servers ----

export const MCP_STATUS: Record<MCPServer["status"], string> = {
  connected: "Connected",
  "needs-auth": "Needs sign-in",
  failed: "Failed",
  pending: "Not approved",
  unknown: "Unknown",
};

/** Where a server is configured, and what that means for Remove. */
export function mcpScopeText(s: Pick<MCPServer, "scope" | "name">): string {
  switch (s.scope) {
    case "user":
      return "User config";
    case "local":
      return "This folder's local config";
    case "project":
      return "A project's .mcp.json";
    case "plugin":
      return `From the plugin ${s.name.split(":")[1] || "it came with"}: it goes with the plugin`;
    case "connector":
      return "claude.ai connector of this account: change it in claude.ai";
    default:
      return "Not in the user config: Fyr cannot change it";
  }
}

/** Fyr can remove a server of a config it changes; a plugin's and a connector's are not its to remove. */
export function mcpRemovable(s: Pick<MCPServer, "scope">): boolean {
  return s.scope === "user" || s.scope === "local" || s.scope === "project";
}

/** Sign in: a server that says it needs it (over HTTP or SSE, or a connector). */
export function mcpCanSignIn(s: Pick<MCPServer, "status" | "transport">): boolean {
  return s.status === "needs-auth" && s.transport !== "stdio";
}

/** Sign out: a connected HTTP or SSE server, not a connector (claude.ai keeps its sign-in). */
export function mcpCanSignOut(s: Pick<MCPServer, "status" | "transport" | "scope">): boolean {
  return s.status === "connected" && s.transport !== "stdio" && s.scope !== "connector";
}

/** The section's header line: listing, when it was listed, or not yet. */
export function mcpCheckLine(m: Pick<MCPDTO, "listing" | "checkedAt" | "error">, now: number): string {
  if (m.listing) return "Checking…";
  if (!m.checkedAt) return "Not checked yet";
  return `${m.error ? "Last checked" : "Checked"} ${checkedWhen(m.checkedAt, now)}`;
}

/** The note on a config two providers read: what changes for both, and what does not. */
export function mcpSharedLine(m: Pick<MCPDTO, "sharedWith" | "config">): string | null {
  const o = m.sharedWith ?? [];
  if (!o.length) return null;
  const names = o.length === 1 ? o[0] : `${o.slice(0, -1).join(", ")} and ${o[o.length - 1]}`;
  return `Shared with ${names}: ${o.length === 1 ? "it reads" : "they read"} the same ${m.config}, so a server added, removed or signed in to here changes there too. claude.ai connectors are each account's own.`;
}

/** The line under a server: its transport and URL or command, then where it is configured and why it failed. */
export function mcpServerLine(s: MCPServer): { target: string; more: string } {
  const t = s.transport === "stdio" ? "stdio" : s.transport.toUpperCase();
  const names = [...(s.headers?.length ? [`headers ${s.headers.join(", ")}`] : []), ...(s.env?.length ? [`env ${s.env.join(", ")}`] : [])];
  return { target: `${t} · ${s.target ?? ""}`.replace(/ · $/, ""), more: [mcpScopeText(s), ...names, ...(s.reason ? [s.reason] : [])].join(" · ") };
}

export function mcpLoginLine(l: LoginDTO): string {
  const n = l.server ?? "the server";
  switch (l.state) {
    case "starting":
      return `Starting the sign-in to ${n}…`;
    case "waiting":
      return `Open the sign-in page and sign in to ${n}. In a browser on this host it finishes by itself; elsewhere the browser ends on a page that does not load: copy its address (http://localhost…) and paste it here.`;
    case "checking":
      return "Checking the address…";
    case "done":
      return `Signed in to ${n}. Claude keeps the sign-in in this config.`;
    case "cancelled":
      return "Sign-in cancelled.";
    case "timeout":
      return l.message || "The sign-in timed out. Start it again.";
    case "failed":
      return l.message || "The sign-in did not finish. Start it again.";
  }
}

/** The Add server form. Headers are "Name: value" lines, env "NAME=value" lines, args one per line. */
export interface MCPForm {
  name: string;
  transport: "stdio" | "http" | "sse";
  url: string;
  command: string;
  args: string;
  headers: string;
  env: string;
}

export const EMPTY_MCP_FORM: MCPForm = { name: "", transport: "http", url: "", command: "", args: "", headers: "", env: "" };

/** provider.mcpAdd's arguments, or what is wrong with the form. */
export function mcpAddArgs(id: string, f: MCPForm): { args: Record<string, unknown> } | { error: string } {
  const name = f.name.trim();
  if (!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/.test(name)) return { error: "A name is letters, digits, '-', '_' or '.', starting with a letter or digit." };
  const lines = (t: string) => t.split("\n").map((x) => x.trim()).filter(Boolean);
  if (f.transport === "stdio") {
    if (!f.command.trim()) return { error: "A stdio server needs a command." };
    const env: Record<string, string> = {};
    for (const l of lines(f.env)) {
      const i = l.indexOf("=");
      if (i < 1 || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(l.slice(0, i))) return { error: `Env lines are NAME=value: "${l.slice(0, 40)}"` };
      env[l.slice(0, i)] = l.slice(i + 1);
    }
    return { args: { id, name, transport: "stdio", command: f.command.trim(), args: lines(f.args), ...(Object.keys(env).length ? { env } : {}) } };
  }
  const url = f.url.trim();
  if (!/^https?:\/\/[^\s/]+/.test(url)) return { error: "The URL must be an http(s) address." };
  const headers: Record<string, string> = {};
  for (const l of lines(f.headers)) {
    const i = l.indexOf(":");
    if (i < 1 || /\s/.test(l.slice(0, i))) return { error: "Header lines are Name: value." };
    headers[l.slice(0, i)] = l.slice(i + 1).trim();
  }
  return { args: { id, name, transport: f.transport, url, ...(Object.keys(headers).length ? { headers } : {}) } };
}
