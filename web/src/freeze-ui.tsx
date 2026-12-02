// V0.freeze-all: the frozen-host line, in the update banner's place and style (V0.39), one per frozen host, with its
// Unfreeze press. Desktop and phone share this component (CLAUDE.md); the phone's targets are 44 px (touch, `.m`).
// It appears only from the owner's own press (here or on another device): it takes no focus and changes no field.
import { useState } from "preact/hooks";
import { freezeLine } from "./freeze.ts";
import type { HostInfo } from "./hosts.ts";
import type { HostId } from "./hostid.ts";

export function FreezeBanner({ hosts, now, phone, onThaw }: { hosts: HostInfo[]; now: number; phone?: boolean; onThaw(id: HostId): Promise<string | null> }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<{ host: string; text: string } | null>(null);
  const frozen = hosts.filter((h) => h.freeze?.on);
  if (!frozen.length) return null;
  const multiHost = hosts.length > 1;
  return (
    <>
      {frozen.map((h) => {
        const line = freezeLine(h.name, h.freeze!, multiHost, now);
        const thaw = async () => {
          if (!h.id) return setErr({ host: h.name, text: "This host reports no id, so nothing can be sent to it until it updates" });
          setBusy(h.name);
          const e = await onThaw(h.id);
          setBusy(null);
          setErr(e ? { host: h.name, text: e } : null);
        };
        return (
          <div key={h.name} class={`dbn fail frz${phone ? " m" : ""}`} role="status" aria-live="polite">
            <span class="dbn-x" title={line}>
              <span class="dbn-dot" aria-hidden="true" />
              <span class="dbn-t">{err?.host === h.name ? `${line}. Unfreeze failed: ${err.text}` : line}</span>
            </span>
            <button class="dbn-b" disabled={busy === h.name || !h.online} title={h.online ? undefined : `${h.name} is offline`} onClick={() => void thaw()}>
              {busy === h.name ? "Unfreezing…" : "Unfreeze"}
            </button>
          </div>
        );
      })}
    </>
  );
}
