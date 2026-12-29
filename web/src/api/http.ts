// HTTP implementation of the Api contract (docs/API-v0.md).

import { currentPress } from "./press.ts";
import { isTransient, sendWithRetry } from "./retry.ts";
import type { CommandReply } from "../state/types/state.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Profile } from "../state/types/project.ts";
import { attachmentUrl, type UploadReply } from "../features/thread/attach.ts";
import { previewUrl } from "../features/thread/previews.ts";
import { forwardOpenPath, frontPath, hostPath, hostUrl } from "./urls.ts";
import { addressable, bare, ref, stampEvent, stampLoad, stampSlots, stampThread, unrefDeep } from "./hostfeed.ts";
import type { HostId } from "../state/hostid.ts";
import type { Quota } from "../features/providers/quota.ts";
import { decodeOverhead, decodeUsage, decodeUsageQuota, usageSearch } from "../features/providers/usage.ts";
import type { HostLoad } from "../features/hosts/host-load.ts";
import { decodeThreadLoad } from "../features/thread/thread-load.ts";
import type { FoundDTO } from "../features/providers/providers.ts";
import type { AutoDeploySetting, AutoMergeRepo } from "../features/changes/automerge.ts";
import { request, requestText, replyError, upload, type Reply, type RequestOptions } from "./fetch.ts";
import { arr, obj, decodeCommands, decodeDirs, decodeFileStats, decodeFsListing, decodeHits, decodeAuthState, decodeObject, decodePeerState, decodePrReply, decodeProviders, decodeSetup, decodeSystemAgents, decodeThread, decodeUpdates } from "./decode.ts";
import { decodeChanges, decodeFilePatch } from "../features/changes/changes.ts";
import { parsePlan } from "../features/thread/handover.ts";
import { failed, newCommandId, UNREACHABLE, type Api, type PushReply, type Result } from "./contract.ts";
import { createStreamController } from "./stream.ts";
import { commandOrigin } from "./origin.ts";

/** A command may run git or start a worktree before it answers; its tries are bounded by this, each. */
const COMMAND_TIMEOUT_MS = 60_000;
/** The AI search reads threads with a model before it answers. */
const SEARCH_TIMEOUT_MS = 120_000;

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** A request whose reply `decode` turns into the type the screen reads: it gets whatever the host sent (an empty or
 *  unparsable body, a literal null). A refusal answers the host's error; a network failure, a timeout or the caller's
 *  cancel answers UNREACHABLE; a body the decoder refuses (it throws) answers the decoder's message. */
async function read<T>(url: string, decode: (raw: unknown) => T, o?: RequestOptions): Promise<Result<T>> {
  let reply: Reply;
  try {
    reply = await request(url, o);
  } catch {
    return failed(UNREACHABLE);
  }
  if (!reply.ok) return failed(replyError(reply));
  let data: T;
  try {
    data = decode(reply.json);
  } catch (e) {
    return failed(e instanceof Error ? e.message : String(e));
  }
  const at = reply.headers.get("X-Fyr-Read-At");
  return at ? { ok: true, data, readAt: at } : { ok: true, data };
}

