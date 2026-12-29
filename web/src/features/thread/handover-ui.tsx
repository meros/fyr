// Decision 0039, V0.trans-host-handover: the banner that links a thread moved to another host with its counterpart. The
// sheet that starts the move is runs-on-ui.tsx (V0.runs-on-sheet).
import type { Thread } from "../../state/types/thread.ts";
import { Button, NoticeBar } from "../../ui/index.ts";
import { useHosts } from "../hosts/host-pick-ui.tsx";
import { useDirectory } from "../projects/project-ui.tsx";
import { ref } from "../../api/hostfeed.ts";
import { useFront } from "../../app/front.ts";

/** Decision 0039, V0.trans-host-handover: quiet banner on a handed-over thread linking to its counterpart on the other host, built on ui/NoticeBar. Shared by desktop and phone. */
export function HandoverLinkBar({ t }: { t: Thread }) {
  const { phone } = useFront();
  const dir = useDirectory();
  const { hosts } = useHosts();
  const to = t.handedOverTo;
  const from = t.handedOverFrom;
  if (!to && !from) return null;
  const hostName = (id: string, fallback?: string) => hosts.find((h) => h.id === id)?.name || fallback || id;
  if (to) {
    const targetRef = ref(to.hostId, to.threadId);
    const name = hostName(to.hostId, to.hostName);
    return (
      <NoticeBar
        tone="neutral"
        role="note"
        class={`hobar${phone ? " m-hobar" : ""}`}
        textClass="ell"
        summary={
          <>
            Handed over to <b class="mono">{name}</b>
          </>
        }
        actions={
          <Button size="sm" class="btn sm" onClick={() => dir.openThread(targetRef)}>
            Open thread →
          </Button>
        }
      />
    );
  }
  const sourceRef = ref(from!.hostId, from!.threadId);
  const name = hostName(from!.hostId, from!.hostName);
  return (
    <NoticeBar
      tone="neutral"
      role="note"
      class={`hobar from${phone ? " m-hobar" : ""}`}
      textClass="ell"
      summary={
        <>
          Handed over from <b class="mono">{name}</b>
        </>
      }
      actions={
        <Button size="sm" class="btn sm" onClick={() => dir.openThread(sourceRef)}>
          View source
        </Button>
      }
    />
  );
}
