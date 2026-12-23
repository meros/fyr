// The phone's bottom sheets (split from phone.tsx). The New thread screen is phone-new.tsx.

import { I } from "./phone-icons.tsx";
import { useCommands, useInbox, useNav, useView } from "./shell-context.tsx";
import { BottomSheet } from "./motion-ui.tsx";
import { layers } from "./back-layer.ts";
import { type ComponentChildren } from "preact";
import { useContext, useRef, useState } from "preact/hooks";
import { BusyCommandsContext, isCommandBusy } from "./commands.ts";
import type { Thread } from "./types/thread.ts";
import { LoadSheetBody, useLoad } from "./load-ui.tsx";
import { loadNews, stripHosts } from "./host-load.ts";
import { currentDecision } from "./decode.ts";
import { GlyphIcon, StateIcon, ThreadIcon, stateClass } from "./icons.tsx";
import { rowDetail, rowState } from "./rows.ts";
import { SNOOZE_CUSTOM_LABEL, snoozeChoices, snoozeCommand, type SnoozeChoice } from "./snooze.ts";
import { rowPrs } from "./offers.ts";
import { actionGroups, actionsFor, runAction, type ActionHandlers, type ThreadAction } from "./actions.ts";
import { rowPrChip } from "./pr.ts";
import { needsCount } from "./board.ts";
import { HandoverForm } from "./handover-ui.tsx";
import { quotaPeers } from "./handover.ts";
import { ProjectIcon } from "./project-ui.tsx";
import { projectName, projectOf } from "./projects.ts";
import { SnoozeCustom } from "./dialogs.tsx";
import type { Nav, Sheet } from "./nav.ts";
import { useSettingsEntry } from "./settings/settings-entry.tsx";
import { PIN_ICON } from "./row-ui.tsx";
import { QuotaList } from "./quota-ui.tsx";
import { profilesOf, threadProvider, type HostInfo, type HostProfiles } from "./hosts.ts";
import { ProjectPicker } from "./project-picker.tsx";
import { liveTrain, trainMark } from "./train.ts";
import { goalMenu, useGoals } from "./app-goals.tsx";
import { goalDoneText } from "./goals.ts";
import { GoalPicker } from "./goal-ui.tsx";
import { LINE_ICONS } from "./lucide.ts";

// ---- sheets ----

function MSheet({ onClose, children, label }: { onClose(): void; children: ComponentChildren; label: string }) {
  return (
    <BottomSheet onClose={onClose} label={label}>
      {children}
    </BottomSheet>
  );
}

/** A sheet row's icon, from the set the projects use: every row of a sheet leads with one, so the words line up under a mark. */
function LineIcon({ name }: { name: string }) {
  return <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" dangerouslySetInnerHTML={{ __html: LINE_ICONS[name] }} />;
}

function Item({ icon, label, sub, right, disabled, onClick }: { icon?: ComponentChildren; label: string; sub?: string; right?: string; disabled?: boolean; onClick?(): void }) {
  return (
    <button class={`m-mi${disabled ? " dis" : ""}`} disabled={disabled} onClick={onClick}>
      <span>{icon}</span>
      <span class="ell">
        {label}
        {sub && <small class="ell">{sub}</small>}
      </span>
      {right && <span class="w">{right}</span>}
    </button>
  );
}

/** The More sheet's Settings row. V0.settings-ia: the one count the desktop's gear shows ("2 need you"), and under the
 *  label the pages that hold it ("Sign-in 1 · Providers 1"), or what Settings holds while nothing waits. */
function MSettingsItem({ onClick }: { onClick(): void }) {
  const e = useSettingsEntry();
  return <Item label="Settings" icon={<LineIcon name="settings" />} sub={e.line} right={e.need || undefined} onClick={onClick} />;
}

/** V0.calm-chrome: the More sheet's way to the load sheet, for the time the header hides its strip (nothing is news):
 *  what a host's load changes, or that it changes nothing. */
