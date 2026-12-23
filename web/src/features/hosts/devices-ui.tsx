// SPEC V0.157, decision 0030 3.4: Settings → Sign-in (V0.settings-ia: was Devices), one page on the desktop and the
// phone. In this order: the devices that wait, with Allow and Deny; the ones that are signed in on any host, one row
// for each phone or computer with its sessions folded under it (V0.one-client-per-device), with Sign out; the ones that
// were signed out, with Allow again; Add a device (a link and a QR code, valid once for 10 minutes); Allow by code; whether signing in is required; and last,
// how this device gets in. The width is the only difference.
import { type ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import type { Api } from "../../api/index.ts";
import { AddDeviceQR } from "./add-device-qr.tsx";
import {
  blockedLine,
  codeShow,
  deviceLine,
  devicesNeed,
  sessionLines,
  splitDevices,
  typedCode,
  type AuthState,
  type DeviceRow,
} from "./devices.ts";
import {
  ConfirmButton,
  Empty,
  Group,
  LoadError,
  Row,
  Skeleton,
  Switch,
  useSet,
} from "../../settings/settings-rows.tsx";
import { Button } from "../../ui/index.ts";
import { RootKeyGroup } from "./root-key-ui.tsx";
import {
  confirm,
  enrol,
  forgetRootKey,
  inDesktopApp,
  passkeysWork,
} from "./unlock.ts";

type DevicesApi = Pick<Api, "authState" | "authAct">;

/** The state of Settings → Sign-in, read by the page and by the nav's line; it reloads every 5 s while shown. */
export function useAuthState(
  api: Partial<DevicesApi>,
  live: boolean,
): { s: AuthState | null; err: string | null; reload(): void } {
  const [s, setS] = useState<AuthState | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const load = () => {
    if (!api.authState) return;
    void api
      .authState()
      .then((r) => (r.ok ? (setS(r.data), setErr(null)) : setErr(r.error)));
  };
  /* eslint-disable react-hooks/exhaustive-deps -- polls while live and reloads when the auth API appears (a boolean); load is a new function each render */
  useEffect(() => {
    load();
    if (!live) return;
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [live, !!api.authState]);
  /* eslint-enable react-hooks/exhaustive-deps */
  return { s, err, reload: load };
}

export function DevicesPage({
  api,
  now,
  st,
  bottom,
}: {
  api: DevicesApi;
  now: number;
  st: { s: AuthState | null; err: string | null; reload(): void };
  /** optional extra group at the bottom */ bottom?: ComponentChildren;
}) {
  const env = useSet();
  const { s, err, reload } = st;
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const [code, setCode] = useState("");
  if (err && !s)
    return (
      <>
        <LoadError text={err} onRetry={reload} />
        {bottom}
      </>
    );
  if (!s)
    return (
      <>
        <Skeleton rows={3} label="Devices" />
        {bottom}
      </>
    );

  const act = async (
    action: Parameters<DevicesApi["authAct"]>[0],
    body: Record<string, unknown>,
  ): Promise<Record<string, unknown> | null> => {
    setBusy(true);
    setMsg(null);
    const r = await api.authAct(action, body);
    setBusy(false);
    if (!r.ok) {
      setMsg(String(r.error ?? "Could not update sign-in settings."));
      return null;
    }
    env.saved();
    reload();
    return r as Record<string, unknown>;
  };
  // V0.passkey-step-up: this device's own passkey, set up or used from its row (the owner's press starts the browser's
  // passkey sheet).
  const ceremony = async (f: typeof enrol) => {
    setBusy(true);
    setMsg(null);
    const r = await f();
    setBusy(false);
    if (!r.ok) {
      if (!r.cancelled) setMsg(r.error);
      return;
    }
    env.saved();
    reload();
  };
  // V0.root-any-host: a host that is away loses the key once it is back, and the owner is told which.
  const forgetKey = async (id: string) => {
    let later: string[] = [];
    await ceremony(async () => {
      const r = await forgetRootKey(id);
      later = (r.ok && r.later) || [];
      return r;
    });
    if (later.length)
      setMsg(
        `Removed. ${later.join(" and ")} did not answer: the key is taken out there once it is back.`,
      );
  };
  const { signedIn, waiting } = splitDevices(s);
  const ro = env.readOnly || busy;
  const you = s.you;

  const approve = async () => {
    if (await act("approve", { code })) setCode("");
  };

  return (
    <>
      {msg && (
        <div class="seterr" role="alert">
          {msg}
        </div>
      )}
      {/* What waits for the owner is first on the page. Each waiting device is counted (settings-nav.ts
          settingsCounts), so its row carries the amber chip. */}
      {waiting.length > 0 && (
        <Group
          label="Waiting"
          title={`Waiting for you (${devicesNeed(s)})`}
          foot="Allow a device only if it is yours: the code on its screen is the same as here."
        >
          {waiting.map((d) => (
            <Row
              key={d.id}
              class="dev wait"
              acts
              title={d.name}
              desc={<span class="mono">{codeShow(d.code)}</span>}
              end={
                <>
                  <span class="pst needs-login">Waiting</span>
                  <Button
                    class="btn"
                    disabled={ro || !you}
                    onClick={() => void act("approve", { id: d.id })}
                  >
                    Allow
                  </Button>
                  <Button
                    class="btn"
                    disabled={ro || !you}
                    onClick={() => void act("deny", { id: d.id })}
                  >
                    Deny
                  </Button>
                </>
              }
            />
          ))}
        </Group>
      )}
      <Group
        label="Devices"
        title="Signed in"
        foot="Signing a device out ends it on every host. A read-only device reads everything and changes only its own view, on every host."
        how="Sign out ends all its sessions and closes what they have open; the devices it added go with it. A device on Tailscale cannot sign in again until you allow it. Read-only holds on every host, and for the servers of threads too: a read-only device opens none. It cannot add, approve or sign out another device, or switch itself back; a full device or fyr device readonly on the host can. With a passkey it unlocks writes for 5 minutes at a time: switching it to read-only, or Allow unlock setup on its row, lets it set one up in the next 10 minutes (press the lock mark on it). Adding or approving a device and pairing a host need a full device's passkey (Confirm with passkey on its row, or the browser asks when you press), or fyr device and fyr pair on the machine that runs Fyr, which never ask for one."
      >
        {signedIn.length === 0 && <Empty text="No device is signed in." />}
        {signedIn.map((d) => (
          <DeviceItem
            key={d.id}
            d={d}
            now={now}
            you={you === d.id}
            disabled={ro || !you}
            onSignOut={() => void act("revoke", { id: d.id })}
            onAllow={() => void act("allow", { id: d.id })}
            onReadOnly={(on) => void act("readonly", { id: d.id, on })}
            onUnlockSetup={() => void act("unlock-setup", { id: d.id })}
            onUnlockRemove={() => void act("unlock-remove", { id: d.id })}
            onPasskey={(f) => void ceremony(f)}
          />
        ))}
      </Group>
      {/* V0.root-key: this device's Run as root key (both fronts; the page's width is the only difference). */}
      {you && s.root && (
        <RootKeyGroup
          root={s.root}
          host={typeof location !== "undefined" ? location.hostname : ""}
          disabled={ro}
          onForget={(id) => void forgetKey(id)}
        />
      )}
      {!!s.blocked?.length && (
        <Group
          label="Signed out"
          title="Signed out"
          foot="These devices cannot sign in, on any host, until you allow them."
        >
          {s.blocked.map((b) => (
            <Row
              key={b.id}
              class="devout"
              title={b.name}
              desc={blockedLine(b, now)}
              end={
                <Button
                  class="btn"
                  disabled={ro || !you}
                  onClick={() => void act("allow", { id: b.id })}
                >
                  Allow again
                </Button>
              }
            />
          ))}
        </Group>
      )}
      <AddDeviceQR
        api={api}
        disabled={ro || !you}
        onCreated={() => {
          env.saved();
          reload();
        }}
      />
      {/* One word for the act: a waiting device is allowed by its row's Allow, or by typing its code here. */}
      <Group
        label="Allow by code"
        title="Allow by code"
        foot="Type the code a device that is not signed in shows, or run fyr device approve on the host."
      >
        <Row
          stack
          title="Code"
          end={
            <span class="codein">
              <span class="inl">
                <input
                  class="mono"
                  type="text"
                  aria-label="Code of the device to allow"
                  autocomplete="off"
                  autocapitalize="characters"
                  spellcheck={false}
                  placeholder="ABCD-1234"
                  value={code}
                  disabled={ro || !you}
                  onInput={(e) =>
                    setCode(typedCode((e.target as HTMLInputElement).value))
                  }
                />
              </span>
              <Button
                class="btn"
                disabled={ro || !you || code.length !== 8}
                onClick={() => void approve()}
              >
                Allow
              </Button>
            </span>
          }
        />
      </Group>
      {bottom}
      {!you && (
        <div class="note">
          Sign in to change anything here: run{" "}
          <span class="mono">fyr open</span> on the host.
        </div>
      )}
    </>
  );
}

/** A signed-in device. Signing one out cannot be taken back from its row (it must sign in again), so the button asks
 *  in place (settings-rows.tsx ConfirmButton). One word on every row, this device's and another's: "Sign out…".
 *  "this device" is a small pill beside the name. */
function DeviceItem({
  d,
  now,
  you,
  disabled,
  onSignOut,
  onAllow,
  onReadOnly,
  onUnlockSetup,
  onUnlockRemove,
  onPasskey,
}: {
  d: DeviceRow;
  now: number;
  you: boolean;
  disabled: boolean;
  onSignOut(): void;
  onAllow(): void;
  onReadOnly(on: boolean): void;
  onUnlockSetup(): void;
  onUnlockRemove(): void;
  onPasskey(f: typeof enrol): void;
}) {
  const ses = sessionLines(d, now);
  const setupOpen =
    !!d.unlockSetupUntil && Date.parse(d.unlockSetupUntil) > now;
  // A passkey belongs to an address (0042): this device's own counts at the name this page was opened by.
  const here =
    typeof location !== "undefined" &&
    !!d.unlock?.includes(location.hostname.toLowerCase());
  const full = !d.readOnly && !d.blocked;
  // A desktop app confirms through the machine's owner socket when a press needs it (unlock.ts askConfirm), so its own
  // row offers no passkey: its web view has none to use. The phone's row does.
  const own = full && you && !inDesktopApp();
  // The row's own buttons beside Read-only and Sign out: with any, the phone puts them on a line of their own.
  const extra =
    d.blocked ||
    (d.readOnly && !you && (!!d.unlock?.length || !setupOpen)) ||
    (full && !you && !!d.unlock?.length) ||
    (own && (here || (setupOpen && passkeysWork())));
  return (
    <Row
      class="dev"
      title={
        <>
          {d.name}
          {you && <span class="pst thisdev">this device</span>}
        </>
      }
      acts={extra}
      desc={
        <>
          {deviceLine(d, now)}
          {ses && (
            <details class="sg-how devses">
              <summary>{ses.label}</summary>
              {ses.lines.map((l, i) => (
                <span key={i}>{l}</span>
              ))}
            </details>
          )}
        </>
      }
      end={
        <>
          {d.blocked && (
            <Button class="btn" disabled={disabled} onClick={onAllow}>
              Allow again
            </Button>
          )}
          {/* V0.readonly-client (decision 0042 6): read-only reads everything and changes only its own view. A
              read-only device cannot switch itself back: the front refuses it (rule 5), so its own switch is off. */}
          <label class="devro">
            <span>Read-only</span>
            <Switch
              on={!!d.readOnly}
              label={`${d.name} is read-only`}
              disabled={disabled || (you && !!d.readOnly)}
              onChange={onReadOnly}
            />
          </label>
          {/* V0.passkey-unlock (decision 0042 4): a full device lets a read-only one set up its passkey (10 minutes), or
              takes its unlock away. A read-only device does neither for itself (rule 5): the front refuses it. */}
          {d.readOnly && !you && !d.unlock?.length && !setupOpen && (
            <Button class="btn" disabled={disabled} onClick={onUnlockSetup}>
              Allow unlock setup
            </Button>
          )}
          {d.readOnly && !you && !!d.unlock?.length && (
            <ConfirmButton
              label="Remove unlock"
              disabled={disabled}
              onConfirm={onUnlockRemove}
            />
          )}
          {/* V0.passkey-step-up (0030 Amendment 2 (4)): adding or approving a device and pairing a host need a full
              device's passkey. Another full device's row takes its passkey away (fyr open or fyr device unlock-setup on
              the machine lets one set one up); this device's own row sets one up inside its window and confirms with
              it (5 minutes). */}
          {full && !you && !!d.unlock?.length && (
            <ConfirmButton
              label="Remove passkey"
              disabled={disabled}
              onConfirm={onUnlockRemove}
            />
          )}
          {own && !here && setupOpen && passkeysWork() && (
            <Button
              class="btn"
              disabled={disabled}
              onClick={() => onPasskey(enrol)}
            >
              Set up passkey
            </Button>
          )}
          {own && here && (
            <Button
              class="btn"
              disabled={disabled}
              onClick={() => onPasskey(confirm)}
            >
              Confirm with passkey
            </Button>
          )}
          <ConfirmButton
            label="Sign out"
            disabled={disabled}
            onConfirm={onSignOut}
          />
        </>
      }
    />
  );
}
