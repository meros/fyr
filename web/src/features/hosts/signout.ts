// SPEC V0.157, decision 0030 3.4: a device that was revoked (or whose session ended) must land on the signed-out
// page, not sit on "offline". The page's stream fails when the host refuses it, and the client asks once whether
// that is why: an /api/state answer of 401 with signedOut reloads the page, which the front then answers with the
// sign-in page. Reloading is rate limited so a page that cannot be signed in does not reload in a loop.

import { sessionStore } from "../../state/prefs.ts";
import { whenIdle } from "../thread/activity.ts";

/** Whether a 401 body is the front's "this device is not signed in". */
export function isSignedOut(status: number, body: unknown): boolean {
  return status === 401 && typeof body === "object" && body !== null && (body as { signedOut?: unknown }).signedOut === true;
}

/** Reload at most once in 10 s. */
export function mayReload(last: number | null, now: number): boolean {
  return last === null || !(now - last < 10_000);
}

const KEY = "fyr.signedOutReload";

/** What the front answers to GET /state: its status and body. The Api makes the call (api.ts), so this file has no fetch. */
type StateProbe = () => Promise<{ status: number; body: unknown }>;

/** Ask whether the host refuses this device; if it says signed out, reload (once in 10 s). */
export async function reloadIfSignedOut(probe: StateProbe): Promise<boolean> {
  try {
    const r = await probe();
    if (!isSignedOut(r.status, r.body)) return false;
    const kv = sessionStore();
    try {
      if (!mayReload(Number(kv?.getItem(KEY)) || null, Date.now())) return false;
      kv?.setItem(KEY, String(Date.now()));
    } catch {
      /* storage full: reload anyway, once per call */
    }
    // V0.no-interrupt-rest (4): not under the owner's fingers. What they type is kept by the draft store, and the sign-in
    // page comes once they pause (activity.ts `whenIdle`).
    whenIdle(() => location.reload());
    return true;
  } catch {
    return false;
  }
}
