// The app shell: App runs the shell's hooks (useShell, app-shell.tsx), provides the contexts every screen reads
// (AppProviders) and the slices both fronts share (ShellProvider, shell-context.tsx), and draws the phone (PhoneApp) or
// the desktop (DesktopApp) under the front it picked (FrontContext: PHONE or DESKTOP), which every component reads with
// useFront().

import { render } from "preact";
import { useShell, shellSlices, type Shell } from "./app-shell.tsx";
import { AppProviders, useProviders } from "./app-providers.tsx";
import { overlayModal } from "./app-modals.tsx";
import { ShellProvider } from "./shell-context.tsx";
import { DesktopApp } from "./desktop.tsx";
import { PhoneApp } from "../phone/phone.tsx";
import { createApi, MOCK_OK_HOLD } from "../api/index.ts";
import { ApiContext } from "../api/api-context.ts";
import { bannerDeploy } from "../state/store.ts";
import { useWholeThread } from "./cold.ts";
import { PreviewViewer } from "../features/thread/preview-ui.tsx";
import { CompareViewer } from "../features/thread/compare-ui.tsx";
import { FileViewer } from "../features/thread/file-view-ui.tsx";
import { LockAsk } from "../features/hosts/lock-mark-ui.tsx";
import { SystemBanner } from "../features/hosts/system-banner-ui.tsx";
import type { HostId } from "../state/hostid.ts";
import { installPress } from "../ui/motion-ui.tsx";
import { installTooltips } from "../ui/tooltip-ui.ts";
import { Boundary } from "./boundary.tsx";
import { installAway } from "./away.ts";
import { mergesEndWell } from "../features/changes/merged-elsewhere.ts";
import { DESKTOP, FrontContext, PHONE } from "./front.ts";

const hostApi = mergesEndWell(await createApi()); // #42: the mock Api is a chunk loaded only in mock mode

function App() {
  const s = useShell();
  const { api, phone, modalStack } = s;
  // V0.cold-threads-client: the thread the owner opened, read whole when its host sent it cold (its row only).
  const opened = useWholeThread(api, s.viewThread);
  const providers = useProviders(s);
  const banner = <AppBanner s={s} />;
  return (
    <FrontContext.Provider value={phone ? PHONE : DESKTOP}>
      <AppProviders {...providers}>
        <ShellProvider value={shellSlices(s, opened)}>
          {phone ? (
            <Boundary name="Fyr">
              <PreviewViewer />
              <CompareViewer />
              <FileViewer />
              <PhoneApp
                settings={(at, header) => s.settingsFor(at, s.phoneSettingsGo, header, s.phoneSettingsReplace)}
                status={banner}
                overlay={<>{modalStack.modals.map((m, idx) => overlayModal(s, m, idx === modalStack.modals.length - 1))}</>}
              />
            </Boundary>
          ) : (
            <DesktopApp s={s} banner={banner} />
          )}
          {/* V0.unlock-every-screen: the one ask of both fronts, on every screen */}
          <LockAsk on={s.store.readOnly} lock={s.store.lock} skew={s.store.clockOffset} route={whereOf(s)} dialogs={modalStack.modals.map((m) => m.id)} phone={phone} />
        </ShellProvider>
      </AppProviders>
    </FrontContext.Provider>
  );
}

/** The screen the owner is on, without its tab: what leaving it means for an ask that waits (LockAsk). */
function whereOf(s: Shell): string {
  const at = s.phone ? s.nav.screen : s.route;
  return `${"name" in at ? at.name : at.kind}:${"id" in at ? at.id : ""}`;
}

/** The system banner both fronts draw: a stalled host, a new build, a freeze. */
function AppBanner({ s }: { s: Shell }) {
  const { api, store, now } = s;
  /** V0.freeze-all: the banner's Unfreeze, the owner's press. */
  const thawHost = async (id: HostId): Promise<string | null> => {
    const r = await api.command(id, "host.freezeAll", undefined, { on: false });
    return r.ok ? null : (r.error ?? "That did not work");
  };
  /** V0.sleep-hold: the banner's Go on, the owner's press. */
  const wakeGoOn = async (id: HostId): Promise<string | null> => {
    const r = await api.command(id, "host.wakeGoOn", undefined, {});
    return r.ok ? null : (r.error ?? "That did not work");
  };
  return <SystemBanner hosts={store.hostList} stalls={store.stalls} deploy={bannerDeploy(store)} threads={store.threads} conn={store.conn} now={now} onThaw={thawHost} onWakeGoOn={wakeGoOn} onRestartNow={() => void s.restartNow()} holdOk={MOCK_OK_HOLD} />;
}

installPress();
installTooltips();
installAway();
render(
  <ApiContext.Provider value={hostApi}>
    <App />
  </ApiContext.Provider>,
  document.getElementById("app")!,
);
