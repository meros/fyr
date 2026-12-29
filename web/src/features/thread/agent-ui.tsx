/** V0.agent-pill: the agent a thread runs as (provider, model, effort) in one compact pill, on both fronts: the thread's
 *  Details and both New thread screens. A thread's pill is one button that opens the one control for what runs it
 *  (V0.runs-on-sheet). On New thread the provider and model are one part over V0.model-choice's one choice
 *  ("Claude · Opus 5.5"), and the effort is its Effort select, each a native select laid over its part. */
import type { ComponentChildren } from "preact";
import type { Profile } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { effortsFor, offLabel, startEffort } from "../providers/providers.ts";
import { modelName } from "../providers/model-choice.ts";
import { EffortSelect, ModelSelect } from "../providers/model-choice-ui.tsx";
import { useFront } from "../../app/front.ts";

/** One part: what it shows (k is its class: agv provider, agm model, age effort), and on New thread the picker (a select)
 *  laid over it. */
interface AgentSeg {
  k: "agv" | "agm" | "age";
  text: ComponentChildren;
  title: string;
  picker?: ComponentChildren;
}

/** The effort meter: one bar per level the model takes, filled up to the current one; none filled for the CLI default. */
function EffortBars({ efforts, cur }: { efforts: string[]; cur: string }) {
  const at = efforts.indexOf(cur);
  return (
    <span class="agb" aria-hidden="true">
      {efforts.map((_, i) => (
        <i class={i <= at ? "on" : ""} style={{ height: `${4 + Math.round((i * 6) / Math.max(1, efforts.length - 1))}px` }} />
      ))}
    </span>
  );
}

function effortText(efforts: string[], cur: string): ComponentChildren {
  return (
    <>
      <EffortBars efforts={efforts} cur={cur} />
      <span class="agt">{cur || "default"}</span>
    </>
  );
}

function Seg({ s }: { s: AgentSeg }) {
  return (
    <span class={`ags ${s.k}${s.picker ? " pick" : ""}`} title={s.picker ? `${s.title} · change` : s.title}>
      {s.text}
      {s.picker}
    </span>
  );
}

/** The pill. size "chip" sits in a header's chip row (24 px desktop, 28 px phone); "field" is a form's full-width
 *  control (32 px desktop, 48 px phone: a finger's size, the phone's stated difference). */
export function AgentPill(p: { segs: (AgentSeg | null)[]; size: "chip" | "field" }) {
  const { phone } = useFront();
  return (
    <span class={`agp ${p.size}${phone ? " ph" : ""}`} role="group" aria-label="Agent">
      {p.segs.map((s) => s && <Seg s={s} />)}
    </span>
  );
}

/** A thread's pill: what runs it, and one press opens the sheet that changes any of it. `reason` says why nothing can
 *  change (an archived thread). V0.120 (5): a model the owner turned off stays, marked "(off)". */
export function ThreadAgent(p: { t: Pick<Thread, "model" | "effort">; profile: Profile | undefined; provider: { name: string; color?: string; title: string }; reason?: string; onOpen(): void }) {
  const { phone } = useFront();
  const { t, profile, provider } = p;
  const off = !!profile && !!t.model && !profile.models.includes(t.model);
  const model = off ? offLabel(t.model) : t.model ? modelName(profile, t.model) : "its default model";
  const efforts = effortsFor(profile, t.model);
  const effort = startEffort(profile, t.model, t.effort);
  const segs: AgentSeg[] = [
    {
      k: "agv",
      text: (
        <>
          <span class="pdot" style={provider.color ? { background: provider.color } : undefined} />
          <span class="agt">{provider.name}</span>
        </>
      ),
      title: provider.title,
    },
    { k: "agm", text: <span class="agt">{model}</span>, title: `Model ${t.model || "its default"}` },
  ];
  if (efforts.length) segs.push({ k: "age", text: effortText(efforts, effort), title: `Effort ${effort || "default"}` });
  return (
    <button
      type="button"
      class={`agp ${phone ? "field ph" : "chip"}`}
      disabled={!!p.reason}
      title={p.reason ?? "Change the model, effort, provider or host"}
      aria-label={`Agent: ${[provider.name, model, efforts.length ? effort || "default effort" : ""].filter(Boolean).join(" · ")}. Change`}
      onClick={p.onOpen}
    >
      {segs.map((s) => (
        <Seg s={s} />
      ))}
    </button>
  );
}

/** The New thread screens' parts (both fronts, from useNewThreadForm): provider · model as one part over
 *  V0.model-choice's ModelSelect (grouped by provider, with each one's quota), and the effort over its EffortSelect. */
export function newThreadAgent(
  o: { profile: string; model: string; effort: string; efforts: string[] },
  profiles: Profile[],
  pickModel: (profile: string, model: string) => void,
  pickEffort: (e: string) => void,
  host?: string,
): AgentSeg[] {
  const prof = profiles.find((x) => x.id === o.profile);
  const name = prof?.name ?? o.profile;
  const model = o.model ? modelName(prof, o.model) : "its default model";
  const segs: AgentSeg[] = [
    {
      k: "agv",
      text: (
        <>
          <span class="pdot" style={prof?.color ? { background: prof.color } : undefined} />
          <span class="agt">{name}</span>
          <span class="agsep" aria-hidden="true" />
          <span class="agt agmn">{model}</span>
        </>
      ),
      title: `${name} · ${model}`,
      picker: <ModelSelect profiles={profiles} profile={o.profile} model={o.model} onPick={pickModel} label="Provider and model" host={host} />,
    },
  ];
  if (o.efforts.length)
    segs.push({ k: "age", text: effortText(o.efforts, o.effort), title: `Effort ${o.effort || "default"}`, picker: <EffortSelect efforts={o.efforts} effort={o.effort} onPick={pickEffort} /> });
  return segs;
}
