// Decision 0046, V0.provider-policy: progressive-disclosure ProviderPolicy editor
// shared by desktop Settings and the phone project screen (inside New threads).
import { useEffect, useState } from "preact/hooks";
import type { Profile, Project, ProviderEntry, ProviderPolicy } from "../../state/types/project.ts";
import type { ProjectPatch } from "../projects/project-editor.tsx";
import { effectiveProviders, patchFor, projectDefaults } from "../projects/projects.ts";
import {
  addPolicyEntry,
  entryKey,
  hasDuplicateEntry,
  isPayPerToken,
  isPolicyExpanded,
  movePolicyEntry,
  policyHasPaidEntry,
  policyMixesCLIs,
  policyPatch,
  removePolicyEntry,
  reorderPolicyTierByKeys,
  suggestNextProfile,
  updatePolicyEntry,
  withFirstEntry,
  type ProviderTier,
} from "./provider-policy.ts";
import { effortsFor, offLabel, projectModelOff } from "./providers.ts";
import { modelName } from "./model-choice.ts";
import { Row, Seg, Switch, useSet } from "../../settings/settings-rows.tsx";
import type { NormalizedPolicy } from "./provider-policy.ts";
import { Grip, MoveControls, ReorderButton, useReorder, type Reorder } from "../inbox/reorder-ui.tsx";
import { Button } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { CloseIcon } from "../../ui/Glyphs.tsx";

export interface ProjectProvidersEditorProps {
  project: Project;
  profiles: Profile[];
  /** Optional pre-resolved policy (e.g. when beginning an override on a grouped project). */
  initialPolicy?: NormalizedPolicy;
  error?: string | null;
  onSave(patch: ProjectPatch): Promise<string | null>;
}

export interface ProviderPolicyEditorProps {
  policy: NormalizedPolicy;
  profiles: Profile[];
  error?: string | null;
  resetKey: string;
  onSave(next: ProviderPolicy): Promise<string | null>;
  /** Cross-host strict switch for Group pages (writes ProjectGroup.strictProviders instead of host-local policy.strict). */
  strictControl?: {
    on: boolean;
    crossHost?: boolean;
    disabled?: boolean;
    error?: string | null;
    onChange(on: boolean): void;
  };
}

interface AddDraft {
  tier: ProviderTier;
  profile: string;
  model: string;
  effort: string;
}

export function ProjectProvidersEditor({ project, profiles, initialPolicy, error, onSave }: ProjectProvidersEditorProps) {
  const env = useSet();
  const policy = initialPolicy ?? effectiveProviders(project);
  const hasExpanded = isPolicyExpanded(policy);
  const [expanded, setExpanded] = useState(false);

  useEffect(() => {
    setExpanded(false);
  }, [project.id]);

  const savePolicy = async (next: ProviderPolicy): Promise<string | null> => onSave(patchFor("providers", policyPatch(next)));

  const showExpanded = hasExpanded || expanded;

  if (!showExpanded) {
    const first = policy.primary[0];
    const selectedProfile = first?.profile ?? "";
    const selectedModel = first?.model ?? "";
    const selectedEffort = first?.effort ?? "";
    // The simple row edits the first Primary entry; a new provider clears its model and effort.
    const saveFirst = (e: Partial<ProviderEntry>) => savePolicy(withFirstEntry(policy, e));
    const prof = profiles.find((p) => p.id === selectedProfile);
    const defEfforts = prof ? effortsFor(prof, projectDefaults(project, profiles).model ?? "") : [];
    const modelErr = error ?? projectModelOff(first, profiles);
    return (
      <Row
        title={
          <>
            Default provider, model and effort
            {isPayPerToken(prof) && <span class="tag">Pay per token</span>}
          </>
        }
        desc={
          <>
            What a new thread here starts with.
            {!env.readOnly && (
              <>
                {" "}
                <button type="button" class="lnk ppol-more" onClick={() => setExpanded(true)}>
                  Add another provider…
                </button>
              </>
            )}
          </>
        }
        error={modelErr}
        stack
        class="two"
        end={
          <>
            <select aria-label="Default provider" value={selectedProfile} disabled={env.readOnly} onChange={(e) => void saveFirst({ profile: (e.target as HTMLSelectElement).value, model: "", effort: "" })}>
              <option value="">None</option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
            <select aria-label="Default model" value={selectedModel} disabled={!prof || env.readOnly} onChange={(e) => void saveFirst({ model: (e.target as HTMLSelectElement).value })}>
              <option value="">{prof ? "The provider's default" : "None"}</option>
              {prof && selectedModel && !prof.models.includes(selectedModel) && <option value={selectedModel}>{offLabel(selectedModel)}</option>}
              {(prof?.models ?? []).map((m) => (
                <option key={m} value={m}>
                  {modelName(prof, m)}
                </option>
              ))}
            </select>
            {/* V0.model-choice (#23): the default effort, only for a model that takes one */}
            {defEfforts.length > 0 && (
              <select aria-label="Default effort" value={selectedEffort} disabled={env.readOnly} onChange={(e) => void saveFirst({ effort: (e.target as HTMLSelectElement).value })}>
                <option value="">The provider's default</option>
                {defEfforts.map((x) => (
                  <option key={x} value={x}>
                    {x}
                  </option>
                ))}
              </select>
            )}
          </>
        }
      />
    );
  }

  return <ProviderPolicyEditor policy={policy} profiles={profiles} error={error} resetKey={project.id ?? ""} onSave={savePolicy} />;
}

