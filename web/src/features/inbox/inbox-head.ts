// What the inbox's head says on both fronts: the desktop's rail and the phone's inbox header draw it in their own
// layout (a column of 72 px controls beside the list, a 52 px row over it), from this one reading.

import { useInbox, useView } from "../../app/shell-context.tsx";
import { connLabel, connWords, type Conn } from "../../state/store.ts";
import { needsCount } from "../changes/board.ts";
import { liveTrain, trainMark } from "../changes/train.ts";

export interface InboxHead {
  /** Decision 0031 2.6: this browser's link to Fyr, in the same words on every front */
  conn: Conn;
  connLabel: string;
  connWords: string;
  /** V0.93: the lighthouse is lit while something waits for the owner */
  lit: boolean;
  /** Decision 0049 (Pillar 2.3): the changes that need the owner, Changes' badge */
  changesNeeds: number;
  /** V0.train-home: the merge train that runs now, in words (its spinner shows while there is one) */
  train?: string;
}

export function useInboxHead(): InboxHead {
  const { store } = useView();
  const { inbox } = useInbox();
  const conn = store.connShown;
  const train = liveTrain(store.trains);
  return {
    conn,
    connLabel: connLabel(conn),
    connWords: connWords(conn),
    lit: inbox.moves.length > 0,
    changesNeeds: needsCount(store.threads),
    train: train ? trainMark(train, store.hostList.length > 1) : undefined,
  };
}
