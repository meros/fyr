// Decision 0049 (Pillar 5.1): shared AddDeviceQR component used by both Settings → Sign-in and
// Hosts → <host> → Overview & Setup, so device pairing QR generation and link copying live in one place.

import { useRef, useState } from "preact/hooks";
import type { Api } from "../../api/index.ts";
import { Button, CopyButton } from "../../ui/index.ts";
import { Group, Row, useSet } from "../../settings/settings-rows.tsx";

export interface AddDeviceQROutput {
  url: string;
  svg?: string;
  name: string;
  /** V0.device-add-origin: set when the link is on this computer's loopback name only, which no phone opens. */
  note?: string;
}

export interface AddDeviceQRProps {
  api: Pick<Api, "authAct">;
  /** Disable creation (offline, not signed in, or parent busy). */
  disabled?: boolean;
  /** Compact mode for Setup checks: renders inline button + QR box without the Name group chrome. */
  compact?: boolean;
  /** Called after a link is successfully created (e.g. to reload auth state and mark saved). */
  onCreated?(): void;
  /** Report errors to a parent alert banner (compact mode); otherwise renders inline. */
  onError?(err: string | null): void;
  /** Optional link to Sign-in page when shown inside Host Overview & Setup. */
  onOpenSignIn?(): void;
}

export function AddDeviceQR({ api, disabled, compact, onCreated, onError, onOpenSignIn }: AddDeviceQRProps) {
  const env = useSet();
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [added, setAdded] = useState<AddDeviceQROutput | null>(null);
  const input = useRef<HTMLInputElement>(null);

  const ro = env.readOnly || busy || !!disabled;

  const create = async () => {
    setBusy(true);
    setErr(null);
    onError?.(null);
    try {
      const label = compact ? "a new device" : name.trim() || "a new device";
      const r = await api.authAct("add", compact ? {} : { name: label });
      if (!r.ok) {
        const msg = String(r.error ?? "Could not create a pairing link");
        if (onError) onError(msg);
        else setErr(msg);
        return;
      }
      setAdded({ url: String(r.url ?? ""), svg: typeof r.svg === "string" ? r.svg : undefined, name: label, note: r.reachable === false && typeof r.note === "string" ? r.note : undefined });
      onCreated?.();
    } finally {
      setBusy(false);
    }
  };

  if (compact) {
    return (
      <div class="add-qr-compact">
        {!added ? (
          <div class="setup-acts">
            <Button size="sm" class="btn sm" disabled={ro} onClick={() => void create()}>
              {busy ? "Creating…" : "Show phone QR"}
            </Button>
            {onOpenSignIn && (
              <Button size="sm" class="btn sm" onClick={onOpenSignIn}>
                Open Sign-in
              </Button>
            )}
          </div>
        ) : (
          <div class="setup-box setup-qr">
            {added.svg && <div class="setup-qr-svg" dangerouslySetInnerHTML={{ __html: added.svg }} />}
            <span class="mono setup-qr-url">{added.url}</span>
            <p class="setup-why">Valid once, for 10 minutes.</p>
            {added.note && (
              <p class="setup-why" role="note">
                {added.note}
              </p>
            )}
            <div class="setup-acts">
              {added.url && <CopyButton text={added.url} label="Copy link" size="sm" class="btn sm" />}
              <Button size="sm" class="btn sm" disabled={ro} onClick={() => void create()}>
                {busy ? "Creating…" : "New QR"}
              </Button>
              <Button size="sm" class="btn sm" onClick={() => setAdded(null)}>
                Dismiss
              </Button>
              {onOpenSignIn && (
                <Button size="sm" class="btn sm" onClick={onOpenSignIn}>
                  Open Sign-in
                </Button>
              )}
            </div>
          </div>
        )}
        {err && (
          <div class="seterr" role="alert">
            {err}
          </div>
        )}
      </div>
    );
  }

  return (
    <Group label="Add a device" title="Add a device" foot="Open the link or scan the code on the other device; it works once, for 10 minutes." how="A device you add is signed out when this one is.">
      <Row
        stack
        title="Name"
        error={err}
        end={
          <span class="inl">
            <input ref={input} type="text" aria-label="Name of the new device" placeholder="Kitchen tablet" value={name} disabled={ro} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
          </span>
        }
      />
      <Row
        title="Sign-in link"
        desc="For the device named above."
        end={
          <Button class="btn" disabled={ro} onClick={() => void create()}>
            {busy ? "Creating…" : "Create link"}
          </Button>
        }
      />
      {added && (
        <Row col class="addout" title={`Link for ${added.name}`} desc={added.note}>
          {added.svg && <img class="qrimg" alt="QR code of the sign-in link" width="192" height="192" src={`data:image/svg+xml;utf8,${encodeURIComponent(added.svg)}`} />}
          <span class="inl linkout">
            <input class="mono" readOnly aria-label="Sign-in link" value={added.url} onFocus={(e) => (e.target as HTMLInputElement).select()} />
            {added.url && <CopyButton text={added.url} label="Copy link" size="sm" class="btn sm" />}
          </span>
        </Row>
      )}
    </Group>
  );
}
