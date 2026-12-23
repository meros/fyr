// V0.root-key, V0.root-any-host (decision 0051 3): Settings → Sign-in → Run as root, one group on the desktop and the
// phone: every host, whether this device can approve root commands there, and what else can. The desktop app's web view
// has no passkey of its own, so it says where to make one instead of offering the setup (stated reason: no passkey
// there).
import { useState } from "preact/hooks";
import { rootKeysHere, type RootState } from "./devices.ts";
import type { HostId } from "../../state/hostid.ts";
import { useHosts } from "./hosts-context.ts";
import { hostRootWords, pageOrigin, removeHostKey, rootWay, useHostRoot, useMyRootKeys } from "./root-host.ts";
import { RootSetup } from "./root-setup-ui.tsx";
import { ConfirmButton, Group, Row } from "../../settings/settings-rows.tsx";
import { Button } from "../../ui/index.ts";
import { inDesktopApp, passkeysWork } from "./unlock.ts";

/** How often the group reads each host again while it is shown. */
const READ_MS = 15_000;

export function RootKeyGroup({ root, host, disabled, onForget }: { root: RootState; host: string; disabled: boolean; onForget(id: string): void }) {
  const mine = useMyRootKeys();
  const { hosts, all } = useHosts();
  const here = rootKeysHere(root, host);
  const works = passkeysWork() && !inDesktopApp();
  return (
    <Group
      label="Run as root"
      title="Run as root"
      foot={
        works
          ? "Set this device up once on each host. Its passkey then approves a Run as root card there, wherever you are."
          : inDesktopApp()
            ? "This window has no passkey of its own: root commands ask for the password on the host's screen. To approve them from elsewhere, open this page on your phone."
            : "This browser cannot use passkeys here: open Fyr by its https name."
      }
      how="Each approval covers one script, once. The host checks your passkey with fyr-root, a small helper that belongs to root, not to Fyr, and runs exactly the script it checked. Only that host's password adds a device, and removing one needs none. A passkey belongs to the address this page was opened by. What it does not stop: the machine that serves this page shows you the script, so a program running as you there could show one script and have you approve another."
    >
      {(all ?? hosts).map((h) => h.id && <HostRow key={h.id} id={h.id} name={h.name} online={h.online} mine={mine} works={works} disabled={disabled} />)}
      {here.map((k) => (
        <Row
          key={k.id}
          class="rootkey"
          title="This device's passkey"
          desc={
            <>
              <span class="mono rootprint">{k.fingerprint}</span>
              {k.synced && " · Synced by this device's account, which then also guards root."}
            </>
          }
          end={<ConfirmButton label="Remove everywhere" disabled={disabled} onConfirm={() => onForget(k.id)} />}
        />
      ))}
    </Group>
  );
}

function HostRow({ id, name, online, mine, works, disabled }: { id: HostId; name: string; online: boolean; mine: string[]; works: boolean; disabled: boolean }) {
  const root = useHostRoot(online ? id : undefined, READ_MS);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");
  const way = rootWay(root, { mine, works, origin: pageOrigin() });
  const others = (root?.keys ?? []).filter((k) => !mine.includes(k.id));
  const remove = async (key: string) => {
    const r = await removeHostKey(id, key);
    setError(r.ok ? "" : (r.error ?? "It was not removed."));
  };
  return (
    <>
      <Row
        class="roothost"
        title={name}
        desc={hostRootWords(way, root, !online)}
        error={error || undefined}
        end={
          online && (way === "setup" || way === "helper") && !open ? (
            <Button class="btn" onClick={() => setOpen(true)}>
              Set up
            </Button>
          ) : undefined
        }
      />
      {open && online && <RootSetup hostId={id} host={name} onClose={() => setOpen(false)} />}
      {others.map((k) => (
        <Row
          key={k.id}
          class="rootkey other"
          title={k.name}
          desc={
            <>
              Can also approve root commands on {name}. <span class="mono rootprint">{k.fingerprint}</span>
            </>
          }
          end={<ConfirmButton label={`Remove from ${name}`} disabled={disabled} onConfirm={() => void remove(k.id)} />}
        />
      ))}
    </>
  );
}
