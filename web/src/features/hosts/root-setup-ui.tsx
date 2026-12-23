// V0.root-any-host: sets this device up to approve root commands on one host, one step at a time, wherever the owner
// is: on a Run card that needs it and in Settings → Sign-in → Run as root, on the desktop and the phone. It opens only
// from the owner's press (U26). The page adds no key: the host's password does, on its own screen or in its terminal.
import { useEffect, useState } from "preact/hooks";
import type { HostId } from "../../state/hostid.ts";
import { addCommand, helperHow, pageOrigin, sendRootKey, setupStep, useHostRoot, useMyRootKeys, type HostRoot } from "./root-host.ts";
import { Button, Callout, CodeWell, CopyButton } from "../../ui/index.ts";
import { makeRootKey } from "./unlock.ts";

/** Reads the host again this often while the owner waits for the key to be added. */
const WATCH_MS = 2000;

export function RootSetup({ hostId, host, onClose }: { hostId: HostId; host: string; onClose(): void }) {
  const root = useHostRoot(hostId, WATCH_MS);
  return (
    <div class="rootsetup" role="group" aria-label={`Set up root on ${host}`}>
      {root ? <Steps root={root} hostId={hostId} host={host} /> : <p>{root === null ? `${host} runs an older Fyr. Update it first.` : "Asking the host…"}</p>}
      <Button variant="ghost" onClick={onClose}>
        Close
      </Button>
    </div>
  );
}

function Steps({ root, hostId, host }: { root: HostRoot; hostId: HostId; host: string }) {
  const mine = useMyRootKeys();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [print, setPrint] = useState("");
  const step = setupStep(root, { mine, works: true, origin: pageOrigin() });
  const key = mine.at(-1) ?? "";
  const adds = step === "ask" || step === "terminal" || step === "asking";
  // The key waits on the host as soon as there is one, so fyr root key add finds it there whatever the owner does next.
  useEffect(() => {
    if (!adds || !key) return;
    let live = true;
    void sendRootKey(key, hostId, false).then((r) => {
      if (!live) return;
      if (r.ok) setPrint(r.fingerprint);
      else setError(r.error);
    });
    return () => {
      live = false;
    };
  }, [adds, key, hostId]);
  const go = async (f: () => Promise<{ ok: boolean; error?: string; cancelled?: boolean }>) => {
    setBusy(true);
    setError("");
    const r = await f();
    setBusy(false);
    if (!r.ok && !r.cancelled) setError(r.error ?? "That did not work.");
  };
  const failed = step === "ask" && root.ask?.state === "failed" && root.ask.id === key ? `Not added: ${root.ask.error ?? "the password was not accepted"}.` : "";
  const how = helperHow(root.install);
  return (
    <>
      {step === "helper" && (
        <>
          <p>
            <b>{host} needs Fyr's root helper first.</b> It is a small program that belongs to root and checks your passkey. {how.text}
          </p>
          <Line text={how.command} />
        </>
      )}
      {step === "make" && (
        <>
          <p>
            <b>Step 1 of 2.</b> Make a passkey on this device. The same one works for every host.
          </p>
          <Button variant="primary" loading={busy} onClick={() => void go(makeRootKey)}>
            Make passkey
          </Button>
        </>
      )}
      {adds && (
        <>
          <p>
            <b>Step 2 of 2.</b> Add it on {host} with your password there. When {host} shows a key, it must be this one:
          </p>
          <div class="rootsetup-key mono">{print || "…"}</div>
        </>
      )}
      {step === "asking" && <p role="status">{host} is asking for your password on its screen now.</p>}
      {step === "ask" && (
        <Button variant="primary" loading={busy} disabled={!print} onClick={() => void go(() => sendRootKey(key, hostId, true))}>
          Ask on {host}'s screen
        </Button>
      )}
      {(step === "ask" || step === "terminal") && print && (
        <>
          <p>{step === "ask" ? "Or run" : "Run"} this in a terminal on {host}; SSH works too:</p>
          <Line text={addCommand(print)} />
        </>
      )}
      {step === "done" && (
        <p role="status">
          <b>Done.</b> This device can approve root commands on {host}.
        </p>
      )}
      {(error || failed) && <Callout tone="err">{error || failed}</Callout>}
    </>
  );
}

function Line({ text }: { text: string }) {
  return (
    <div class="rootsetup-cmd">
      <CodeWell>{text}</CodeWell>
      <CopyButton text={text} />
    </div>
  );
}
