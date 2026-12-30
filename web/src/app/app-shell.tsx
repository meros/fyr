// The app shell's hooks in one place: useShell() calls the app-*.tsx hooks in order, each with everything the hooks
// before it returned (each declares the part it reads as its parameter's type), and returns it all as one Shell.
// shellSlices() cuts from it what both fronts read through shell-context.tsx.

import { useAppState } from "./app-state.tsx";
import { useNavHistory } from "./app-history.tsx";
import { useConnection } from "./app-connection.tsx";
import { useRoundActions, useRoundState } from "./app-round.tsx";
import { useMergeReads } from "./app-merge-reads.tsx";
import { useAnswers, useDecisionCards } from "./app-cards.tsx";
import { useThreadActions } from "./app-actions.tsx";
import { useGoalActions } from "./app-goals.tsx";
import { useContextMenu } from "./app-menu.tsx";
import { useThreadList } from "./app-list.tsx";
import { useProjectActions } from "./app-projects.tsx";
import { useKeyboard } from "./app-keyboard.tsx";
import { useHostActions } from "./app-hosts.tsx";
import { usePhoneNav } from "./app-nav.tsx";
import type { Thread } from "../state/types/thread.ts";
import { setAtEnd } from "../state/seen.ts";
import { markListFilter } from "../features/inbox/still-list-ui.ts";
import { isStandalone, promptInstall } from "../pwa/pwa.ts";
import type { ShellSlices } from "./shell-context.tsx";

/** Every hook of the shell, in the order they must run. No two hooks return the same name, so each step only adds. */
export function useShell() {
  const state = useAppState();
  const history = { ...state, ...useNavHistory(state) };
  const roundState = { ...history, ...useRoundState(history) };
  useMergeReads(roundState);
  const connection = { ...roundState, ...useConnection(roundState) };
  const cards = { ...connection, ...useDecisionCards(connection) };
  const actions = { ...cards, ...useThreadActions(cards) };
  const goals = { ...actions, ...useGoalActions(actions) };
  const answers = { ...goals, ...useAnswers(goals) };
  const round = { ...answers, ...useRoundActions(answers) };
  const menu = { ...round, ...useContextMenu(round) };
  const list = { ...menu, ...useThreadList(menu) };
  const projects = { ...list, ...useProjectActions(list) };
  useKeyboard(projects);
  const hosts = { ...projects, ...useHostActions(projects) };
  return { ...hosts, ...usePhoneNav(hosts) };
}

export type Shell = ReturnType<typeof useShell>;

/** What both fronts read from the shell (shell-context.tsx). `opened` is the open thread read whole (cold.ts). */
export function shellSlices(s: Shell, opened: Thread | undefined): ShellSlices {
  const openId = s.openThreadId;
  return {
    store: s.store,
    profiles: s.byHost,
    now: s.now,
    allProjects: s.fullStore.projects,
    allHosts: s.fullStore.hostList,
    shownHere: { hidden: s.deviceHidden, set: s.setHidden },
    filters: s.filterView,
    device: {
      push: s.pushSt,
      pushReason: s.pushReason,
      ios: s.env.ios,
      standalone: s.env.standalone,
      canInstall: s.canInstall && !isStandalone(),
      onInstall: () => void promptInstall().then((ok) => ok && s.setCanInstall(false)),
    },
    onRetry: s.api.reconnect ? () => s.api.reconnect!() : undefined,
    nav: { at: s.nav, go: s.navGo, replace: s.navReplace, back: s.navBack },
    commands: s.cmds,
    actions: s.phoneActions,
    projectActions: s.projectActions,
    restartNow: () => void s.restartNow(),
    inbox: {
      sec: s.sec,
      threads: s.secThreads,
      moves: s.moves,
      rows: s.rows,
      guest: s.guest,
      search: { query: s.query, setQuery: s.setQuery, list: s.searchList, quietHits: s.quietHits },
      openProject: s.openProjectScreen,
    },
    list: {
      sectionOpen: s.sectionOpen,
      toggleSection: s.toggleSection,
      nameSection: s.nameSection,
      expanded: s.expanded,
      onExpand: (k) => (markListFilter(), s.setExpanded((x) => ({ ...x, [k]: true }))),
      unfolded: s.unfolded,
      onFold: s.toggleFold,
      picked: s.picked,
      setPicked: s.setPicked,
      selecting: s.selecting,
      setSelecting: s.setSelecting,
    },
    round: { view: s.roundView, start: s.openRound },
    open: {
      thread: opened,
      gated: s.gatedThread,
      events: s.nav.screen.name === "thread" ? s.store.events[s.nav.screen.id] : undefined,
      onEarlier: openId && s.earlier[openId] ? () => s.loadEarlier(openId) : undefined,
      onAtEnd: (b) => s.setTracker((tr) => setAtEnd(tr, b)),
      card: s.card,
      onCard: s.onCard,
      submitAsk: (d) => s.thenRound(() => s.answers.submit(d)),
      cancelAsk: (d) => s.thenRound(() => s.answers.cancel(d)),
      allow: (d, ok, change) => s.thenRound(() => s.answers.allow(d, ok, change)),
      fromRound: () => s.roundFromRef.current === openId,
      arrival: s.arrivedHere,
      setArrival: s.setArrival,
    },
  };
}