function MLoadItem({ hosts, onClick }: { hosts: HostInfo[]; onClick(): void }) {
  const list = stripHosts(useLoad(), hosts);
  const several = list.length > 1;
  const news = list.flatMap((h) => (!h.load ? [`${h.name} offline`] : ((n) => (n ? [several ? `${h.name} ${n}` : n] : []))(loadNews(h.load))));
  return <Item label="Host load" icon={<LineIcon name="cpu" />} sub={news.length ? news.join(" · ") : "Nothing slows new jobs"} onClick={onClick} />;
}

/** V0.166, V0.host-tabs: the host load sheet: what the desktop rail's tooltips say, as text, and the host's provider quotas. */
function MLoadSheet({ hosts, profiles, onClose }: { hosts: HostInfo[]; profiles: HostProfiles; onClose(): void }) {
  const list = stripHosts(useLoad(), hosts);
  return (
    <MSheet onClose={onClose} label="Host load">
      <div class="m-shh">Host load</div>
      <LoadSheetBody hosts={list} renderQuotas={(host) => <QuotaList profiles={profiles} host={host} />} onClose={onClose} />
    </MSheet>
  );
}

export function MSheets(p: { sheet: Sheet; t: Thread | undefined }) {
  const { store, profiles } = useView();
  const nav = useNav();
  const { commands, actions, projectActions } = useCommands();
  const { list } = useInbox();
  const busyKeys = useContext(BusyCommandsContext);
  const handoverNavRef = useRef<string | null>(null);
  const close = nav.back;
  const { sheet, t } = p;
  const ids = sheet.ids ?? [];
  const goals = useGoals();
  // Wait for history.go(-1) / back-layer popstate to settle before running follow-up actions,
  // avoiding a zero-delay timer race with asynchronous popstate delivery.
  const after = (fn: () => void) => () => {
    close();
    const ls = layers();
    if (ls) ls.settled(fn);
    else fn();
  };
  // Sheet → screen navigations pop the sheet entry first, drop any leaving sheet ghost, then
  // push the target screen via nav.go so it gets the same forward view transition as other screens
  // and Back returns to the underlying screen rather than reopening the sheet.
  const goScreen = (n: Nav) =>
    after(() => {
      document.querySelectorAll(".m-scrim[data-ghost]").forEach((g) => g.remove());
      nav.go(n);
    });
  if (sheet.kind === "snooze") {
    return <SnoozeSheet ids={ids} title={ids.length === 1 ? store.threads[ids[0]]?.title : undefined} onClose={close} threads={ids.flatMap((id) => store.threads[id] ?? [])} onPick={(pick) => after(() => {
      actions.snooze(snoozeCommand(pick, ids));
      list.setSelecting(false);
      list.setPicked(new Set());
    })()} />;
  }
  if (sheet.kind === "load") return <MLoadSheet hosts={store.hostList} profiles={profiles} onClose={close} />;
  if (sheet.kind === "menu") {
    // V0.119, Decision 0049 (Pillar 2.3): Theme and Show tool details live exclusively in Settings → This device;
    // Project filtering lives exclusively in ScopeFilterBar's ProjectFilter (with inline search at 9+ projects).
    return (
      <MSheet onClose={close} label="More">
        <Item label="Select threads" icon={<i class="m-ck" />} onClick={after(() => list.setSelecting(true))} />
        <Item label="Status" icon={<LineIcon name="house" />} sub="What needs you, what runs, what happened" onClick={goScreen({ screen: { name: "status" }, sheet: null })} />
        <Item label="Changes" icon={<LineIcon name="layout-dashboard" />} sub={((t) => (t ? trainMark(t, store.hostList.length > 1) : "Every change across threads, by stage"))(liveTrain(store.trains))} right={((n) => (n ? `${n} need you` : undefined))(needsCount(store.threads))} onClick={goScreen({ screen: { name: "changes" }, sheet: null })} />
        <MLoadItem hosts={store.hostList} onClick={() => nav.replace({ ...nav.at, sheet: { kind: "load" } })} />
        <MSettingsItem onClick={goScreen({ screen: { name: "settings" }, sheet: null })} />
      </MSheet>
    );
  }
  if (sheet.kind === "project") {
    // SPEC 0.5 V0.30: the one picker: file, unfile, or New project from this thread.
    return (
      <MSheet onClose={close} label="Project">
        <div class="m-shh">{ids.length > 1 ? `Project for ${ids.length} threads` : "Project"}</div>
        {ids.length === 1 && store.threads[ids[0]]?.title && <div class="dsub ell">{store.threads[ids[0]].title}</div>}
        <div class="m-pform">
          <ProjectPicker
            projects={store.projects}
            threads={ids.map((id) => store.threads[id]).filter(Boolean)}
            onPick={async (pr) => {
              const e = await projectActions.move(ids, pr?.id ?? null);
              if (!e) close();
            }}
            onCreate={async (name, folder, groupId) => {
              const r = await projectActions.create(name, folder, ids, undefined, groupId);
              if (!r.error) close();
              return r.error;
            }}
            onEdit={(pr) => pr.id && goScreen({ screen: { name: "settings", page: "projects", sub: pr.id }, sheet: null })()}
          />
        </div>
      </MSheet>
    );
  }
  if (sheet.kind === "actions" && ids.length > 1) {
    // V0.dialogs-review (31): what the desktop's selection bar offers, for the phone's selection: settle, snooze,
    // file in a project, archive (last, apart, as in a thread's own sheet). Snooze and Project open their sheets
    // over this one, with the picked threads.
    const done = () => (list.setSelecting(false), list.setPicked(new Set()));
    return (
      <MSheet onClose={close} label="Selected threads">
        <div class="m-shh">{ids.length} selected</div>
        <Item label={`Settle ${ids.length}`} icon={<StateIcon state="settled" size={16} />} onClick={after(() => (actions.settle(ids, true), done()))} />
        <Item label="Snooze…" icon={<StateIcon state="snoozed" size={16} />} onClick={() => nav.replace({ ...nav.at, sheet: { kind: "snooze", ids } })} />
        <Item label="Project…" icon={<LineIcon name="folder" />} onClick={() => nav.replace({ ...nav.at, sheet: { kind: "project", ids } })} />
        <div class="m-mig rule" role="group">
          <Item label={`Archive ${ids.length}`} icon={I.close} onClick={after(() => (actions.archive(ids), done()))} />
        </div>
      </MSheet>
    );
  }
  // V0.goals-client: a goal's row, held: what the desktop's right-click on it offers.
  const g = !t && sheet.kind === "actions" ? goals.goals.find((x) => x.id === ids[0]) : undefined;
  if (g) {
    const [first, last] = [goalMenu(g, "row").filter((a) => a.id !== "delete"), goalMenu(g, "row").filter((a) => a.id === "delete")];
    return (
      <MSheet onClose={close} label={g.title}>
        <div class="m-shh ell">{g.title}</div>
        <div class="dsub ell">{[goalDoneText(g), g.threads.length === 1 ? "1 thread" : `${g.threads.length} threads`].join(" · ")}</div>
        {[first, last].map((list, k) => (
          <div key={list[0].id} class={`m-mig${k ? " rule" : ""}`} role="group">
            {list.map((a) => (
              <Item key={a.id} label={a.label} sub={a.hint} icon={a.id === "open" ? I.right : a.id === "delete" ? I.close : <StateIcon state="settled" size={16} />} onClick={a.id === "open" ? goScreen({ screen: { name: "goal", id: g.id }, sheet: null }) : after(() => goals.act(a.id, g))} />
            ))}
          </div>
        ))}
      </MSheet>
    );
  }
  if (!t) return null;
  if (sheet.kind === "goal") {
    return (
      <MSheet onClose={close} label="Goal">
        <div class="m-shh">{((x) => (x && !x.finishedAt ? "Add threads" : "Make it a goal"))(goals.of.get(t.id))}</div>
        <GoalPicker lead={t} threads={store.threads} onDone={(goal) => (goal ? goScreen({ screen: { name: "goal", id: goal }, sheet: null })() : close())} />
      </MSheet>
    );
  }
  if (sheet.kind === "actions" || sheet.kind === "thread-menu") {
    const peek = sheet.kind === "actions";
    const d = currentDecision(t);
    // V0.one-action-list: the same actions as the desktop's row menu (peek) and its header ⋯ menu (thread sheet),
    // run by the same dispatch. A sheet opens over this one (replace); a command closes the sheet first.
    const handlers: ActionHandlers = {
      command: (command, id, args) => void commands.run(command, [id], args),
      sheet: (kind, id) => nav.replace({ ...nav.at, sheet: { kind, ids: [id] } }),
      navigate: (id) => goScreen({ screen: { name: "thread", id }, sheet: null })(),
      copy: (text) =>
        void navigator.clipboard?.writeText(text).then(
          () => commands.notify("Copied"),
          () => commands.showError("Could not copy"),
        ),
      select: (id) => (list.setSelecting(true), list.setPicked(new Set([id]))),
      own: { settle: (id) => actions.settle([id]), settleWhenDone: actions.settleWhenDone, archive: (id) => actions.archive([id]), markUnseen: actions.markUnseen, regenTitle: (id) => void commands.regenerateTitle(id),
        openGoal: (id) => goals.open(goals.of.get(id)?.id ?? ""),
        leaveGoal: (id) => {
          const at = goals.of.get(id);
          if (at) void goals.leave(at, id);
        },
      },
    };
    const pick = (a: ThreadAction) => (a.kind === "sheet" || a.kind === "navigate" ? () => runAction(a, t.id, handlers) : after(() => runAction(a, t.id, handlers, location.origin)));
    // The phone's own look of an entry: an icon, and at the right what a swipe or tap does (touch only) or the project.
    // No key hints: the phone has no keyboard.
    const look = (a: ThreadAction): { icon?: ComponentChildren; right?: string } => {
      switch (a.id) {
        case "open":
          return { icon: I.right, right: "tap" };
        case "settle":
          return { icon: <StateIcon state="settled" size={16} />, right: peek ? "swipe →" : undefined };
        case "unsettle":
        case "settleWhenDone":
          return { icon: <StateIcon state="settled" size={16} /> };
        case "snooze":
          return { icon: <StateIcon state="snoozed" size={16} />, right: peek ? "← swipe" : undefined };
        case "hold":
          return { icon: <GlyphIcon glyph="hold" state="waiting" size={16} /> };
        case "resume":
          return { icon: <StateIcon state="working" size={16} /> };
        case "unsnooze":
          return { icon: <StateIcon state="snoozed" size={16} /> };
        case "pin":
        case "unpin":
          return { icon: PIN_ICON };
        case "markSeen":
          return { icon: <StateIcon state="seen" size={16} /> };
        case "markUnseen":
          return { icon: <StateIcon state="done" size={16} /> };
        case "project":
          return { icon: <ProjectIcon project={projectOf(t, store.projects)} name={projectName(t, store.projects)} size={18} />, right: projectName(t, store.projects) };
        case "archive":
        case "unarchive":
          return { icon: I.close };
        case "details":
          return { icon: I.right };
        case "select":
          return { icon: <i class="m-ck" /> };
        default:
          return {};
      }
    };
    return (
      <MSheet onClose={close} label={t.title}>
        {peek && (
          <div class="m-pk">
            <div class="m-pkh">
              <ThreadIcon t={t} />
              <div class="m-pkt">{t.title}</div>
            </div>
            <div class="m-pkm ell">
              {(() => {
                const chip = rowPrChip(rowPrs(t));
                return [t.project, t.branch, chip?.text ?? null].filter(Boolean).join(" · ");
              })()}
            </div>
            {t.summary && (
              <div class="m-pkb prose">
                {threadProvider(t, profiles).name}: {t.summary}
              </div>
            )}
            {d && (
              <div class="m-pkq">
                <b class={stateClass(t.attention.state)}>{rowState(t)}</b>
                {rowDetail(t) ? ` · ${rowDetail(t)}` : ""}
              </div>
            )}
            <div class="m-pkn">Peek does not mark the thread seen.</div>
          </div>
        )}
        {!peek && <div class="m-shh ell">{t.title}</div>}
        {/* V0.dialogs-review: the one order and the groups of the action list (actions.ts), a rule between groups,
            as the desktop's two menus draw a line; Archive is last. */}
        {actionGroups(
          actionsFor("phone", t, peek ? "row" : "thread", goals.of.get(t.id)).map((item) =>
            item.id === "markUnseen" && isCommandBusy(busyKeys, "thread.markUnseen", t.id) ? { ...item, disabled: "Marking unseen…" } : item,
          ),
        ).map((g, k) => (
          <div key={g[0].group} class={`m-mig${k ? " rule" : ""}`} role="group">
            {g.map((a) => {
              const l = look(a);
              // A row that is off names no swipe: the swipe does nothing then either.
              return <Item key={a.id} label={a.label} icon={l.icon} sub={a.disabled ?? a.hint} disabled={!!a.disabled} right={a.disabled ? undefined : l.right} onClick={pick(a)} />;
            })}
          </div>
        ))}
      </MSheet>
    );
  }
  if (sheet.kind === "handover" && t) {
    return (
      <MSheet onClose={close} label="Hand over">
        <div class="m-shh">Hand over</div>
        <HandoverForm
          t={t}
          profiles={profilesOf(t, profiles)}
          projects={store.projects}
          onClose={() => {
            const next = handoverNavRef.current;
            handoverNavRef.current = null;
            if (next) goScreen({ screen: { name: "thread", id: next }, sheet: null })();
            else close();
          }}
          onConfirm={(pr, m, e) => commands.handover(t.id, pr, m, e)}
          also={quotaPeers(t, store.threads)}
          all={!!sheet.all}
          onConfirmMany={(pr, moves) => commands.handoverMany(pr, moves)}
          onConfirmHost={async (args) => {
            handoverNavRef.current = null;
            const r = await commands.handoverHost(t.id, args);
            if (r.error) return r.error;
            if (r.threadId) handoverNavRef.current = r.threadId;
            return null;
          }}
        />
      </MSheet>
    );
  }
  return null;
}

