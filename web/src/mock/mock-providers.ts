// SPEC 0.5 V0.50: Settings → Providers in mock mode. In memory; no key ever leaves this module either.
import type { CommandReply } from "../state/types/state.ts";
import type { CatalogModel, FoundDTO, MCPServer, ProviderDTO } from "../features/providers/providers.ts";

const EFFORTS = ["low", "medium", "high", "xhigh", "max"];
const CLAUDE_MODELS = [
  { id: "claude-opus-5-5", name: "Opus 5.5", efforts: EFFORTS },
  { id: "claude-sonnet-5-5", name: "Sonnet 5.5", efforts: EFFORTS },
  { id: "claude-haiku-5-5", name: "Haiku 5.5" },
];

/** V0.120: what a provider reports. */
const cat = (ms: { id: string; name?: string; efforts?: string[] }[], extra: Partial<CatalogModel> = {}): CatalogModel[] =>
  ms.map((m) => ({ ...m, firstSeen: new Date(Date.now() - 20 * 86_400_000).toISOString(), ...extra }));

/** V0.120: an endpoint with 40 models, for the search (&providers=many). */
const ROUTER_MODELS = Array.from({ length: 40 }, (_, i) => {
  const fam = ["anthropic/claude-sonnet", "anthropic/claude-opus", "openai/gpt", "google/gemini", "z-ai/glm", "deepseek/deepseek", "qwen/qwen3", "mistralai/mistral"][i % 8];
  const id = `${fam}-${5 - Math.floor(i / 8) / 10}`.replace(/\.0$/, "");
  return { id, name: id };
});

/** mode: "" (three providers), "none" (no providers yet), "nokey" (DeepSeek's key is missing), "many" (and an endpoint
 *  with 40 models), "checkfail" (DeepSeek's last check failed); V0.127, another host of &hosts=2: "lab" (a Claude login
 *  with the same id as desk's, and Z.ai), "server" (a Claude login), "bare" (no providers, nothing found). */
