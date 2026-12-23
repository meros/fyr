// Add provider (V0.web-file-splits): the form that adds a provider on a host, opened from the Providers page.

import { useState } from "preact/hooks";
import type { HostId } from "../state/hostid.ts";
import { useFolderPick } from "../features/projects/folder-picker.tsx";
import { Group, Row, useSet } from "./settings-rows.tsx";
import { createArgs, EMPTY_FORM, kindChoiceLabel, PI_PLANS, type ProviderForm } from "../features/providers/providers.ts";
import { Button } from "../ui/index.ts";

/** Add provider (A5): today's fields and validation, as a page. */
export function AddProvider(p: { /** slice 2b: the host the provider is added on, whose folders the picker reads */ host?: HostId; /** V0.settings-ia: what the form starts with, and each change of it: Settings keeps a form that was left by Esc or Back (in memory, while it is open), so the text is there on coming back */ draft?: ProviderForm; onDraft?(f: ProviderForm): void; onCancel(): void; onCreate(args: Record<string, unknown>): Promise<string | null> }) {
  const [f, setForm] = useState<ProviderForm>(p.draft ?? EMPTY_FORM);
  const setF = (next: ProviderForm) => {
    setForm(next);
    p.onDraft?.(next);
  };
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const env = useSet();
  const picker = useFolderPick();
  const set = (k: keyof ProviderForm) => (e: Event) => setF({ ...f, [k]: (e.target as HTMLInputElement).value });
  const submit = async () => {
    const r = createArgs(f);
    if ("error" in r) return setErr(r.error);
    setErr(null);
    setBusy(true);
    const e = await p.onCreate(r.args);
    setBusy(false);
    if (e) setErr(e);
  };
  const kindKey = f.kind === "endpoint" && (f.cli === "agy" || f.cli === "pi") ? `${f.cli}-endpoint` : f.kind;
  const setKindKey = (v: string) => {
    if (v === "agy-endpoint") setF({ ...f, kind: "endpoint", cli: "agy" });
    else if (v === "pi-endpoint") setF({ ...f, kind: "endpoint", cli: "pi" });
    else setF({ ...f, kind: v as ProviderForm["kind"], cli: undefined });
  };
  return (
    <>
      <Group title="The provider">
        <Row
          title="Kind"
          stack
          end={
            <select aria-label="Kind" value={kindKey} disabled={env.readOnly} onChange={(e) => setKindKey((e.target as HTMLSelectElement).value)}>
              <option value="claude-account">{kindChoiceLabel("claude-account")}</option>
              <option value="agy-account">{kindChoiceLabel("agy-account")}</option>
              <option value="agy-endpoint">{kindChoiceLabel("endpoint", "agy")}</option>
              <option value="pi-account">{kindChoiceLabel("pi-account")}</option>
              <option value="pi-endpoint">{kindChoiceLabel("endpoint", "pi")}</option>
              <option value="endpoint">{kindChoiceLabel("endpoint")}</option>
            </select>
          }
        />
        <Row col>
          <label class="fld">
            <span>Name</span>
            <input value={f.name} onInput={set("name")} placeholder={kindKey === "agy-endpoint" ? "Gemini API" : kindKey === "pi-endpoint" ? "OpenRouter (pi)" : f.kind === "endpoint" ? "OpenRouter" : f.kind === "agy-account" ? "Antigravity" : f.kind === "pi-account" ? "Pi" : "Claude (work)"} disabled={env.readOnly} />
          </label>
        </Row>
        {f.kind === "pi-account" && (
          <Row col>
            <label class="fld">
              <span>Plan</span>
              <select aria-label="Plan" value={piPlanValue(f)} disabled={env.readOnly} onChange={(e) => setF(pickPlan(f, (e.target as HTMLSelectElement).value))}>
                <option value="">Any sign-in already in the folder</option>
                {PI_PLANS.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
                <option value={OTHER}>Another pi provider…</option>
              </select>
            </label>
            <span class="sr-d">What Sign in connects to. A plan's account lists that plan's models; when its allowance runs out, threads wait for the reset or move on.</span>
          </Row>
        )}
        {((f.kind === "pi-account" && piPlanValue(f) === OTHER) || kindKey === "pi-endpoint") && (
          <Row col>
            <label class="fld">
              <span>Pi provider</span>
              <input value={f.piProvider ?? ""} onInput={set("piProvider")} placeholder={f.kind === "pi-account" ? "kimi-coding" : "openrouter"} autocapitalize="off" disabled={env.readOnly} />
            </label>
            <span class="sr-d">{f.kind === "pi-account" ? "Provider Sign in connects to. " : "Provider the key is for. "}Pi's ID for it, as in pi's model IDs: anthropic, openai-codex, openrouter, github-copilot…</span>
          </Row>
        )}
        {f.kind === "claude-account" || f.kind === "agy-account" || f.kind === "pi-account" ? (
          <Row col>
            <label class="fld">
              <span>Config folder</span>
              <div class="setkey">
                <input value={f.configDir} onInput={set("configDir")} placeholder={f.kind === "agy-account" ? "~/.gemini-work" : f.kind === "pi-account" ? "~/.pi/agent-work" : "~/.claude-work"} disabled={env.readOnly} />
                <Button class="btn" disabled={env.readOnly} onClick={() => void picker.pick({ title: "Config folder", ...(p.host ? { host: p.host } : {}) }).then((d) => d && setF({ ...f, configDir: d }))}>
                  Choose…
                </Button>
              </div>
            </label>
            <span class="sr-d">Leave empty for {f.kind === "agy-account" ? "~/.gemini" : f.kind === "pi-account" ? "~/.pi/agent" : "~/.claude"}. Adding it opens its page; press Sign in there to run {f.kind === "agy-account" ? "agy" : f.kind === "pi-account" ? "pi" : "claude"}'s sign-in in this folder.</span>
          </Row>
        ) : (
          <>
            <Row col>
              <label class="fld">
                <span>Base URL</span>
                <input value={f.baseURL} onInput={set("baseURL")} placeholder={f.cli === "agy" ? "https://generativelanguage.googleapis.com" : f.cli === "pi" ? "https://proxy.example.com/v1" : "https://openrouter.ai/api"} inputMode="url" disabled={env.readOnly} />
              </label>
              <span class="sr-d">{f.cli === "agy" ? "Optional. Leave empty for the Gemini API." : f.cli === "pi" ? "Optional. Leave empty for the provider's own URL." : "API endpoint URL for this provider."}</span>
            </Row>
            <Row col>
              <label class="fld">
                <span>API key</span>
                <input type="password" autocomplete="off" value={f.key} onInput={set("key")} placeholder="Paste the key" disabled={env.readOnly} />
              </label>
              <span class="sr-d">Kept in a private file on this host.</span>
            </Row>
          </>
        )}
        <Row col>
          <label class="fld">
            <span>Model IDs</span>
            <textarea rows={3} class="mono" value={f.models} onInput={set("models")} disabled={env.readOnly} />
          </label>
          <span class="sr-d">One per line. {f.kind === "claude-account" ? "Leave empty for Claude's list." : f.kind === "agy-account" || f.cli === "agy" ? "Leave empty for Antigravity's list." : f.kind === "pi-account" || f.cli === "pi" ? "Leave empty for pi's list, as provider/model." : "Optional: Fyr asks the endpoint for its list."}</span>
        </Row>
      </Group>
      {err && (
        <div class="seterr" role="alert">
          {err}
        </div>
      )}
      <div class="sbar">
        <Button class="btn end" onClick={p.onCancel}>
          Cancel
        </Button>
        <Button variant="primary" class="btn p" disabled={busy || env.readOnly} onClick={() => void submit()}>
          Add provider
        </Button>
      </div>
    </>
  );
}

/** V0.pi-account-plans: the Plan select's value for a form: a listed plan, Another (typed), or Any (none). */
const OTHER = "other";
function piPlanValue(f: ProviderForm): string {
  const id = (f.piProvider ?? "").trim();
  if (f.piOther) return OTHER;
  if (!id) return "";
  return PI_PLANS.some((p) => p.id === id) ? id : OTHER;
}
function pickPlan(f: ProviderForm, v: string): ProviderForm {
  if (v === OTHER) return { ...f, piOther: true, piProvider: PI_PLANS.some((p) => p.id === f.piProvider) ? "" : f.piProvider };
  return { ...f, piOther: false, piProvider: v };
}