/** Reusable Primary/Fallback ProviderPolicy editor shared by ProjectEditor (expanded) and GroupPage (Decision 0046, 0047). */
export function ProviderPolicyEditor({ policy, profiles, error, resetKey, onSave, strictControl }: ProviderPolicyEditorProps) {
  const env = useSet();
  const [adding, setAdding] = useState<AddDraft | null>(null);
  const [reoPrimary, setReoPrimary] = useState(false);
  const [reoFallback, setReoFallback] = useState(false);
  const [localErr, setLocalErr] = useState<string | null>(null);

  useEffect(() => {
    setAdding(null);
    setReoPrimary(false);
    setReoFallback(false);
    setLocalErr(null);
  }, [resetKey]);

  const savePolicy = async (next: ProviderPolicy): Promise<string | null> => {
    setLocalErr(null);
    return onSave(next);
  };

  const primaryKeys = policy.primary.map(entryKey);
  const fallbackKeys = policy.fallback.map(entryKey);
  const roPrimary = useReorder(primaryKeys, (next) => savePolicy(reorderPolicyTierByKeys(policy, "primary", next)));
  const roFallback = useReorder(fallbackKeys, (next) => savePolicy(reorderPolicyTierByKeys(policy, "fallback", next)));

  const startAdd = (tier: ProviderTier) => {
    setLocalErr(null);
    setAdding({ tier, profile: suggestNextProfile(policy, profiles), model: "", effort: "" });
  };

  const commitAdd = async () => {
    if (!adding) return;
    const res = addPolicyEntry(policy, adding.tier, { profile: adding.profile, model: adding.model, effort: adding.effort });
    if ("error" in res) return setLocalErr(res.error);
    const e = await savePolicy(res.policy);
    if (!e) setAdding(null);
  };

  const editEntry = async (tier: ProviderTier, index: number, nextEntry: ProviderEntry) => {
    const res = updatePolicyEntry(policy, tier, index, nextEntry);
    if ("error" in res) return setLocalErr(res.error);
    await savePolicy(res.policy);
  };

  const removeEntry = async (tier: ProviderTier, index: number) => {
    await savePolicy(removePolicyEntry(policy, tier, index));
  };

  const moveEntry = async (fromTier: ProviderTier, index: number, toTier: ProviderTier) => {
    await savePolicy(movePolicyEntry(policy, fromTier, index, toTier));
  };

  const allEntries = [...policy.primary, ...policy.fallback];
  const showPickMode = policy.primary.length >= 2 || policy.pickMode === "balance";
  const pickMode = policy.pickMode === "balance" ? "balance" : "order";
  const showQuotaFallback = allEntries.length >= 2 || policy.quotaFallback === "auto";
  const quotaFallback = policy.quotaFallback === "auto" ? "auto" : "off";
  const mixesCLIs = quotaFallback === "auto" && policyMixesCLIs(policy, profiles);
  const hasPaid = policyHasPaidEntry(policy, profiles);

  const strictOn = strictControl ? strictControl.on : !!policy.strict;
  const strictEmpty = strictOn && !policy.primary.length && !policy.fallback.length;
  const strictDesc = strictEmpty
    ? "No providers are listed on this host: new threads and handovers here are blocked until you add at least one provider."
    : strictControl?.crossHost
      ? strictOn
        ? "Applies on every host: new threads, handovers and agent-started threads can only use the providers listed for each host."
        : "Restrict new threads, handovers and agent-started threads on every host to only the providers listed for that host."
      : strictOn
        ? "New threads, handovers and agent-started threads on this host can only use the providers listed above."
        : "Restrict new threads, handovers and agent-started threads on this host to only the providers listed above.";

  return (
    <>
      <TierSection
        tier="primary"
        title="Primary"
        entries={policy.primary}
        profiles={profiles}
        policy={policy}
        ro={roPrimary}
        reoMode={reoPrimary}
        setReoMode={setReoPrimary}
        adding={adding?.tier === "primary" ? adding : null}
        setAdding={setAdding}
        onStartAdd={() => startAdd("primary")}
        onCommitAdd={() => void commitAdd()}
        onEdit={(i, next) => void editEntry("primary", i, next)}
        onMove={(i) => void moveEntry("primary", i, "fallback")}
        onRemove={(i) => void removeEntry("primary", i)}
      />
      <TierSection
        tier="fallback"
        title="Fallback"
        entries={policy.fallback}
        profiles={profiles}
        policy={policy}
        ro={roFallback}
        reoMode={reoFallback}
        setReoMode={setReoFallback}
        adding={adding?.tier === "fallback" ? adding : null}
        setAdding={setAdding}
        onStartAdd={() => startAdd("fallback")}
        onCommitAdd={() => void commitAdd()}
        onEdit={(i, next) => void editEntry("fallback", i, next)}
        onMove={(i) => void moveEntry("fallback", i, "primary")}
        onRemove={(i) => void removeEntry("fallback", i)}
      />
      {showPickMode && (
        <Row
          title="New threads"
          desc={
            pickMode === "balance"
              ? "Spread new threads across Primary providers by quota pressure and active load."
              : "Start new threads on the first healthy Primary provider in order."
          }
          stack
          end={
            <Seg<"order" | "balance">
              label="New threads"
              value={pickMode}
              disabled={env.readOnly}
              options={[
                { value: "order", label: "In order" },
                { value: "balance", label: "Balance" },
              ]}
              onChange={(v) => void savePolicy({ ...policy, pickMode: v === "balance" ? "balance" : "" })}
            />
          }
        />
      )}
      {showQuotaFallback && (
        <Row
          title="When out of quota"
          desc={
            <>
              {quotaFallback === "auto"
                ? "Move waiting threads to the next eligible provider automatically when the reset is more than 10 minutes away."
                : "Wait for the quota window to reset instead of moving threads automatically."}
              {mixesCLIs && (
                <span class="ppol-note">
                  Same-CLI providers are tried first to keep full session history; crossing to another CLI exports the conversation and drops CLI-specific MCP tools.
                </span>
              )}
            </>
          }
          stack
          end={
            <Seg<"off" | "auto">
              label="When out of quota"
              value={quotaFallback}
              disabled={env.readOnly}
              options={[
                { value: "off", label: "Wait" },
                { value: "auto", label: "Move to next" },
              ]}
              onChange={(v) => void savePolicy({ ...policy, quotaFallback: v === "auto" ? "auto" : "" })}
            />
          }
        />
      )}
      {hasPaid && (
        <Row
          label
          title="Allow pay-per-token fallback"
          desc="Let automatic quota fallback move threads onto pay-per-token API key providers listed above."
          end={
            <Switch
              on={!!policy.allowPaidFallback}
              label="Allow pay-per-token fallback"
              onChange={(on) => void savePolicy({ ...policy, allowPaidFallback: on || undefined })}
            />
          }
        />
      )}
      <Row
        label
        title="Only allow listed providers"
        desc={strictDesc}
        error={strictControl?.error ?? localErr ?? error ?? roPrimary.err ?? roFallback.err}
        end={
          <Switch
            on={strictOn}
            label="Only allow listed providers"
            disabled={strictControl ? strictControl.disabled : env.readOnly}
            onChange={(on) => (strictControl ? strictControl.onChange(on) : void savePolicy({ ...policy, strict: on }))}
          />
        }
      />
    </>
  );
}

