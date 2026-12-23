// Service-worker network-first strategy (V0.sw-navigate-fetch).
// Never passes a RequestInit (such as { signal }) to the network request: constructing Request(req, init)
// from a navigate request resets mode to "same-origin" and destination to "empty", stripping
// Sec-Fetch-Mode: navigate and Sec-Fetch-Dest: document so authmw.isDocument returns false and
// a revoked session renders raw 401 JSON instead of the HTML sign-in page.

/** Bound flaky mobile ("lie-fi") shell fetches when a precached copy is ready. */
export const NETWORK_TIMEOUT_MS = 3500;

export interface CacheLike {
  match(req: RequestInfo, options?: CacheQueryOptions): Promise<Response | undefined>;
  put(req: RequestInfo, res: Response): Promise<void>;
}

/** Network first with a bounded wait when a precached response exists; calls doFetch(req) with no RequestInit. */
export async function networkFirst(
  req: Request,
  cache: CacheLike,
  doFetch: (req: Request) => Promise<Response>,
  fallbackPath?: string,
  timeoutMs = NETWORK_TIMEOUT_MS,
): Promise<Response> {
  const hit = (await cache.match(req, { ignoreSearch: !!fallbackPath })) ?? (fallbackPath ? await cache.match(fallbackPath) : undefined);
  let settled = false;
  const fetchPromise = (() => {
    try {
      return doFetch(req);
    } catch (err) {
      return Promise.reject(err);
    }
  })();
  const net = fetchPromise.then((res) => {
    const shouldCache = res.ok && res.type === "basic" && (!fallbackPath || /^\/(index\.html)?$/.test(new URL(req.url).pathname));
    if (shouldCache) {
      // A navigation refreshes the cached shell page; other requests refresh themselves.
      void cache.put(fallbackPath ?? req, settled ? res : res.clone()).catch(() => undefined);
    } else if (settled) {
      void res.body?.cancel?.().catch(() => undefined);
    }
    return res;
  });
  if (!hit) return net;
  let timer: ReturnType<typeof setTimeout> | null = null;
  try {
    return await Promise.race([
      net.catch(() => hit),
      new Promise<Response>((resolve) => {
        timer = setTimeout(() => resolve(hit), timeoutMs);
      }),
    ]);
  } finally {
    settled = true;
    if (timer !== null) clearTimeout(timer);
    void net.catch(() => undefined);
  }
}
