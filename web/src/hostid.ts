// Decision 0031 slice 2b (V0.client-per-host): a host's install id as its own type. Every call to a host names one (urls.ts, api.ts), and a
// string is not one: an id comes only from what the front lists (`hosts[].id`, decodeHosts) or from the host a record
// came in, so `t.hostId ?? ""` or a name does not typecheck where a host is called. Where no host is known the screen
// says so or offers nothing; it never picks one.

declare const HOST_ID: unique symbol;

/** An install id ("F7QK-2M9X-AB34-CD56"), never "". */
export type HostId = string & { readonly [HOST_ID]: true };

/** The id in a decoded value (a front's host list, a stream frame, a stored record): a non-empty string, else none. */
export function asHostId(v: unknown): HostId | undefined {
  return typeof v === "string" && v ? (v as HostId) : undefined;
}

// ---- refs (decision 0031 2.5) ----
// A record is named by the pair (host id, record id), written `<hostId>/<recordId>`. The client's own id of a thread or a
// project is its ref: nothing the client keys (the store, the cache, a draft, the selection, an open thread) can then
// mix two hosts' records, whatever ids the hosts mint. The host's own id stays in `rid`, and every call to a host sends
// that: `bare` takes the ref's host off again, and `unrefDeep` does it in a command's arguments. An id inside a record
// that points at another record (a thread's project, its parent, a change's threads) is the same host's: it becomes a ref too.

/** The ref of a record: `<hostId>/<id>`; a host with no install id has none, and its id stays as it is. */
export function ref(host: string, id: string): string {
  return host && id ? `${host}/${id}` : id;
}

/** The host's own id of a ref of that host; any other string is returned as it is. */
export function bare(host: string, id: string): string {
  return host && id.startsWith(`${host}/`) ? id.slice(host.length + 1) : id;
}

/** `value` with every string that is a ref of `host` made bare: a command's arguments name records by the host's own ids. */
export function unrefDeep<T>(host: string, value: T): T {
  if (typeof value === "string") return bare(host, value) as T;
  if (Array.isArray(value)) return value.map((x) => unrefDeep(host, x)) as T;
  if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, unrefDeep(host, v)])) as T;
  return value;
}
