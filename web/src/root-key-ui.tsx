// V0.root-key (decision 0051 3): Settings → Sign-in → Run as root, one group on the desktop and the phone. This device
// makes a passkey for Run as root; the owner adds it at the machine with their password (fyr root key add), comparing
// the fingerprint shown here. Nothing on this page adds a key: the root helper's list is root's. The desktop app's web
// view has no passkey of its own, so it says where to make one instead of offering the button (stated reason: no
// passkey there).
import { ConfirmButton, Group, Row } from "./settings/settings-rows.tsx";
import { Button } from "./ui/index.ts";
import { rootKeysHere, rootKeyWords, type RootState } from "./devices.ts";
import { inDesktopApp, passkeysWork } from "./unlock.ts";

export function RootKeyGroup({
  root,
  host,
  disabled,
  onMake,
  onForget,
}: {
  root: RootState;
  host: string;
  disabled: boolean;
  onMake(): void;
  onForget(id: string): void;
}) {
  const here = rootKeysHere(root, host);
  const canMake = passkeysWork() && !inDesktopApp();
  return (
    <Group
      label="Run as root"
      title="Run as root"
      foot="A passkey on this device can approve a Run as root card, once its key is added on the machine with your password. The password prompt on the machine's own screen keeps working."
      how="The key is checked by fyr-root, a small helper that belongs to root, not by Fyr: each approval covers one script, once, and the helper runs exactly that script. Add the key on the machine with fyr root key add (it asks for your password), after checking the fingerprint it shows is the one here. A key belongs to the address this page was opened by. What it does not stop: a program running as your user can show you one script and have you approve another."
    >
      {!root.helper && (
        <Row
          title="No root helper on this machine"
          desc="Turn on services.fyr.rootHelper, or run scripts/install-linux.sh --root-helper. Until then, Run as root asks for the password on the machine's screen."
        />
      )}
      {here.map((k) => (
        <Row
          key={k.id}
          class="rootkey"
          title={<span class="mono">{k.fingerprint}</span>}
          desc={rootKeyWords(k)}
          end={
            <ConfirmButton
              label="Remove"
              disabled={disabled}
              onConfirm={() => onForget(k.id)}
            />
          }
        />
      ))}
      {here.length === 0 &&
        (canMake ? (
          <Row
            title="This device has no key here"
            desc="Make one, then add it on the machine with fyr root key add."
            end={
              <Button class="btn" disabled={disabled} onClick={onMake}>
                Make a key
              </Button>
            }
          />
        ) : (
          <Row
            title="This device has no key here"
            desc={
              inDesktopApp()
                ? "Make the key on your phone: this window has no passkey of its own."
                : "This browser cannot make a passkey here: open Fyr by its https name."
            }
          />
        ))}
    </Group>
  );
}
