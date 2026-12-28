// What belongs to the hosts and this device: reloading each host's profiles, the install and push controls, and the
// Settings screen both fronts draw (settingsFor). A hook of the App in app.tsx; it takes and returns plain objects.

import { useMemo, useRef } from "preact/hooks";
import { useLatest } from "./latest.ts";
import {
  setProfiles,
} from "../state/store.ts";
import { type PageRef } from "../settings/settings-nav.ts";
import { Settings, SettingsDraftsContext, type SettingsDevice, type SettingsProps } from "../settings/settings-ui.tsx";
import type { Drafts } from "../settings/settings-types.ts";
import { disablePush, testPush, enablePush, isStandalone, promptInstall } from "../pwa/pwa.ts";
import { PwaControls } from "../pwa/pwa-ui.tsx";
import { HostsContext } from "../features/hosts/host-pick-ui.tsx";
import type { useAppState } from "./app-state.tsx";
import type { useConnection } from "./app-connection.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useProjectActions } from "./app-projects.tsx";
import type { useNavHistory } from "./app-history.tsx";

export function useHostActions(c: Pick<ReturnType<typeof useAppState>, "api" | "setStore" | "fullStore" | "deviceHidden" | "setHidden" | "store" | "byHost" | "theme" | "setTheme" | "skin" | "setSkin" | "pushSt" | "setPushSt" | "canInstall" | "setCanInstall" | "env" | "pushReason" | "now"> & Pick<ReturnType<typeof useConnection>, "pushPrefs" | "setPushPrefs"> & Pick<ReturnType<typeof useThreadActions>, "openThread" | "openSettings"> & Pick<ReturnType<typeof useProjectActions>, "projectActions" | "allHostsCtx"> & Pick<ReturnType<typeof useNavHistory>, "navGo">) {
  const { api, setStore, fullStore, deviceHidden, setHidden, store, byHost, theme, setTheme, skin, setSkin, pushSt, setPushSt, canInstall, setCanInstall, env, pushReason, now, openSettings, pushPrefs, setPushPrefs, openThread, projectActions, allHostsCtx, navGo } = c;
  // Slice 2b: each host's own, into that host's state.
  const reloadProfiles = () => {
    for (const h of fullStore.hostList) {
      const id = h.id;
      if (id && h.online) void api.profiles(id).then((ps) => ps.length && setStore((s) => setProfiles(s, id, ps)));
    }
  };
  // V0.119: the rail's bell opens Settings at This device (the Notifications dialog is gone).
  const onBell = useLatest(() => openSettings({ page: "device" }));
  const onInstall = useLatest(() => void promptInstall().then((ok) => ok && setCanInstall(false)));
  const showInstall = canInstall && !isStandalone();
  const showUnsupported = env.ios && !env.standalone;
  const pwaControls = useMemo(
    () => <PwaControls push={pushSt} pushReason={pushReason} showUnsupported={showUnsupported} canInstall={showInstall} onBell={onBell} onInstall={onInstall} />,
    [pushSt, pushReason, showUnsupported, showInstall, onBell, onInstall],
  );
  /** V0.119: This device, in Settings on the desktop and the phone. */
  const settingsDevice: SettingsDevice = {
    push: pushSt,
    pushReason,
    setPush: async (on) => {
      const r = on ? await enablePush(api) : await disablePush(api);
      setPushSt(r.status);
      return r.error ?? null;
    },
    testPush: async () => {
      const r = await testPush(api);
      return r.ok ? null : (r.error ?? "The test was not sent");
    },
    pushPrefs,
    setPushPrefs,
    theme,
    setTheme,
    skin,
    setSkin,
    hidden: deviceHidden,
    setHidden,
    canInstall: canInstall && !isStandalone(),
    onInstall: () => void promptInstall().then((ok) => ok && setCanInstall(false)),
  };
  const settingsDrafts = useRef<Drafts>({}).current;
  /** The Settings pages, the same on the desktop (a dialog) and the phone (screens). */
  const settingsFor = (at: PageRef | null, go: (r: PageRef | null) => void, phoneHeader?: SettingsProps["header"], replace?: (r: PageRef | null) => void) => (
    <HostsContext.Provider value={allHostsCtx}>
    <SettingsDraftsContext.Provider value={settingsDrafts}>
    <Settings
      api={api}
      front={store.front.name}
      hosts={fullStore.hostList}
      stalls={fullStore.stalls}
      user={store.user}
      at={at}
      go={go}
      replace={replace}
      header={phoneHeader}
      offline={store.connShown === "offline"}
      onChanged={reloadProfiles}
      clockKnown={store.loaded}
      device={settingsDevice}
      projects={fullStore.projects}
      projectGroups={fullStore.projectGroups}
      stacks={fullStore.stacks}
      liveSlots={fullStore.liveSlots}
      groupProvidersByHost={fullStore.groupProvidersByHost}
      profilesByHost={byHost}
      now={now}
      projectActions={{
        update: projectActions.update,
        setFolder: projectActions.setFolder,
        delete: projectActions.delete,
        create: async (name, folder, host, groupId) => (await projectActions.create(name, folder, [], host, groupId)).error,
        order: projectActions.order,
        link: projectActions.link,
        unlink: projectActions.unlink,
        add: async (id, host, folder) => (await projectActions.add(id, host, folder)).error,
        archive: projectActions.archive,
        archiveInfo: projectActions.archiveInfo,
        saveGroup: projectActions.saveGroup,
        deleteGroup: projectActions.deleteGroup,
        setGroupProviders: projectActions.setGroupProviders,
      }}
      onOpenThread={(id) => {
        if (phoneHeader) navGo({ screen: { name: "thread", id }, sheet: null });
        else openThread(id);
      }}
    />
    </SettingsDraftsContext.Provider>
    </HostsContext.Provider>
  );


  return { pwaControls, settingsFor };
}
