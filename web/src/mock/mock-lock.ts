// V0.unlock-every-screen, for the layout test and screenshots: &readonly=locked is a read-only device that has a
// passkey. A command that writes goes through the client's own request() and unlock code first, against a front that
// refuses it as the real one does (internal/front/readonly.go) until the passkey unlocked the device. Only the front
// and the passkey itself are made up: window.__fyrPasskey is what the passkey does ("ok", or "cancel"), and
// window.__fyrLock counts what was asked.
import { request, replyError } from "../api/fetch.ts";
import type { CommandReply } from "../state/types/state.ts";

const WRITE = "/mock/write";
const VIEW = /^thread\.(markSeen|markUnseen|snooze|unsnooze|pin|unpin)|^front\.projectOrder/;

interface Counts {
  refused: number;
  passkeys: number;
  taken: number;
}

/** Installs the locked front; answers what a command must pass before the fixtures take it. */
export function mockLockedFront(): (action: string) => Promise<CommandReply | null> {
  const g = globalThis as { __fyrPasskey?: "ok" | "cancel"; __fyrLock?: Counts & { end(): void; slowMs?: number } };
  let until = 0;
  const n = (g.__fyrLock = { refused: 0, passkeys: 0, taken: 0, end: () => (until = 0) } as Counts & { end(): void; slowMs?: number });
  const real = window.fetch.bind(window);
  const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  window.fetch = async (input, init) => {
    const url = String(input);
    if (url === WRITE) {
      if (Date.now() < until) return n.taken++, json(200, { ok: true });
      if (n.slowMs) await new Promise((r) => setTimeout(r, n.slowMs));
      n.refused++;
      return json(403, { ok: false, locked: true, error: "This device is read-only: it reads and changes its own view. Switch it back from a full device or with fyr device readonly." });
    }
    if (url.endsWith("/auth/passkey/challenge")) return json(200, { ok: true, publicKey: { challenge: "AAAA", rpId: location.hostname, allowCredentials: [{ type: "public-key", id: "AQ" }] } });
    if (url.endsWith("/auth/unlock")) return (until = Date.now() + 5 * 60_000), json(200, { ok: true, until: new Date(until).toISOString() });
    if (url.endsWith("/auth/lock")) return (until = 0), json(200, { ok: true });
    return real(input, init);
  };
  const b = new Uint8Array([1]).buffer;
  Object.defineProperty(navigator.credentials, "get", {
    configurable: true,
    value: async () => {
      n.passkeys++;
      if (g.__fyrPasskey === "cancel") throw new DOMException("cancelled", "NotAllowedError");
      return { id: "AQ", response: { clientDataJSON: b, authenticatorData: b, signature: b } };
    },
  });
  return async (action) => {
    if (VIEW.test(action)) return null;
    const r = await request(WRITE, { method: "POST", body: { action } });
    return r.ok ? null : { ok: false, error: replyError(r) };
  };
}