export function createMockProviders(mode = "", hostNow: () => number = Date.now) {
  // The times a check reports are the host's (the rail mock's clock is fixed).
  const ago = (ms: number) => new Date(hostNow() - ms).toISOString();
  const keys = new Map<string, string>(mode === "nokey" ? [] : [["claudeDeepseek", "sk-mock-deepseek-4f2a"], ["zai", "sk-mock-zai-7c1e"]]);
  const list: ProviderDTO[] = [
    { id: "claude", name: "Claude", kind: "claude-account", cli: "claude", auth: "cli-login", color: "#d97757", models: CLAUDE_MODELS, defaultModel: "claude-opus-5-5", defaultEffort: "high", efforts: EFFORTS, quota: "anthropic-oauth", status: "ready", keySet: false, imported: "profile claudeAlt", threads: 9, canLogin: true,
      // V0.120: checked 4 min ago (the page does not ask again); Fable 5.2 is New, Sonnet 5.4 and Haiku 5.4 are off.
      catalog: [...cat(CLAUDE_MODELS), ...cat([{ id: "claude-fable-5-2", name: "Fable 5.2", efforts: EFFORTS }], { new: true, firstSeen: new Date(Date.now() - 86_400_000).toISOString() }), ...cat([{ id: "claude-sonnet-5-4", name: "Sonnet 5.4", efforts: EFFORTS }, { id: "claude-haiku-5-4", name: "Haiku 5.4" }])],
      checkedAt: ago(4 * 60_000) },
    { id: "work", name: "Claude (work account)", kind: "claude-account", cli: "claude", auth: "cli-login", color: "#2f6fb0", configDir: "~/.claude-work", models: CLAUDE_MODELS.slice(1, 2), defaultModel: "claude-sonnet-5-5", efforts: EFFORTS, quota: "anthropic-oauth", status: "needs-login", need: "This account logs in with a token. Press Log in to get one here (Fyr keeps it), or paste a token from `claude setup-token` as its key.", tokenLogin: true, keySet: false, imported: "profile work (claude-work)", threads: 2, canLogin: true,
      // V0.53: a login in progress, so the panel shows (and is measured) in mock mode.
      login: { kind: "token", state: "waiting", url: "https://claude.com/cai/oauth/authorize?code=true&client_id=mock", expires: new Date(Date.now() + 10 * 60_000).toISOString() } },
    { id: "claudeDeepseek", name: "DeepSeek", kind: "endpoint", cli: "claude", auth: "api-key", baseURL: "https://api.deepseek.com/anthropic", models: [{ id: "deepseek-chat" }, { id: "deepseek-reasoner" }, { id: "deepseek-coder" }], defaultModel: "deepseek-chat", efforts: EFFORTS, quota: "deepseek", status: "ready", keySet: true, keyLast4: "4f2a", threads: 0,
      // V0.120: deepseek-coder is on and the provider no longer lists it (Gone); my-finetune-v3 was typed by hand and is off.
      catalog: [...cat([{ id: "deepseek-chat" }, { id: "deepseek-reasoner" }]), ...cat([{ id: "deepseek-coder" }], { gone: true }), ...cat([{ id: "my-finetune-v3" }], { manual: true })],
      checkedAt: ago(3 * 3600_000) },
  ];
  if (mode === "many")
    list.push({ id: "router", name: "OpenRouter", kind: "endpoint", cli: "claude", auth: "api-key", baseURL: "https://openrouter.ai/api", models: ROUTER_MODELS.slice(0, 2), defaultModel: ROUTER_MODELS[0].id, efforts: EFFORTS, quota: "openrouter", status: "ready", keySet: true, keyLast4: "9a8b", threads: 0, catalog: cat(ROUTER_MODELS), checkedAt: ago(2 * 60_000) });
  // Found live 16 Nov, after the V0.120 deploy: two Claude logins whose check gave only Fyr's known list (4 models,
  // 3 on), and an OpenRouter endpoint with 380 models and 1 on.
  if (mode === "live") {
    const known = [...CLAUDE_MODELS, { id: "claude-fable-5-2", name: "Fable 5.2", efforts: EFFORTS }];
    const note = "Claude answered with its short names only (its own list was not ready), so this is Fyr's known list. Refresh in a minute.";
    const router = Array.from({ length: 380 }, (_, i) => {
      const v = ["anthropic", "openai", "google", "meta-llama", "mistralai", "qwen", "deepseek", "z-ai", "x-ai", "cohere"][i % 10];
      const id = `${v}/model-${String(i).padStart(3, "0")}${i % 7 === 0 ? "-preview-with-a-long-name" : ""}`;
      return { id, name: i % 3 ? `${v[0].toUpperCase()}${v.slice(1)}: Model ${i}` : undefined };
    });
    list.length = 0;
    list.push(
      { id: "claudeAlt", name: "Claude", kind: "claude-account", cli: "claude", auth: "cli-login", color: "#d97757", models: CLAUDE_MODELS, defaultModel: "claude-opus-5-5", efforts: EFFORTS, quota: "anthropic-oauth", status: "ready", keySet: false, threads: 12, canLogin: true, catalog: cat(known), checkedAt: ago(4 * 60_000), checkNote: note },
      { id: "claudeAcme", name: "Claude (acme)", kind: "claude-account", cli: "claude", auth: "cli-login", color: "#2f6fb0", configDir: "~/.claude-acme", tokenLogin: true, models: CLAUDE_MODELS, defaultModel: "claude-opus-5-5", efforts: EFFORTS, quota: "anthropic-oauth", status: "ready", keySet: true, keyLast4: "zzzz", threads: 3, canLogin: true, catalog: cat(known), checkedAt: ago(4 * 60_000), checkNote: note },
      { id: "claudeDeepseek", name: "OpenRouter", kind: "endpoint", cli: "claude", auth: "api-key", baseURL: "https://openrouter.ai/api", models: [{ id: router[0].id, name: router[0].name }], defaultModel: router[0].id, efforts: EFFORTS, quota: "openrouter", status: "ready", keySet: true, keyLast4: "4f2a", threads: 1, catalog: cat(router), checkedAt: ago(4 * 60_000) },
    );
  }
  if (mode === "checkfail") {
    const y = new Date(hostNow() - 86_400_000);
    y.setHours(14, 2, 0, 0);
    Object.assign(list[2], { checkedAt: y.toISOString(), checkError: "api.deepseek.com/anthropic/v1/models answered 401" });
  }
  if (mode === "lab" || mode === "server") {
    list.length = 0;
    list.push({ id: "claude", name: "Claude", kind: "claude-account", cli: "claude", auth: "cli-login", color: "#d97757", models: CLAUDE_MODELS, defaultModel: "claude-opus-5-5", efforts: EFFORTS, quota: "anthropic-oauth", status: "ready", keySet: false, threads: mode === "lab" ? 4 : 6, canLogin: true, catalog: cat(CLAUDE_MODELS), checkedAt: ago(20 * 60_000) });
    if (mode === "lab") list.push({ id: "zai", name: "Z.ai", kind: "endpoint", cli: "claude", auth: "api-key", baseURL: "https://api.z.ai/api/anthropic", models: [{ id: "glm-5" }, { id: "glm-4.6" }], defaultModel: "glm-5", efforts: EFFORTS, quota: "none", status: "ready", keySet: true, keyLast4: "7c1e", threads: 1, catalog: cat([{ id: "glm-5" }, { id: "glm-4.6" }]), checkedAt: ago(20 * 60_000) });
  }
  if (mode === "none" || mode === "bare") list.length = 0;
  if (mode === "nokey") Object.assign(list[2], { keySet: false, keyLast4: undefined, status: "needs-key", need: "Paste the API key for DeepSeek." });
  const found: FoundDTO[] = mode === "lab" || mode === "server" || mode === "bare" ? [] : [
    { id: "openrouter", name: "OpenRouter", kind: "endpoint", source: "OPENROUTER_API_KEY in fyrd's environment", baseURL: "https://openrouter.ai/api", models: [], quotaKind: "openrouter", keyFrom: "OPENROUTER_API_KEY in fyrd's environment", status: "ready", note: "Add the model ids this endpoint should offer.", imported: false },
    { id: "claude-old", name: "Claude (old)", kind: "claude-account", source: "~/.claude-old", configDir: "~/.claude-old", models: CLAUDE_MODELS, loggedIn: true, status: "ready", imported: false },
  ];
  // V0.provider-mcp: each Claude provider's MCP servers. The user config's servers are per config file (Claude and
  // DeepSeek read ~/.claude.json, so they share them and say so); connectors are each account's; one plugin's server.
  const userServers = new Map<string, MCPServer[]>([
    ["~/.claude.json", [
      { name: "tracker", scope: "user", transport: "http", target: "https://tracker.example.com/mcp", status: "connected", headers: ["Authorization"] },
      { name: "docs-search", scope: "user", transport: "http", target: "https://search.example.com/mcp", status: "needs-auth" },
      { name: "browser", scope: "user", transport: "stdio", target: "/opt/acme/bin/browser-mcp --headless", status: "connected", env: ["ACME_PROFILE"] },
      { name: "render", scope: "user", transport: "stdio", target: "uvx render-mcp", status: "failed", reason: 'ENOENT: Executable not found in $PATH: "uvx"' },
    ]],
  ]);
  const connectors = (p: ProviderDTO): MCPServer[] =>
    p.kind !== "claude-account" ? [] : p.tokenLogin
      ? [{ name: "claude.ai Acme Mail", scope: "connector", transport: "http", target: "https://mail.example.com/mcp", status: "needs-auth" }]
      : [{ name: "claude.ai Acme Docs", scope: "connector", transport: "http", target: "https://docs.example.com/mcp", status: "connected" }];
  const plugin: MCPServer = { name: "plugin:acme:tools", scope: "plugin", transport: "http", target: "https://tools.example.com/mcp", status: "needs-auth" };
  const signedIn = new Set<string>(); // "config|name" of a server signed in here
  const configOf = (p: ProviderDTO) => (p.configDir ? `${p.configDir}/.claude.json` : "~/.claude.json");
  const serversOf = (p: ProviderDTO): MCPServer[] =>
    [...connectors(p), plugin, ...(userServers.get(configOf(p)) ?? [])].map((x) => (signedIn.has(`${configOf(p)}|${x.name}`) ? { ...x, status: "connected" as const } : { ...x }));
  for (const p of list) {
    if (p.cli !== "claude") continue;
    const shared = list.filter((x) => x !== p && x.cli === "claude" && configOf(x) === configOf(p)).map((x) => x.name);
    // The main account was listed 3 minutes ago; the others have not been, so their page asks on open.
    p.mcp = { servers: p.id === "claude" || p.id === "claudeAlt" ? serversOf(p) : [], config: configOf(p), ...(shared.length ? { sharedWith: shared } : {}), ...(p.id === "claude" || p.id === "claudeAlt" ? { checkedAt: ago(3 * 60_000) } : {}) };
  }
  const fastDelay = (ms: number, fast = 15) => ((globalThis as { __fyrFastMock?: boolean }).__fyrFastMock ? fast : ms);
  const relist = (p: ProviderDTO, after = fastDelay(1200)) => {
    if (!p.mcp) return;
    p.mcp = { ...p.mcp, listing: true };
    setTimeout(() => {
      if (!p.mcp) return;
      for (const x of list) if (x.mcp && x.mcp.config === p.mcp.config && x !== p && x.mcp.checkedAt) x.mcp = { ...x.mcp, servers: serversOf(x) };
      p.mcp = { ...p.mcp, listing: false, servers: serversOf(p), checkedAt: ago(0), error: undefined };
    }, after);
  };
  const fail = (error: string): CommandReply => ({ ok: false, error });
  const get = (id: unknown) => list.find((p) => p.id === id);
  const keyed = (p: ProviderDTO) => {
    const k = keys.get(p.id);
    p.keySet = !!k;
    p.keyLast4 = k && k.length >= 12 ? k.slice(-4) : undefined;
    if (p.kind === "endpoint") p.status = k ? "ready" : "needs-key";
    if (p.kind === "endpoint") p.need = k ? undefined : `Paste the API key for ${p.name}.`;
  };
  return {
    list: (): ProviderDTO[] => list.map((p) => ({ ...p })),
    found: (): FoundDTO[] => found.map((f) => ({ ...f, imported: list.some((p) => p.id === f.id) })),
    command(action: string, a: Record<string, unknown>): CommandReply {
      const models = (x: unknown) => (Array.isArray(x) ? x.map((id) => ({ id: String(id), ...(CLAUDE_MODELS.find((m) => m.id === id) ?? {}) })) : undefined);
      switch (action) {
        case "provider.import": {
          const f = found.find((x) => x.id === a.foundId);
          if (!f || get(f.id)) return fail("already imported");
          const cli = f.cli ?? (f.kind === "agy-account" ? "agy" : f.kind === "pi-account" ? "pi" : "claude");
          list.push({ id: f.id, name: f.name, kind: f.kind, cli, auth: f.kind === "endpoint" ? "api-key" : "cli-login", configDir: f.configDir, baseURL: f.baseURL, models: f.models, efforts: EFFORTS, quota: f.quotaKind ?? "none", status: f.status, keySet: !!f.keyFrom, keyLast4: f.keyFrom ? "9a8b" : undefined, imported: f.source, threads: 0 });
          return { ok: true };
        }
        case "provider.create": {
          const name = String(a.name ?? "").trim();
          const id = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "provider";
          if (get(id)) return fail(`a provider ${id} exists`);
          const kind = a.kind === "endpoint" ? "endpoint" : a.kind === "agy-account" ? "agy-account" : a.kind === "pi-account" ? "pi-account" : "claude-account";
          const cli = kind === "agy-account" || a.cli === "agy" ? "agy" : kind === "pi-account" || a.cli === "pi" ? "pi" : "claude";
          const configDir = a.configDir as string | undefined;
          const quota = kind === "claude-account" ? "anthropic-oauth" : kind === "agy-account" && (!configDir || configDir === "~/.gemini") ? "agy" : "none";
          const p: ProviderDTO = { id, name, kind, cli, auth: kind === "endpoint" ? "api-key" : "cli-login", configDir, baseURL: a.baseURL as string | undefined, modelEnv: a.modelEnv as Record<string, string> | undefined, models: models(a.models) ?? (kind === "endpoint" ? [] : CLAUDE_MODELS), efforts: EFFORTS, quota, status: kind === "endpoint" ? "needs-key" : "needs-login", keySet: false, canLogin: kind !== "endpoint", threads: 0 };
          p.defaultModel = p.models[0]?.id;
          if (a.key) keys.set(id, String(a.key));
          keyed(p);
          list.push(p);
          return { ok: true };
        }
        case "provider.update": {
          const p = get(a.id);
          if (!p) return fail("no provider");
          if (typeof a.name === "string") p.name = a.name;
          const ms = models(a.models);
          // V0.120: the default stays on; an unknown id joins the catalog by hand; a switched model is no longer New.
          if (ms && typeof a.defaultModel !== "string" && p.defaultModel && !ms.some((m) => m.id === p.defaultModel)) return fail("Star another model first.");
          if (ms) {
            const was = new Set(p.models.map((m) => m.id));
            const now = new Set(ms.map((m) => m.id));
            p.catalog = (p.catalog ?? []).map((c) => (was.has(c.id) !== now.has(c.id) ? { ...c, new: false } : c));
            for (const m of ms) if (!p.catalog.some((c) => c.id === m.id)) p.catalog.push({ id: m.id, firstSeen: new Date().toISOString(), manual: true });
            p.models = ms.map((m) => ({ ...(p.catalog!.find((c) => c.id === m.id) ?? {}), ...m, id: m.id }));
            p.models = p.models.map(({ id, name, efforts }) => ({ id, ...(name ? { name } : {}), ...(efforts ? { efforts } : {}) }));
          }
          if (Array.isArray(a.forget)) p.catalog = (p.catalog ?? []).filter((c) => !(c.manual && (a.forget as unknown[]).includes(c.id) && !p.models.some((m) => m.id === c.id)));
          if (typeof a.defaultModel === "string") p.defaultModel = a.defaultModel;
          if (!p.models.some((m) => m.id === p.defaultModel)) p.defaultModel = p.models[0]?.id;
          if (typeof a.defaultEffort === "string") p.defaultEffort = a.defaultEffort || undefined;
          if (Array.isArray(a.projects)) p.projects = (a.projects as unknown[]).filter((x): x is string => typeof x === "string" && !!x);
          if (Array.isArray(a.groups)) p.groups = (a.groups as unknown[]).filter((x): x is string => typeof x === "string" && !!x);
          return { ok: true };
        }
        // V0.120: ask the provider now. Instant in mock mode; &providers=checkfail keeps failing for DeepSeek.
        case "provider.refreshModels": {
          const p = get(a.id);
          if (!p) return fail("no provider");
          if (p.status !== "ready") return fail(`Not checked: ${p.status === "needs-key" ? "needs a key" : "needs a login"}. ${p.need ?? ""}`.trim());
          if (mode === "checkfail" && p.id === "claudeDeepseek") return { ok: true };
          p.checkedAt = ago(0);
          p.checkError = undefined;
          return { ok: true };
        }
        case "provider.setKey": {
          const p = get(a.id);
          if (!p) return fail("no provider");
          const k = String(a.key ?? "").trim();
          if (k) keys.set(p.id, k);
          else keys.delete(p.id);
          keyed(p);
          if (p.kind === "claude-account" && k) (p.status = "ready"), (p.need = undefined);
          return { ok: true };
        }
        // V0.53: login through Fyr. Any code logs in; nothing is kept.
        case "provider.login": {
          const p = get(a.id);
          if (!p || !p.canLogin) return fail("not a Claude account");
          if (p.login && ["starting", "waiting", "checking"].includes(p.login.state)) return fail(`A login for ${p.name} is already running`);
          // As the real CLI: the login starts with no link, and the link comes a moment later. The page must follow the
          // running login to show it (#30: a one-host Settings never did, and stayed on "Starting claude…").
          const login = { kind: p.tokenLogin ? "token" : "folder", state: "starting", expires: new Date(Date.now() + 10 * 60_000).toISOString() } as NonNullable<typeof p.login>;
          p.login = login;
          setTimeout(() => {
            if (p.login === login) p.login = { ...login, state: "waiting", url: "https://claude.com/cai/oauth/authorize?code=true&client_id=mock" };
          }, fastDelay(800));
          return { ok: true };
        }
        case "provider.loginCode": {
          const p = get(a.id);
          if (!p?.login || p.login.state !== "waiting") return fail("no login is running; start it again");
          if (!String(a.code ?? "").trim()) return fail("paste the code the sign-in page shows");
          p.login = { ...p.login, state: "done", message: undefined };
          if (p.tokenLogin) (p.keySet = true), (p.keyLast4 = "mock");
          p.status = "ready";
          p.need = undefined;
          return { ok: true };
        }
        case "provider.loginCancel": {
          const p = get(a.id);
          if (p?.login) p.login = { ...p.login, state: "cancelled" };
          return { ok: true };
        }
        // V0.provider-mcp: the MCP servers. A list takes a moment, as the real health check does (10-30 s on a host).
        case "provider.mcpList": {
          const p = get(a.id);
          if (!p?.mcp) return fail("no MCP servers here");
          if (!p.mcp.listing) relist(p);
          return { ok: true };
        }
        case "provider.mcpAdd": {
          const p = get(a.id);
          if (!p?.mcp) return fail("no MCP servers here");
          const name = String(a.name ?? "");
          const mine = userServers.get(p.mcp.config) ?? [];
          if (mine.some((x) => x.name === name)) return fail(`MCP server ${name} already exists in user config`);
          const transport = (a.transport as MCPServer["transport"]) ?? "http";
          const target = transport === "stdio" ? [String(a.command ?? ""), ...((a.args as string[]) ?? [])].join(" ") : String(a.url ?? "");
          mine.push({ name, scope: "user", transport, target, status: transport === "stdio" ? "connected" : "needs-auth", ...(a.headers ? { headers: Object.keys(a.headers as object) } : {}), ...(a.env ? { env: Object.keys(a.env as object) } : {}) });
          userServers.set(p.mcp.config, mine);
          relist(p);
          return { ok: true };
        }
        case "provider.mcpRemove": {
          const p = get(a.id);
          const s = p?.mcp?.servers.find((x) => x.name === a.name);
          if (!p?.mcp || !s) return fail(`No server ${String(a.name)} in the last list. Check again first.`);
          if (s.scope === "plugin") return fail("A plugin's server goes away with the plugin: remove or turn off the plugin instead.");
          if (s.scope === "connector") return fail("A claude.ai connector is removed in claude.ai's connector settings, not here.");
          userServers.set(p.mcp.config, (userServers.get(p.mcp.config) ?? []).filter((x) => x.name !== s.name));
          relist(p);
          return { ok: true };
        }
        case "provider.mcpLogin": {
          const p = get(a.id);
          if (!p?.mcp) return fail("no MCP servers here");
          if (p.mcp.login && ["starting", "waiting", "checking"].includes(p.mcp.login.state)) return fail(`A sign-in to ${p.mcp.login.server} is already running; finish or cancel it first`);
          const login = { kind: "mcp", server: String(a.name), state: "starting", expires: new Date(Date.now() + 10 * 60_000).toISOString() } as NonNullable<ProviderDTO["login"]>;
          p.mcp = { ...p.mcp, login };
          setTimeout(() => {
            if (p.mcp?.login === login) p.mcp = { ...p.mcp, login: { ...login, state: "waiting", url: "https://auth.example.com/authorize?response_type=code&client_id=mock&state=s1" } };
          }, fastDelay(800));
          return { ok: true };
        }
        case "provider.mcpLoginCode": {
          const p = get(a.id);
          const l = p?.mcp?.login;
          if (!p?.mcp || !l || l.state !== "waiting") return fail("no login is running; start it again");
          if (!/^http:\/\/localhost:\d+\/callback\?/.test(String(a.code ?? "").trim())) return fail("That is not the address the browser was sent to (it starts with http://localhost).");
          signedIn.add(`${p.mcp.config}|${l.server}`);
          p.mcp = { ...p.mcp, login: { ...l, state: "done" } };
          relist(p, 300);
          return { ok: true };
        }
        case "provider.mcpLoginCancel": {
          const p = get(a.id);
          if (p?.mcp?.login) p.mcp = { ...p.mcp, login: { ...p.mcp.login, state: "cancelled" } };
          return { ok: true };
        }
        case "provider.mcpLogout": {
          const p = get(a.id);
          if (!p?.mcp) return fail("no MCP servers here");
          signedIn.delete(`${p.mcp.config}|${String(a.name)}`);
          const s = (userServers.get(p.mcp.config) ?? []).find((x) => x.name === a.name);
          if (s && s.transport !== "stdio") s.status = "needs-auth";
          relist(p, 300);
          return { ok: true };
        }
        case "provider.delete": {
          const i = list.findIndex((p) => p.id === a.id);
          if (i < 0) return fail("no provider");
          if (list[i].threads > 0) return fail(`${list[i].threads} threads use ${list[i].name}; hand them over first`);
          list.splice(i, 1);
          keys.delete(String(a.id));
          return { ok: true };
        }
      }
      return fail(`unknown action ${action}`);
    },
  };
}
