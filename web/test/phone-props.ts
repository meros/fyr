// A phone front to render in test/dom.ts: the shell's slices (shell-context.tsx) and PhoneApp's slots built from a real store (threads through the decoder, the
// sections the store computes) with callbacks that record what they were called with. A test names only what it
// reads; every other callback answers with a resolved promise. One place, so a change of how the fronts get their
// slices (the front they are drawn on, FrontContext, the contexts they read) is a change here.
import { h, type ComponentChild } from "preact";
import { ApiContext } from "../src/api/api-context.ts";
import { FrontContext, PHONE as PHONE_FRONT } from "../src/app/front.ts";
import type { Api } from "../src/api/contract.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";
import type { Nav } from "../src/app/nav.ts";
import { PhoneApp, type PhoneSlots } from "../src/phone/phone.tsx";
import { ShellProvider, type ShellSlices } from "../src/app/shell-context.tsx";

/** What the phone reads: the shell's slices and the slots App fills for it. */
export type PhoneProps = ShellSlices & PhoneSlots;
import { applySnapshot, initialStore, viewOf } from "../src/state/store.ts";
import { sections } from "../src/features/inbox/inbox-order.ts";
import type { AttentionState, Section, ThreadDTO } from "../src/state/types/thread.ts";
import type { Project } from "../src/state/types/project.ts";
import { snapshot } from "./helpers.ts";

/** Every call a stub took, by its path ("actions.archive", "nav.go"). */
export type Calls = { path: string; args: unknown[] }[];

/** An object whose missing members are functions that record their call and resolve to null. */
export function recorder<T extends object>(base: Partial<T>, path: string, calls: Calls): T {
  return new Proxy(base as T, {
    get(t, k) {
      if (k in t) return (t as Record<PropertyKey, unknown>)[k];
      if (typeof k !== "string" || k === "then") return undefined;
      return (...args: unknown[]) => {
        calls.push({ path: `${path}.${k}`, args });
        return Promise.resolve(null);
      };
    },
  });
}

/** A fake Api: every call is recorded and resolves to `{ ok: false }` unless `base` has it. */
export function fakeApi(calls: Calls, base: Partial<Api> = {}): Api {
  return new Proxy(base as Api, {
    get(t, k) {
      if (k in t) return (t as unknown as Record<PropertyKey, unknown>)[k];
      if (typeof k !== "string" || k === "then") return undefined;
      return (...args: unknown[]) => {
        calls.push({ path: `api.${k}`, args });
        return Promise.resolve({ ok: false });
      };
    },
  });
}

export type PhoneFixture = {
  threads?: ThreadDTO[];
  projects?: Project[];
  hosts?: HostInfo[];
  at?: Nav;
  /** what PhoneProps gets beside the store (allHosts, allProjects, open, commands, settings…); shallow-merged */
  over?: Partial<Omit<PhoneProps, "commands" | "open" | "list">> & { commands?: Partial<PhoneProps["commands"]>; open?: Partial<PhoneProps["open"]>; list?: Partial<PhoneProps["list"]> };
  api?: Partial<Api>;
};

/** PhoneApp's props for `o`, and the calls its callbacks took (into `calls` when given, so a test can draw the front
 *  again with other props and read one list). The stubs are proxies: spreading one (`{ ...p.open }`) drops them, so a
 *  test that changes a prop builds the props again. */
export function phoneProps(o: PhoneFixture = {}, calls: Calls = []): { p: PhoneProps; calls: Calls } {
  const now = Date.parse("2026-11-14T09:00:00Z");
  const store = viewOf(applySnapshot(initialStore(), snapshot({ threads: o.threads ?? [], projects: o.projects, hosts: o.hosts }), now));
  const sec = sections(store.threads);
  const at = o.at ?? { screen: { name: "inbox" }, sheet: null };
  const screenId = at.screen.name === "thread" ? at.screen.id : undefined;
  const { commands, open, list, ...rest } = o.over ?? {};
  const p = {
    nav: recorder({ at }, "nav", calls),
    store,
    profiles: {},
    inbox: { sec, threads: sec, moves: sec.needs, rows: sec, guest: null, search: recorder({ query: "", list: [], quietHits: 0 }, "search", calls), openProject: () => undefined },
    now,
    commands: recorder({ toast: null, undo: null, busyKeys: new Set<string>(), canUndo: () => false, ...commands }, "commands", calls),
    open: recorder({ thread: screenId ? store.threads[screenId] : undefined, events: [], card: null, arrival: null, fromRound: () => false, ...open }, "open", calls),
    list: recorder({ sectionOpen: {}, expanded: {}, picked: new Set<string>(), selecting: false, ...list }, "list", calls),
    round: { view: {} as PhoneProps["round"]["view"], start: () => undefined },
    device: recorder({ push: "off", pushReason: null, ios: false, standalone: true, canInstall: false }, "device", calls),
    allProjects: store.projects,
    filters: recorder({ hosts: [], projects: [], sel: { hostsOff: [], project: null }, empty: null }, "filters", calls),
    projectActions: recorder({}, "projectActions", calls),
    actions: recorder({}, "actions", calls),
    ...rest,
  } as PhoneProps;
  return { p, calls };
}

/** PhoneApp for `p`, under the Api, the phone front (FrontContext) and the slices (ShellProvider) the app provides at its root. */
export function phoneApp(p: PhoneProps, api: Api): ComponentChild {
  const { settings, overlay, status } = p;
  return h(FrontContext.Provider, { value: PHONE_FRONT }, h(ApiContext.Provider, { value: api }, h(ShellProvider, { value: p }, h(PhoneApp, { settings, overlay, status }))));
}

/** The phone for mount(): 390 px wide, touch, no hover, and the tree under the phone front. */
export const PHONE = { width: 390, height: 844, touch: true, front: "phone" } as const;

/** A thread's record as the host sends it (helpers.ts `thread` before the decoder), for `threads`. */
export function threadDTO(id: string, state: AttentionState, section: Section, extra: Partial<ThreadDTO> = {}): ThreadDTO {
  return { id, title: id, cwd: "/x", project: "p", profile: "claude", model: "m", createdAt: "2026-11-14T08:00:00Z", updatedAt: "2026-11-14T08:00:00Z", running: false, attention: { state, section, reason: "" }, ...extra };
}
