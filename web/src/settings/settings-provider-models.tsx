// A provider's Models group (V0.web-file-splits): the model rows, their order, the default and the discovered models, for
// the provider page (settings-providers.tsx).

import { useEffect, useRef, useState } from "preact/hooks";
import { Group, Row, SaveField, Switch, useSet } from "./settings-rows.tsx";
import { Grip, MoveControls, ReorderButton, useReorder } from "../features/inbox/reorder-ui.tsx";
import { checkLine, MODELS_HOW, modelsFoot, modelParts, modelsAfter, needsCheck, offLimit, type ModelRow, type ModelsOp, type ProviderDTO } from "../features/providers/providers.ts";
import { type Run } from "./settings-load.ts";
import { useFront } from "../app/front.ts";
import { CloseIcon } from "../ui/Glyphs.tsx";

/** V0.120 (amends V0.44, V0.50): the model chooser. What the provider reports, in two parts: On (what every model
 *  picker offers, in this order; a grip, ★ for the default, a switch) and Off (by name, a switch). Search from nine
 *  models filters both. Refresh asks the provider now; the page asks on open when the last check is over 10 minutes
 *  old. Each change sends provider.update with the whole on-list. */
export function ModelsGroup({ p, run, refresh, now, clockKnown }: { p: ProviderDTO; run: Run; refresh(): Promise<string | null>; now: number; clockKnown: boolean }) {
  const env = useSet();
  const { phone } = useFront();
  const ids = p.models.map((m) => m.id);
  const [q, setQ] = useState("");
  const [more, setMore] = useState(false);
  const [checking, setChecking] = useState(false);
  const [err, setErr] = useState<{ row: string; text: string } | null>(null);
  const parts = modelParts(p, q);
  const searching = !!q.trim();
  const apply = async (row: string, op: ModelsOp) => {
    const r = modelsAfter(ids, p.defaultModel, op);
    if ("error" in r) return setErr({ row, text: r.error }), r.error;
    const args: Record<string, unknown> = { id: p.id };
    if ("forget" in r) args.forget = r.forget;
    else if ("star" in op) args.defaultModel = r.defaultModel;
    else args.models = r.models;
    const e = await run("provider.update", args);
    setErr(e ? { row, text: e } : null);
    return e;
  };
  const doRefresh = async () => {
    setChecking(true);
    const e = await refresh();
    setChecking(false);
    setErr(e ? { row: "check", text: e } : null);
  };
  // The page asks the provider once when it opens and the last check is over 10 minutes old (by the host's clock).
  const asked = useRef(false);
  /* eslint-disable react-hooks/exhaustive-deps -- asks once per provider when the clock is known (asked guards it); now, p and doRefresh are read at that moment */
  useEffect(() => {
    if (asked.current || !clockKnown) return;
    asked.current = true;
    if (needsCheck(p, now) && !env.readOnly) void doRefresh();
  }, [p.id, clockKnown]);
  /* eslint-enable react-hooks/exhaustive-deps */
  const ro = useReorder(ids, (next, _from, to) => apply(next[to], { order: next }));
  const canReorder = !searching && ids.length > 1 && !env.readOnly; // while the search has text, reorder is off
  const [mode, setMode] = useState(false); // the phone's Reorder mode
  const reo = phone && mode && canReorder;
  const rowErr = (row: string) => (err?.row === row ? err.text : null);
  const tags = (m: ModelRow) => (
    <>
      {m.isNew && <span class="tag new">New</span>}
      {m.gone && <span class="tag gone">Gone</span>}
      {m.manual && <span class="tag">Added by hand</span>}
    </>
  );
  const desc = (m: ModelRow) => (
    <>
      {m.name !== m.id && <span class="mono mid">{m.id}</span>}
      {m.gone && <span class="sr-d2">The provider no longer lists it. Threads on it keep running.</span>}
    </>
  );
  const limit = offLimit(searching);
  const offShown = more ? parts.off : parts.off.slice(0, limit);
  const line = searching ? `${parts.matched} of ${parts.total} match` : checkLine({ ...p, checking: p.checking || checking }, now);
  const foot = modelsFoot(p, now);
  const hasEfforts = p.models.some((m) => m.efforts?.length);
  return (
    <Group
      title="Models"
      label="Models"
      class="models"
      end={
        <>
          <span class="mchk" aria-live="polite">
            {line}
          </span>
          {!reo && p.status === "ready" && (
            <button type="button" class="lnk" disabled={checking || p.checking || env.readOnly} onClick={() => void doRefresh()}>
              Check now
            </button>
          )}
          {
            // The phone reorders in a mode (reorder-ui.tsx says why). The desktop drags the grip, so it has no button.
            phone && canReorder && <ReorderButton on={mode} set={setMode} />
          }
        </>
      }
      foot={foot.text}
      how={MODELS_HOW}
      footErr={foot.error}
    >
      {rowErr("check") && <Row error={rowErr("check")} />}
      {!reo && parts.total >= 9 && (
        <Row class="srch">
          <input class="pq" type="search" placeholder={`Search ${parts.total} models`} aria-label="Search models" value={q} onInput={(e) => (setQ((e.target as HTMLInputElement).value), setMore(false))} />
        </Row>
      )}
      {parts.on.length > 0 && <div class="sg-sub">On · offered in every model picker, in this order</div>}
      {(searching ? parts.on : ro.sort(parts.on, (m) => m.id)).map((m) => {
        const i = ro.ids.indexOf(m.id);
        const r = ro.row(i);
        return (
          <Row
            key={m.id}
            class={`model ${r.class}`}
            rowRef={r.ref}
            data={{ model: m.id }}
            error={rowErr(m.id)}
            lead={
              !reo && (
                <>
                  {canReorder && <Grip {...ro.grip(i, m.name)} />}
                  <button type="button" class="star" aria-pressed={m.star} aria-label={m.star ? "The default model" : `Make ${m.id} the default`} disabled={env.readOnly} onClick={() => !m.star && void apply(m.id, { star: m.id })}>
                    {m.star ? "★" : "☆"}
                  </button>
                </>
              )
            }
            title={
              <>
                {m.name}
                {tags(m)}
              </>
            }
            desc={desc(m)}
            end={reo ? undefined : <Switch on label={`Offer ${m.id}`} onChange={() => void apply(m.id, { off: m.id })} />}
          >
            {reo && <MoveControls ro={ro} i={i} name={m.name} />}
          </Row>
        );
      })}
      {!reo && parts.off.length > 0 && <div class="sg-sub">Off · {parts.off.length}</div>}
      {!reo &&
        offShown.map((m) => (
          <Row
            key={m.id}
            class="omodel off"
            data={{ model: m.id }}
            error={rowErr(m.id)}
            title={
              <>
                {m.name}
                {tags(m)}
              </>
            }
            desc={desc(m)}
            end={
              <>
                {m.manual && (
                  <button type="button" class="xb" aria-label={`Remove ${m.id}`} title="Remove" disabled={env.readOnly} onClick={() => void apply(m.id, { forget: m.id })}>
                    <CloseIcon />
                  </button>
                )}
                <Switch on={false} label={`Offer ${m.id}`} onChange={() => void apply(m.id, { on: m.id })} />
              </>
            }
          />
        ))}
      {!reo && !more && parts.off.length > limit && (
        <button type="button" class="more" onClick={() => setMore(true)}>
          Show {parts.off.length - limit} more
        </button>
      )}
      {!reo && searching && parts.matched === 0 && <Row desc={`No model matches “${q.trim()}”.`} />}
      {!reo && (
        <Row error={rowErr("+")} class="fieldrow">
          <SaveField value="" label="Model id to add" placeholder="Add a model id by hand" mono clears alwaysButton button="Add" onError={(e) => setErr(e ? { row: "+", text: e } : null)} onSave={async (v) => (await apply("+", { add: v })) ?? null} check={(v) => { const r = modelsAfter(ids, p.defaultModel, { add: v }); return "error" in r ? r.error : null; }} />
        </Row>
      )}
      {!reo && hasEfforts && (
        <Row
          title="Default effort"
          error={rowErr("effort")}
          end={
            <select aria-label="Default effort" value={p.defaultEffort ?? ""} disabled={env.readOnly} onChange={async (e) => { const x = await run("provider.update", { id: p.id, defaultEffort: (e.target as HTMLSelectElement).value }); setErr(x ? { row: "effort", text: x } : null); }}>
              <option value="">CLI default</option>
              {p.efforts.map((x) => (
                <option value={x}>{x}</option>
              ))}
            </select>
          }
        />
      )}
    </Group>
  );
}