export function createHttpApi(): Api {
  const stream = createStreamController(read);

  const postJson = async (path: string, body: unknown): Promise<PushReply> => {
    try {
      const r = await request(path, { method: "POST", body });
      const j = obj(r.json) as Partial<PushReply>;
      return r.ok ? { ok: j.ok !== false, error: j.error, delivered: j.delivered } : { ok: false, error: replyError(r) };
    } catch {
      return failed(UNREACHABLE);
    }
  };

  const post = async (path: string, action: string, threadId: string | undefined, args: Record<string, unknown> | undefined, origin?: string): Promise<CommandReply> => {
    // One commandId for every try: the host applies it once (I7), so a restart during a deploy is ridden out
    // (SPEC 0.5 V0.13).
    const body = { commandId: newCommandId(), action, threadId, args: args ?? {}, ...(origin ? { origin } : {}) };
    const press = currentPress(); // V0.unlock-every-screen: every try is the same press's
    let reply: CommandReply = failed(UNREACHABLE);
    const { gaveUp } = await sendWithRetry(
      async () => {
        try {
          const r = await request(path, { method: "POST", body, timeoutMs: COMMAND_TIMEOUT_MS, press });
          if (isTransient(r.status)) return r.status;
          reply = r.json && typeof r.json === "object" ? (r.json as CommandReply) : { ok: false, error: `HTTP ${r.status}` };
          if (!r.ok && reply.ok !== false) reply = { ok: false, error: `HTTP ${r.status}` };
          return r.status;
        } catch {
          return null;
        }
      },
      undefined,
      () => {
        if (stream.connState() !== "offline") stream.setConnState("connecting");
      },
    );
    return gaveUp ? { ok: false, error: "Fyr is restarting or not reachable; try again in a moment" } : reply;
  };

  const eachOne = async <T,>(host: HostId, path: string): Promise<T[]> => {
    try {
      const r = await request(hostPath(host, path));
      return r.ok ? arr<T>(r.json) : [];
    } catch {
      return [];
    }
  };

  /** A page of a thread's events; an answer without events is an empty page. */
  const readEvents = (host: HostId, threadId: string, query: string): Promise<Result<FyrEvent[]>> =>
    read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/events?${query}`), (j) => arr<FyrEvent>(obj(j).events).filter(isRecord).map((e) => stampEvent(e, host)));

  const mutate = async (path: string, body: unknown): Promise<{ ok: boolean; error?: string } & Record<string, unknown>> => {
    try {
      const r = await request(path, { method: "POST", body });
      const j = obj(r.json) as { ok?: boolean; error?: string } & Record<string, unknown>;
      return r.ok && j.ok !== false ? { ...j, ok: true } : { ...j, ok: false, error: replyError(r) };
    } catch {
      return failed(UNREACHABLE);
    }
  };

  return {
    mock: false,
    cache: true,
    pushes: true,
    fsList: (host, path) =>
      read(hostPath(host, `/fs/list?path=${encodeURIComponent(path)}`), (j) => decodeFsListing(j, path)),
    fsRecent: (host) => read(hostPath(host, "/fs/recent"), decodeDirs),
    fsRepos: (host) => read(hostPath(host, "/fs/repos"), decodeDirs),
    fsMkdir: (host, parent, name) =>
      read(
        hostPath(host, "/fs/mkdir"),
        (j) => {
          const path = obj(j).path;
          if (typeof path !== "string" || !path) throw new Error("The host did not say which folder it made");
          return path;
        },
        { method: "POST", body: { parent, name } },
      ),
    start: (h) => stream.start(h),
    stop: () => stream.stop(),
    reconnect: () => stream.reconnect(),
    async command(host, action, threadId, args) {
      // The host knows its own ids: the refs of its records go out bare, and the ids in the reply come back as refs.
      const origin = commandOrigin(action, threadId, args); // V0.round-measure: read with the refs, before they go out bare
      const r = await post(hostPath(host, "/command"), action, threadId ? bare(host, threadId) : threadId, unrefDeep(host, args), origin);
      if (!r.ok) return r;
      return {
        ...r,
        ...(r.threadId ? { threadId: ref(host, r.threadId) } : {}),
        ...(r.result && typeof r.result.id === "string" && (action.startsWith("project.") || action.startsWith("goal.") || action.startsWith("workspace.") || action.startsWith("stack.")) ? { result: { ...r.result, id: ref(host, r.result.id) } } : {}),
        ...(r.result && action === "host.slotOrder" && Array.isArray((r.result as { waiting?: unknown }).waiting) ? { result: stampSlots(r.result as never, host) as never } : {}),
      };
    },
    frontCommand: (action, args) => post(frontPath("/command"), action, undefined, args),
    events: (host, threadId, after = 0, limit = 400) => readEvents(host, threadId, `after=${after}&limit=${limit}`),
    async thread(host, threadId) {
      try {
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}`));
        if (!r.ok) return null;
        const t = decodeThread(r.json, host);
        if (!t.id) return null; // not a thread
        const info = addressable(stream.hostsNow()).find((x) => x.id === host);
        return info ? stampThread(t, info) : t;
      } catch {
        return null;
      }
    },
    async fullEvent(host, threadId, seq) {
      try {
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/events/${seq}`));
        return r.ok && isRecord(r.json) ? stampEvent(r.json as unknown as FyrEvent, host) : null;
      } catch {
        return null;
      }
    },
    eventsBefore: (host, threadId, before, limit = 400) => readEvents(host, threadId, `before=${before}&limit=${limit}`),
    pushKey: () =>
      read(frontPath("/push/key"), (j) => {
        const key = obj(j).publicKey;
        if (typeof key !== "string" || !key) throw new Error("The host sent no push key");
        return key;
      }),
    pushSubscribe(subscription, device) {
      return postJson(frontPath("/push/subscribe"), { subscription, device });
    },
    pushUnsubscribe(endpoint) {
      return postJson(frontPath("/push/unsubscribe"), { endpoint });
    },
    pushHidden(endpoint, hidden) {
      return postJson(frontPath("/push/hidden"), { endpoint, ...hidden });
    },
    pushPrefs(endpoint, prefs) {
      return postJson(frontPath("/push/prefs"), { endpoint, ...prefs });
    },
    pushTest(endpoint) {
      return postJson(frontPath("/push/test"), endpoint ? { endpoint } : {});
    },
    async uploadAttachment(host, file, onProgress, signal) {
      const headers = { "X-Fyr-Filename": encodeURIComponent(file.name || "file"), "Content-Type": file.type || "application/octet-stream" };
      const a = await upload(hostPath(host, "/attachments"), file, headers, onProgress, signal);
      const j = obj(a.json) as Partial<UploadReply> & { error?: string };
      if (a.status !== null && a.status >= 200 && a.status < 300 && j.id) return { ok: true, reply: j as UploadReply };
      if (a.status === 0) return { ok: false, status: 0, error: "cancelled" };
      return { ok: false, status: a.status, error: a.stalled ? "the host stopped answering" : typeof j.error === "string" ? j.error : undefined };
    },
    attachmentUrl,
    async uploadProjectIcon(host, projectId, file) {
      try {
        const r = await request(hostPath(host, `/projects/${encodeURIComponent(bare(host, projectId))}/icon`), { method: "POST", raw: file, headers: { "Content-Type": file.type || "application/octet-stream" } });
        return r.ok && (obj(r.json) as { ok?: boolean }).ok !== false ? { ok: true } : { ok: false, error: replyError(r) };
      } catch {
        return failed(UNREACHABLE);
      }
    },
    previewUrl,
    async commands(source) {
      const path =
        "threadId" in source
          ? `/threads/${encodeURIComponent(bare(source.host, source.threadId))}/commands`
          : `/commands?cwd=${encodeURIComponent(source.cwd)}&profile=${encodeURIComponent(source.profile)}`;
      return read(hostPath(source.host, path), decodeCommands);
    },
    threadLoad: (host, threadId, procs) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/load${procs ? "?procs=1" : ""}`), decodeThreadLoad),
    changes: (host, threadId) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/changes`), decodeChanges),
    filePatch: (host, threadId, path, since) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/changes?path=${encodeURIComponent(path)}${since ? `&since=${encodeURIComponent(since)}` : ""}`), (j) => decodeFilePatch(j, path)),
    providers: (host) => read(hostPath(host, "/providers"), decodeProviders),
    providersFound: (host) => read(hostPath(host, "/providers/found"), arr<FoundDTO>),
    autoMerge: (host) => read(hostPath(host, "/autoMerge"), arr<AutoMergeRepo>),
    autoDeploy: (host) => read(hostPath(host, "/autoDeploy"), decodeObject<AutoDeploySetting>),
    updates: (host) => read(hostPath(host, "/updates"), decodeUpdates),
    setup: (host) => read(hostPath(host, "/setup"), decodeSetup),
    systemAgents: (host) => read(hostPath(host, "/systemAgents"), decodeSystemAgents),
    authState: () => read(frontPath("/auth/state"), decodeAuthState),
    peerState: () => read(frontPath("/peer/state"), decodePeerState),
    peerAct: (action, body) => mutate(frontPath(`/peer/${action}`), body),
    authAct: (action, body) => mutate(frontPath(`/auth/${action}`), body),
    profiles: (host) => eachOne<Profile>(host, "/profiles"),
    // Slice 2b: each quota names the host it was read from, so its provider's name is that host's.
    async quota() {
      const lists = await Promise.all(addressable(stream.hostsNow()).filter((h) => h.online).map(async (h) => (await eachOne<Quota>(h.id, "/quota")).map((q) => ({ ...q, host: h.name, hostId: h.id }))));
      return lists.flat();
    },
    async usage(q, only) {
      // only: each host to ask and its own filter (a project's id is its host's); without it every online host.
      const on = addressable(stream.hostsNow()).filter((h) => h.online && (!only || h.id in only));
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, `/usage${usageSearch(only ? { ...q, where: { ...q.where, ...only[h.id] } } : q)}`), (j) => decodeUsage(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async usageOverhead(q, only) {
      const on = addressable(stream.hostsNow()).filter((h) => h.online && (!only || h.id in only));
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, `/usage/overhead${usageSearch({ ...q, group: [], where: { ...q.where, ...(only?.[h.id] ?? {}) } })}`), (j) => decodeOverhead(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async usageQuota() {
      const on = addressable(stream.hostsNow()).filter((h) => h.online);
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, "/usage/quota"), (j) => decodeUsageQuota(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async load() {
      const lists = await Promise.all(
        addressable(stream.hostsNow())
          .filter((h) => h.online)
          .map(async (h) => (await eachOne<HostLoad>(h.id, "/load")).map((l) => stampLoad(l, h.id))),
      );
      return lists.flat();
    },
    async handoverPlan(host, threadId, profile) {
      const q = profile ? `?profile=${encodeURIComponent(profile)}` : "";
      return read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/handover${q}`), (j) => {
        const plan = parsePlan(j);
        if (!plan) throw new Error("The host sent no handover plan");
        return plan;
      });
    },
    async boardVisit() {
      // Each host keeps the owner's boardSeenAt (F13); until the store is per host the first host's is the one returned.
      const seen = await Promise.all(
        addressable(stream.hostsNow())
          .filter((h) => h.online)
          .map(async (h) => {
            try {
              const r = await request(hostPath(h.id, "/board/visit"), { method: "POST", body: {} });
              const seenAt = obj(r.json).seenAt;
              return r.ok && typeof seenAt === "string" ? seenAt : null;
            } catch {
              return null;
            }
          }),
      );
      return seen.find((x) => x !== null) ?? null;
    },
    fileStat: (host, threadId, paths) =>
      read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files/stat`), decodeFileStats, { method: "POST", body: { paths } }),
    async fileText(host, threadId, path, signal) {
      try {
        const text = await requestText(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files?path=${encodeURIComponent(path)}`), signal);
        return text === null ? failed("no such file") : { ok: true, data: text };
      } catch {
        return failed(UNREACHABLE);
      }
    },
    forwardUrl: (host, threadId, port, rest) => forwardOpenPath(host, bare(host, threadId), port, rest),
    fileUrl: (host, threadId, path) => (host ? hostUrl(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files?path=${encodeURIComponent(path)}`) : ""),
    searchThreads: (host, query, ids, signal) => read(hostPath(host, "/search"), decodeHits, { method: "POST", body: { query, ids }, signal, timeoutMs: SEARCH_TIMEOUT_MS }),
    async prDetail(host, threadId, fresh, prUrl) {
      try {
        const q = new URLSearchParams();
        if (fresh) q.set("fresh", "1");
        if (prUrl) q.set("pr", prUrl);
        const qs = q.toString();
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/pr${qs ? `?${qs}` : ""}`));
        const j = obj(r.json);
        if (!r.ok && typeof j.error !== "string") return { error: `HTTP ${r.status}` };
        return typeof j.error === "string" ? { error: j.error } : decodePrReply(j);
      } catch {
        return { error: "Fyr is not reachable." };
      }
    },
    async presence(open, device) {
      try {
        const body = open ? { host: open.host, threadId: bare(open.host, open.threadId), device } : { host: "", threadId: "", device };
        await request(frontPath("/presence"), { method: "POST", body, keepalive: true });
      } catch {
        /* best effort */
      }
    },
    async pushStatus(endpoint) {
      try {
        const r = await request(frontPath("/push/status"), { method: "POST", body: { endpoint } });
        const known = obj(r.json).known;
        return r.ok && typeof known === "boolean" ? known : null;
      } catch {
        return null;
      }
    },
  };
}
