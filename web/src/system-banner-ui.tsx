// Global System Slot (Decision 0049 Pillar 1.2): replaces FreezeBanner, StallBanner, and DeployBanner
// with one urgency-ordered queue (frozen > stall > deploy action) built on ui/NoticeBar + useDismissedKey.
// Non-urgent update progress stays in DeployMark. Desktop and phone share this component (CLAUDE.md).
import { useEffect, useState } from "preact/hooks";
import { canRestartNow, type DeployProgress } from "./deploy.ts";
import { useDeploy } from "./deploy-ui.tsx";
import { freezeLine } from "./freeze.ts";
import type { HostInfo } from "./hosts.ts";
import type { HostId } from "./hostid.ts";
import { stallKey, stallLine, type StallInfo } from "./stall.ts";
import { selectSystemBanner } from "./system-banner.ts";
import type { Thread } from "./types/thread.ts";
import { NoticeBar, useDismissedKey } from "./ui/index.ts";

const STALL_DISMISSED_KEY = "fyr.stall.dismissed";

export interface SystemBannerProps {
  hosts: HostInfo[];
  stalls: StallInfo[];
  deploy: DeployProgress | null;
  threads: Record<string, Thread>;
  conn: string;
  now: number;
  phone?: boolean;
  onThaw(id: HostId): Promise<string | null>;
  onRestartNow?: () => void;
  holdOk?: boolean;
}

export function SystemBanner({
  hosts,
  stalls,
  deploy: deployProgress,
  threads,
  conn,
  now,
  phone,
  onThaw,
  onRestartNow,
  holdOk,
}: SystemBannerProps) {
  const stallDismissed = useDismissedKey(STALL_DISMISSED_KEY);
  const deploy = useDeploy(deployProgress, threads, conn, holdOk);
  const [open, setOpen] = useState(false);
  const [thawBusy, setThawBusy] = useState<string | null>(null);
  const [thawErr, setThawErr] = useState<{ host: string; text: string } | null>(null);

  const item = selectSystemBanner({
    hosts,
    stalls,
    dismissedStall: stallDismissed.dismissed,
    deployOnTop: deploy.onTop,
    deployLine: deploy.line,
  });

  const itemKey =
    item?.kind === "frozen"
      ? `frozen:${item.host.name}`
      : item?.kind === "stall"
        ? `stall:${stallKey(item.stall)}`
        : item?.kind === "deploy"
          ? `deploy:${item.line.tone}:${item.line.text}`
          : "";

  useEffect(() => {
    setOpen(false);
  }, [itemKey]);

  if (!item) return null;

  const multiHost = hosts.length > 1;
  const extraMeta = item.extraCount > 0 ? `+${item.extraCount} more` : undefined;

  if (item.kind === "frozen") {
    const h = item.host;
    const line = freezeLine(h.name, h.freeze!, multiHost, now);
    const text = thawErr?.host === h.name ? `${line}. Unfreeze failed: ${thawErr.text}` : line;
    const thaw = async () => {
      if (!h.id) return setThawErr({ host: h.name, text: "This host reports no id, so nothing can be sent to it until it updates" });
      setThawBusy(h.name);
      const e = await onThaw(h.id);
      setThawBusy(null);
      setThawErr(e ? { host: h.name, text: e } : null);
    };
    return (
      <NoticeBar
        tone="err"
        phone={phone}
        class="dbn fail frz"
        summaryClass="dbn-x"
        textClass="dbn-t"
        summaryTitle={line}
        icon={<span class="dbn-dot" aria-hidden="true" />}
        summary={text}
        meta={extraMeta}
        actions={
          <button
            type="button"
            class="dbn-b"
            disabled={thawBusy === h.name || !h.online}
            title={h.online ? undefined : `${h.name} is offline`}
            onClick={() => void thaw()}
          >
            {thawBusy === h.name ? "Unfreezing…" : "Unfreeze"}
          </button>
        }
      />
    );
  }

  if (item.kind === "stall") {
    const s = item.stall;
    const line = stallLine(s, multiHost);
    return (
      <NoticeBar
        tone="err"
        phone={phone}
        class="dbn fail"
        summaryClass="dbn-x"
        textClass="dbn-t"
        actionButtonClass="dbn-b"
        summaryTitle={line.text}
        icon={<span class="dbn-dot" aria-hidden="true" />}
        summary={line.text}
        meta={extraMeta}
        open={open}
        onToggle={setOpen}
        detailsButton
        expandableBody={<pre class="dbn-more">{line.more}</pre>}
        onDismiss={() => stallDismissed.dismiss(stallKey(s))}
      />
    );
  }

  // Deploy action banner (failure or draining with Restart now).
  const line = item.line;
  const tone = line.tone === "fail" ? "err" : line.tone === "ok" ? "ok" : "info";
  return (
    <NoticeBar
      tone={tone}
      phone={phone}
      class={`dbn ${line.tone}`}
      summaryClass="dbn-x"
      textClass="dbn-t"
      actionButtonClass="dbn-b"
      summaryTitle={line.text}
      icon={line.tone === "busy" ? <span class="dbn-spin" aria-hidden="true" /> : <span class="dbn-dot" aria-hidden="true" />}
      summary={line.text}
      meta={extraMeta}
      expandable
      open={open}
      onToggle={setOpen}
      detailsButton={!!line.more}
      expandableBody={line.more ? <pre class="dbn-more">{line.more}</pre> : undefined}
      actions={
        onRestartNow && canRestartNow(deployProgress, conn) ? (
          <button
            type="button"
            class="dbn-b dbn-now"
            title="Restart now. Running turns stop and pick up again after the restart."
            onClick={onRestartNow}
          >
            Restart now
          </button>
        ) : undefined
      }
      onDismiss={line.tone !== "busy" ? deploy.dismiss : undefined}
    />
  );
}