function SnoozeSheet({ ids, title, threads, onClose, onPick }: { ids: string[]; title?: string; threads: Thread[]; onClose(): void; onPick(c: Pick<SnoozeChoice, "until" | "done" | "ids">): void }) {
  const presets = snoozeChoices(new Date(), threads);
  const [custom, setCustom] = useState(false);
  return (
    <MSheet onClose={onClose} label="Snooze">
      {/* the dialog's own title, and the one thread's under it, as on the desktop (a long title is not the heading) */}
      <div class="m-shh">{ids.length > 1 ? `Snooze ${ids.length} threads` : "Snooze"}</div>
      {ids.length === 1 && title && <div class="dsub ell">{title}</div>}
      {/* no icon per row: seven moons said nothing, and the desktop's rows have none (its keys are the keyboard's) */}
      {presets.map((s) => (
        <Item key={s.label} label={s.label} sub={s.off} disabled={!!s.off} right={s.off ? undefined : s.when} onClick={() => onPick(s)} />
      ))}
      {/* V0.dialogs-review (15): the same last choice and the same field as the desktop's snooze dialog (dialogs.tsx).
          No Cancel row: a list sheet closes by its scrim, a drag down or Back, as the Project and Filter sheets do. */}
      {custom ? <SnoozeCustom onPick={onPick} onFold={() => setCustom(false)} /> : <Item label={SNOOZE_CUSTOM_LABEL} onClick={() => setCustom(true)} />}
    </MSheet>
  );
}
