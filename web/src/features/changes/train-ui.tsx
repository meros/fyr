// SPEC 8.4, V0.train-home: the merge trains in the Changes board, above the columns. A train is a group of PRs in merge
// order with where it stands; each member opens its thread. It is not a top line: it needs no press of the owner (a
// member that breaks the train is its thread's work), so it waits in the board, and the rail's Changes button (the
// phone's Changes item, the phone has no rail) carries a mark while one runs. Desktop and phone share this component
// (CLAUDE.md); the phone's rows are 44 px (touch).
import type { Thread } from "../../state/types/thread.ts";
import { boardTrains, memberState, trainState, type TrainInfo } from "./train.ts";

/** The title of the change whose PR is url, from its thread. */
function prTitle(threads: Record<string, Thread>, thread: string, url: string): string {
  const t = threads[thread];
  const c = t?.changes?.find((x) => x.pr?.url === url);
  return c?.title || t?.title || url;
}

export function TrainBlocks({ trains, threads, multiHost, onOpenThread }: { trains: TrainInfo[]; threads: Record<string, Thread>; multiHost: boolean; onOpenThread(id: string): void }) {
  const list = boardTrains(trains);
  if (!list.length) return null;
  return (
    <>
      {list.map((t) => {
        const st = trainState(t);
        const repo = t.repo.split("/").pop() || t.repo;
        return (
          <section key={`${t.host ?? ""}/${t.name}`} class={`bdtrain${st.fail ? " fail" : ""}`} aria-label={`Merge train ${repo}`}>
            <h3>
              {st.busy ? <span class="dbn-spin" aria-hidden="true" /> : <span class={`bdtdot${st.fail ? " fail" : ""}`} aria-hidden="true" />}
              <span class="bdtn">
                Merge train <b>{repo}</b>
                {multiHost && t.host ? <span class="bdhost mono"> {t.host}</span> : null}
              </span>
              <span class="bdtst">{st.text}</span>
            </h3>
            <ol class="bdtm">
              {t.members.map((m) => {
                const ms = memberState(t, m.number);
                return (
                  <li key={m.number}>
                    <button class="bdtrow" onClick={() => m.thread && onOpenThread(m.thread)} title="Open the thread">
                      <span class="bdn">#{m.number}</span>
                      <span class="ell">{prTitle(threads, m.thread, m.pr)}</span>
                      <span class={`bdtms ${ms.tone}`}>{ms.text}</span>
                    </button>
                  </li>
                );
              })}
            </ol>
            {st.busy && <div class="bdtnote">Merges in this order when the gate is green. Its threads do not push to catch up with main.</div>}
          </section>
        );
      })}
    </>
  );
}
