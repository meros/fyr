// V0.root-any-host: what a host of the mock says of Run as root (mock-api.ts &root=…&ask=…).
import type { RootKeyRow } from "../features/hosts/devices.ts";
import type { HostId } from "../state/hostid.ts";
import type { HostRoot, RootSent } from "../features/hosts/root-host.ts";

const PRINT = "ab12 cd34 ef56 7890";

export function mockRootReader(mode: string | null, ask: string | null): (host: HostId) => Promise<HostRoot | null> {
  const key = (id: string, name: string, fingerprint: string) => ({ id, name, rpId: location.hostname, origins: [location.origin], fingerprint });
  return () => {
    if (!mode) return Promise.resolve(null);
    const tablet = key("mock-tablet", "tablet · desk.example.ts.net", "77aa 01bc 9d3e 5f20");
    return Promise.resolve({
      helper: mode !== "helper",
      install: "nixos",
      ...(mode === "terminal" ? { prompt: "no polkit authentication agent runs in your session" } : {}),
      keys: mode === "helper" ? [] : mode === "ready" ? [key("mock-root-key", "phone · desk.example.ts.net", PRINT), tablet] : [tablet],
      ...(ask === "asking" ? { ask: { id: "mock-root-key", state: "asking" as const } } : {}),
    });
  };
}

/** The key is sent, whatever the host. */
export const mockRootSend = (): Promise<RootSent> => Promise.resolve({ ok: true, fingerprint: PRINT });

/** This device's own key, for Settings. */
export const mockRootKeys = (): RootKeyRow[] => [
  { id: "mock-root-key", name: "phone · desk.example.ts.net", rpId: location.hostname, origin: location.origin, fingerprint: PRINT, created: "2026-01-01T00:00:00Z" },
];
