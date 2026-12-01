// SPEC 8.4, V0.merge-train: the merge train line, in the stall line's place and style (V0.147). It appears by itself, so
// it takes no focus, opens nothing, and is not a field: Details only expands the line on the owner's own press. Desktop
// and phone share this component (CLAUDE.md); the phone's targets are 44 px (touch, cards.css .dbn.m).
import { useState } from "preact/hooks";
import { shownTrain, trainLine, type TrainInfo } from "./train.ts";

export function TrainBanner({ trains, multiHost, phone }: { trains: TrainInfo[]; multiHost: boolean; phone?: boolean }) {
  const [open, setOpen] = useState(false);
  const t = shownTrain(trains);
  if (!t) return null;
  const line = trainLine(t, multiHost);
  return (
    <div class={`dbn ${line.fail ? "fail" : "ok"}${phone ? " m" : ""}${open ? " open" : ""}`} role="status" aria-live="polite">
      <button class="dbn-x" aria-expanded={open} title={open ? "Show less" : line.text} onClick={() => setOpen(!open)}>
        {line.busy ? <span class="dbn-spin" aria-hidden="true" /> : <span class="dbn-dot" aria-hidden="true" />}
        <span class="dbn-t">{line.text}</span>
      </button>
      <button class="dbn-b" onClick={() => setOpen(!open)}>
        {open ? "Hide" : "Details"}
      </button>
      {open && <pre class="dbn-more">{line.more}</pre>}
    </div>
  );
}
