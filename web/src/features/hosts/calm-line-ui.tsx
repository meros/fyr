// V0.calm-line-view: the line of work that waits for a calm computer, in the host's load card (the desktop rail's card
// and the phone's load sheet share it). Only the owner's press acts; a new poll changes words and order in place.
import { useEffect, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { Button, cx } from "../../ui/index.ts";
import { calmText, calmWhy, type CalmEntry } from "./calm-line.ts";
import type { HostLoad } from "./host-load.ts";
import { useUnd } from "./undeclared-ctx.tsx";

function CalmActions({ h, e, refresh }: { h: HostLoad; e: CalmEntry; refresh(): void }) {
  const api = useApi();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    if (!confirm) return;
    const t = setTimeout(() => setConfirm(false), 4000);
    return () => clearTimeout(t);
  }, [confirm]);
  const act = async (action: "first" | "end" | "drop") => {
    if (!h.hostId) {
      setErr("This host reports no install id, so its line cannot be changed from here");
      return;
    }
    setBusy(true);
    setErr(null);
    const r = await api.command(h.hostId, "host.calmLine", undefined, { thread: e.thread, action });
    setBusy(false);
    setConfirm(false);
    if (!r.ok) setErr(r.error ?? "The line did not change");
    refresh();
  };
  return (
    <span class="hq-acts">
      {e.state === "waiting" ? (
        <>
          <Button size="sm" class="btn sm" disabled={busy || (e.place === 1 && !!e.first)} title="Move it first in this line. It still waits until the computer is calm." onClick={() => void act("first")}>
            Move first
          </Button>
          <Button variant={confirm ? "danger" : "default"} size="sm" class={cx("btn sm", confirm && "danger")} disabled={busy} title="Take it out of the line; the agent is told" onClick={() => (confirm ? void act("drop") : setConfirm(true))}>
            {confirm ? "Drop it?" : "Drop"}
          </Button>
        </>
      ) : (
        <Button size="sm" class="btn sm" disabled={busy} title="The waiting heavy jobs go on now; the agent is told" onClick={() => void act("end")}>
          End the quiet
        </Button>
      )}
      {err && (
        <span class="hq-err" role="alert">
          {err}
        </span>
      )}
    </span>
  );
}

export function CalmLineList({ h, refresh, onOpenThread }: { h: HostLoad; refresh(): void; onOpenThread(id: string): void }) {
  const und = useUnd();
  if (!h.calm?.length) return null;
  return (
    <section class="hq hq-calm" aria-label="Waiting for a calm computer">
      <div class="hq-h">Waiting for a calm computer</div>
      <ol class="hq-l">
        {h.calm.map((e) => {
          const why = calmWhy(e);
          return (
            <li key={`${e.thread} ${e.kind ?? ""}`} class={`hq-r calm-${e.state}`} data-thread={e.thread}>
              <span class="hq-n mono">{e.place ? `#${e.place}` : "·"}</span>
              <span class="hq-b">
                <button type="button" class="hq-t hpund-b" onClick={() => onOpenThread(e.thread)}>
                  <span class="ell">{und.lookup(e.thread).title}</span>
                  {e.first && <small class="hq-f"> · moved first</small>}
                </button>
                <span class="hq-s">{calmText(e)}</span>
                {why && <span class="hq-w">{why}</span>}
              </span>
              <span class="hq-ctrls">
                <CalmActions h={h} e={e} refresh={refresh} />
              </span>
            </li>
          );
        })}
      </ol>
    </section>
  );
}
