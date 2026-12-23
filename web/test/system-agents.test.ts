import { test } from "node:test";
import assert from "node:assert/strict";
import { jobLine, jobProviderOptions, jobShowsModel, jobsSummary, modelOptions, PROFILE_SYSTEM_DEFAULT, providerOptions, type SystemAgentsView } from "../src/features/providers/system-agents.ts";

const view: SystemAgentsView = {
  default: {},
  providers: [
    { id: "claude", name: "Claude", models: ["claude-opus-5-5", "claude-haiku-5-5"], haiku: "claude-haiku-5-5" },
    { id: "zai", name: "Z.ai", models: ["glm-4.6"] },
    { id: "off", name: "Off", models: [], unavailable: "no login yet" },
  ],
  jobs: [
    { id: "title", name: "Thread titles", choice: {}, profile: "claude", model: "claude-haiku-5-5" },
    { id: "setup", name: "Project setup", override: true, choice: { profile: "zai" }, error: "Z.ai has no Haiku model: pick a model in Settings → System agents" },
  ],
};

// SPEC V0.115 (2): the provider list starts with the host's default provider, and says which providers cannot run.
test("the provider choices name the default and the providers that cannot run", () => {
  assert.deepEqual(providerOptions(view), [
    { value: "", label: "Default (Claude)" },
    { value: "claude", label: "Claude" },
    { value: "zai", label: "Z.ai" },
    { value: "off", label: "Off (cannot run: no login yet)" },
  ]);
});

// SPEC V0.115 (2), (4): no model is the provider's Haiku; a provider without one says so, so the default never
// silently becomes a bigger model.
test("the model choices start with the provider's Haiku", () => {
  assert.deepEqual(modelOptions(view, ""), [
    { value: "", label: "Haiku (claude-haiku-5-5)" },
    { value: "claude-opus-5-5", label: "claude-opus-5-5" },
    { value: "claude-haiku-5-5", label: "claude-haiku-5-5" },
  ]);
  assert.deepEqual(modelOptions(view, "zai")[0], { value: "", label: "Haiku (none on Z.ai)" });
  const agyView: SystemAgentsView = {
    default: {},
    providers: [{ id: "agy", name: "Antigravity", models: ["gemini-4-neon", "gemini-3.8-flash"], haiku: "gemini-3.8-flash" }],
    jobs: [],
  };
  assert.deepEqual(modelOptions(agyView, "agy")[0], { value: "", label: "Fast (gemini-3.8-flash)" });
});

// SPEC V0.115 (2): each job says what it runs on now, or why it cannot run.
test("a job line says what the job runs on, or why not", () => {
  assert.deepEqual(jobLine(view, view.jobs[0]), { text: "Runs on Claude · claude-haiku-5-5", error: false });
  assert.deepEqual(jobLine(view, view.jobs[1]), { text: "Z.ai has no Haiku model: pick a model in Settings → System agents", error: true });
});

// V0.tool-approval-judge: thread-defaulting job offers Thread's provider (auto), Same as default, and concrete providers.
test("a thread-defaulting job defaults to each thread's provider and supports overrides", () => {
  const ap = { id: "approval", name: "Tool approvals", defaultThread: true, choice: {} };
  assert.deepEqual(jobLine(view, ap), { text: "Runs on each thread's provider (fast model)", error: false });
  assert.deepEqual(jobProviderOptions(view, ap).slice(0, 3), [
    { value: "=", label: "Thread's provider (auto)" },
    { value: PROFILE_SYSTEM_DEFAULT, label: "Same as default" },
    { value: "claude", label: "Claude" },
  ]);
  assert.equal(jobShowsModel(ap), false);
  assert.equal(jobShowsModel({ ...ap, override: true, choice: { profile: PROFILE_SYSTEM_DEFAULT } }), false);
  assert.equal(jobShowsModel({ ...ap, override: true, choice: { profile: "claude" } }), true);
  const agyView: SystemAgentsView = {
    default: {},
    providers: [{ id: "agy", name: "Antigravity", models: ["gemini-4-neon", "gemini-4-hydrogen"], haiku: "gemini-4-hydrogen" }],
    jobs: [],
  };
  assert.deepEqual(modelOptions(agyView, "agy")[0], { value: "", label: "Fast (gemini-4-hydrogen)" });
});

// V0.settings-ia: the per-job rows are folded; the header says what they are set to, and one that cannot run opens it.
test("V0.settings-ia: the jobs in one line", () => {
  const job = (o: object) => ({ id: "x", name: "X", choice: {}, ...o });
  assert.deepEqual(jobsSummary({ jobs: [job({}), job({}), job({})] }), { text: "3 jobs · all on the default", bad: false });
  assert.deepEqual(jobsSummary({ jobs: [job({ override: true }), job({})] }), { text: "2 jobs · 1 with its own", bad: false });
  assert.deepEqual(jobsSummary({ jobs: [job({ override: true }), job({ override: true })] }), { text: "2 jobs · 2 with their own", bad: false });
  assert.deepEqual(jobsSummary(view), { text: "2 jobs · 1 cannot run", bad: true }, "a job that cannot run is counted: the header says so and the group opens");
  assert.deepEqual(jobsSummary({ jobs: [job({})] }), { text: "1 job · all on the default", bad: false });
});
