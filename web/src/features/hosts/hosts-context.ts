// Host, profile and usual-provider contexts shared by host-mark-ui.tsx, host-pick-ui.tsx and screens.
import { createContext } from "preact";
import { useContext } from "preact/hooks";
import type { HostInfo, HostProfiles } from "./hosts.ts";

/** The front's hosts, its own among them (decision 0031 2.6: nothing here says which one is the front's). */
export const HostsContext = createContext<{ hosts: HostInfo[]; now: number; /** V0.settings-ia: every host, the ones this device hides too (Settings lists them, and so does its count) */ all?: HostInfo[]; /** no connection to Fyr: nothing can be pressed, so the Settings count is none */ offline?: boolean }>({ hosts: [], now: 0 });
export const useHosts = () => useContext(HostsContext);

/** Each host's providers by install id (slice 2b: no merged list): a thread's provider is its own host's (V0.206). */
export const ProfilesContext = createContext<HostProfiles>({});
/** V0.rows-quiet: the provider each project's threads usually run on (usual.ts usualProviders), by project key. Its
 *  value keeps its identity while the names stay the same, so a thread's update re-renders no other row. */
export const UsualContext = createContext<Record<string, string>>({});