interface TierSectionProps {
  tier: ProviderTier;
  title: string;
  entries: ProviderEntry[];
  profiles: Profile[];
  policy: ProviderPolicy;
  ro: Reorder;
  reoMode: boolean;
  setReoMode(on: boolean): void;
  adding: AddDraft | null;
  setAdding(d: AddDraft | null): void;
  onStartAdd(): void;
  onCommitAdd(): void;
  onEdit(index: number, next: ProviderEntry): void;
  onMove(index: number): void;
  onRemove(index: number): void;
}

function TierSection({ tier, title, entries, profiles, policy, ro, reoMode, setReoMode, adding, setAdding, onStartAdd, onCommitAdd, onEdit, onMove, onRemove }: TierSectionProps) {
  const env = useSet();
  const { phone } = useFront();
  const canReorder = entries.length > 1 && !env.readOnly;
  const reo = phone && reoMode && canReorder;
  const sorted = ro.sort(entries, entryKey);
  const moveLabel = tier === "primary" ? "Fallback" : "Primary";
  const moveTarget = tier === "primary" ? "fallback" : "primary";

  const addProf = adding ? profiles.find((p) => p.id === adding.profile) : undefined;
  const addModel = adding ? (adding.model || addProf?.defaultModel || addProf?.models[0] || "") : "";
  const addEfforts = addProf ? effortsFor(addProf, addModel) : [];
  const addDup = adding ? hasDuplicateEntry(policy, { profile: adding.profile, model: adding.model, effort: adding.effort }) : false;

  return (
    <>
      <div class="sg-sub ppol-sub">
        <span>{title}</span>
        {phone && canReorder && <ReorderButton on={reoMode} set={setReoMode} />}
      </div>
      {sorted.map((entry) => {
        const key = entryKey(entry);
        const i = ro.ids.indexOf(key);
        const origIdx = entries.findIndex((x) => entryKey(x) === key);
        const r = ro.row(i);
        const prof = profiles.find((p) => p.id === entry.profile);
        const label = prof?.name ?? entry.profile;
        const resolvedModel = entry.model || prof?.defaultModel || prof?.models[0] || "";
        const efforts = prof ? effortsFor(prof, resolvedModel) : [];
        const modelOff = prof && entry.model && !prof.models.includes(entry.model);

        if (reo) {
          return (
            <Row
              key={key}
              class={`ppol-row ${r.class}`}
              rowRef={r.ref}
              title={
                <>
                  {label}
                  {isPayPerToken(prof) && <span class="tag">Pay per token</span>}
                </>
              }
              desc={[entry.model ? modelName(prof, entry.model) : "Provider default", entry.effort].filter(Boolean).join(" · ")}
            >
              <MoveControls ro={ro} i={i} name={label} />
            </Row>
          );
        }

        return (
          <Row
            key={key}
            class={`ppol-row ${r.class}`}
            rowRef={r.ref}
            lead={canReorder ? <Grip {...ro.grip(i, label)} /> : undefined}
          >
            <div class="ppol-entry">
              <div class="ppol-selects">
                <select
                  aria-label={`${title} provider ${i + 1}`}
                  value={entry.profile}
                  disabled={env.readOnly}
                  onChange={(e) => onEdit(origIdx, { profile: (e.target as HTMLSelectElement).value, model: "", effort: "" })}
                >
                  {!prof && <option value={entry.profile}>{entry.profile} (not on this host)</option>}
                  {profiles.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
                <select
                  aria-label={`${title} model ${i + 1}`}
                  value={entry.model ?? ""}
                  disabled={!prof || env.readOnly}
                  onChange={(e) => onEdit(origIdx, { profile: entry.profile, model: (e.target as HTMLSelectElement).value, effort: "" })}
                >
                  <option value="">{prof ? "The provider's default" : "None"}</option>
                  {modelOff && <option value={entry.model}>{offLabel(entry.model!)}</option>}
                  {(prof?.models ?? []).map((m) => (
                    <option key={m} value={m}>
                      {modelName(prof, m)}
                    </option>
                  ))}
                </select>
                {efforts.length > 0 && (
                  <select
                    aria-label={`${title} effort ${i + 1}`}
                    value={entry.effort ?? ""}
                    disabled={env.readOnly}
                    onChange={(e) => onEdit(origIdx, { profile: entry.profile, model: entry.model ?? "", effort: (e.target as HTMLSelectElement).value })}
                  >
                    <option value="">The provider's default</option>
                    {efforts.map((x) => (
                      <option key={x} value={x}>
                        {x}
                      </option>
                    ))}
                  </select>
                )}
              </div>
              <div class="ppol-meta">
                {isPayPerToken(prof) && <span class="tag">Pay per token</span>}
                {modelOff && <span class="sr-d err">Model turned off on {label}.</span>}
                <span class="ppol-acts">
                  <Button
                    size="sm"
                    class="btn sm"
                    aria-label={`Move ${label} to ${moveTarget}`}
                    title={`Move to ${moveTarget}`}
                    disabled={env.readOnly}
                    onClick={() => onMove(origIdx)}
                  >
                    {tier === "primary" ? `↓ ${moveLabel}` : `↑ ${moveLabel}`}
                  </Button>
                  <button type="button" class="xb" aria-label={`Remove ${label}`} title="Remove" disabled={env.readOnly} onClick={() => onRemove(origIdx)}>
                    <CloseIcon />
                  </button>
                </span>
              </div>
            </div>
          </Row>
        );
      })}
      {!entries.length && !adding && (
        <Row
          class="ppol-empty"
          desc={tier === "primary" ? "No primary providers listed." : "No fallback providers listed."}
          end={
            !env.readOnly && profiles.length > 0 ? (
              <Button size="sm" class="btn sm" onClick={onStartAdd}>
                Add…
              </Button>
            ) : undefined
          }
        />
      )}
      {adding && (
        <Row class="ppol-add">
          <div class="ppol-entry">
            <div class="ppol-selects">
              <select
                aria-label={`Add ${tier} provider`}
                value={adding.profile}
                disabled={env.readOnly}
                onChange={(e) => setAdding({ ...adding, profile: (e.target as HTMLSelectElement).value, model: "", effort: "" })}
              >
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
              <select
                aria-label={`Add ${tier} model`}
                value={adding.model}
                disabled={!addProf || env.readOnly}
                onChange={(e) => setAdding({ ...adding, model: (e.target as HTMLSelectElement).value, effort: "" })}
              >
                <option value="">{addProf ? "The provider's default" : "None"}</option>
                {(addProf?.models ?? []).map((m) => (
                  <option key={m} value={m}>
                    {modelName(addProf, m)}
                  </option>
                ))}
              </select>
              {addEfforts.length > 0 && (
                <select
                  aria-label={`Add ${tier} effort`}
                  value={adding.effort}
                  disabled={env.readOnly}
                  onChange={(e) => setAdding({ ...adding, effort: (e.target as HTMLSelectElement).value })}
                >
                  <option value="">The provider's default</option>
                  {addEfforts.map((x) => (
                    <option key={x} value={x}>
                      {x}
                    </option>
                  ))}
                </select>
              )}
            </div>
            <div class="ppol-meta">
              {isPayPerToken(addProf) && <span class="tag">Pay per token</span>}
              {addDup && <span class="sr-d err">Already listed.</span>}
              <span class="ppol-acts">
                <Button variant="primary" size="sm" class="btn p sm" disabled={env.readOnly || !adding.profile || addDup} onClick={onCommitAdd}>
                  Add
                </Button>
                <Button size="sm" class="btn sm" onClick={() => setAdding(null)}>
                  Cancel
                </Button>
              </span>
            </div>
          </div>
        </Row>
      )}
      {entries.length > 0 && !adding && !reo && !env.readOnly && profiles.length > 0 && (
        <div class="ppol-addbar">
          <button type="button" class="lnk" onClick={onStartAdd}>
            Add {tier} provider
          </button>
        </div>
      )}
    </>
  );
}
