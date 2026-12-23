// Interactive Component Library & Theme Workbench built from the real Preact primitives in `web/src/ui/`.
import { render } from "preact";
import { useState } from "preact/hooks";
import { mod } from "../app/modkey.ts";
import {
  ActionCard,
  ActionRow,
  Badge,
  Button,
  ButtonGroup,
  Callout,
  Card,
  CardBody,
  CardFooter,
  CardHeader,
  Chip,
  CodeWell,
  Field,
  IconButton,
  Input,
  Kbd,
  ListRow,
  Meter,
  OptionGrid,
  SearchInput,
  SectionHeader,
  SegmentedControl,
  Select,
  Spinner,
  StageTrack,
  StatusDot,
  Switch,
  Tabs,
  Textarea,
  ThemePicker,
  customTokensToStyle,
  type CustomThemePatch,
  type RadiusPreset,
  type SkinId,
} from "./index.ts";

const WORKSPACE_ROWS = [
  { id: "r1", title: "Fix websocket reconnect on sleep", project: "Fyr", pr: "#418 ✓", tone: "ok" as const, tag: "Choice", tagTone: "beam" as const, age: "2m", state: "ask" as const },
  { id: "r2", title: "Migrate rate limiter to Redis", project: "API", pr: "#109 Ready", tone: "ok" as const, tag: "Merge", tagTone: "accent" as const, age: "14m", state: "ok" as const },
  { id: "r3", title: "Audit mobile sheet scroll jump", project: "Web", pr: "#84 CI fail", tone: "err" as const, tag: "Fix CI", tagTone: "err" as const, age: "29m", state: "err" as const },
  { id: "r4", title: "Add themeable UI primitives", project: "Fyr", pr: "12% CPU", tone: "info" as const, tag: "Working", tagTone: "info" as const, age: "now", state: "work" as const },
];

const ASK_OPTIONS = [
  { id: "buf", label: "Buffer 50 & flush", description: "Keeps UX seamless across brief drops.", recommended: true },
  { id: "drop", label: "Drop & prompt", description: "Simpler state with explicit retry banner." },
  { id: "idb", label: "Persist IndexedDB", description: "Survives a full tab reload offline." },
];

const ACCENT_PRESETS = [
  { label: "Theme default", value: "" },
  { label: "Cobalt", value: "#2563eb" },
  { label: "Violet", value: "#7c3aed" },
  { label: "Emerald", value: "#059669" },
  { label: "Coral", value: "#e11d48" },
  { label: "Amber", value: "#d97706" },
  { label: "Cyan", value: "#0891b2" },
];

function Workbench() {
  const [skin, setSkin] = useState<SkinId>("ceramic");
  const [mode, setMode] = useState<"light" | "dark">("light");
  const [touch, setTouch] = useState(false);
  const [section, setSection] = useState<"workspace" | "primitives" | "domain">("workspace");
  const [labOpen, setLabOpen] = useState(false);
  const [patch, setPatch] = useState<CustomThemePatch>({});

  // Interactive component states
  const [selectedRow, setSelectedRow] = useState("r1");
  const [search, setSearch] = useState("");
  const [askChoice, setAskChoice] = useState<string[]>(["buf"]);
  const [multiChoice, setMultiChoice] = useState<string[]>(["buf", "idb"]);
  const [runState, setRunState] = useState<"idle" | "running" | "ok">("idle");
  const [switchOn, setSwitchOn] = useState(true);
  const [segVal, setSegVal] = useState("auto");
  const [pinned, setPinned] = useState(false);
  const [removedChips, setRemovedChips] = useState<string[]>([]);
  const [secOpen, setSecOpen] = useState(true);
  const [lastOffer, setLastOffer] = useState<string | null>(null);
  const [reply, setReply] = useState("");

  const customStyle = customTokensToStyle(patch);
  const filteredRows = WORKSPACE_ROWS.filter((r) => !search || r.title.toLowerCase().includes(search.toLowerCase()));

  const runCmd = () => {
    setRunState("running");
    setTimeout(() => setRunState("ok"), 650);
  };

  const toggleMulti = (id: string) => {
    setMultiChoice((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  return (
    <div
      class={`ui-scope wb-root${touch ? " ui-touch" : ""}`}
      data-skin={skin}
      data-theme={mode}
      style={customStyle}
    >
      <header class="wb-top">
        <div class="wb-brand">
          <Badge tone="beam" variant="solid">FYR UI</Badge>
          <strong>Themeable Component Library</strong>
          <span class="ui-hint">6 skins · Light/Dark · Desktop/Touch · Live token lab</span>
        </div>
        <div class="wb-controls">
          <SegmentedControl
            label="Color scheme"
            value={mode}
            options={[
              { value: "light", label: "Light" },
              { value: "dark", label: "Dark" },
            ]}
            onChange={setMode}
          />
          <SegmentedControl
            label="Density"
            value={touch ? "touch" : "desktop"}
            options={[
              { value: "desktop", label: "Desktop" },
              { value: "touch", label: "Touch 44px" },
            ]}
            onChange={(v) => setTouch(v === "touch")}
          />
          <Button size="sm" pressed={labOpen} onClick={() => setLabOpen((x) => !x)}>
            Token Lab
          </Button>
        </div>
      </header>

      <div class="wb-shell">
        <section class="wb-picker-bar">
          <ThemePicker value={skin} mode={mode} onChange={setSkin} />
        </section>

        {labOpen && (
          <Card tone="info" class="wb-lab">
            <CardHeader end={<Button size="xs" variant="ghost" onClick={() => setPatch({})}>Reset overrides</Button>}>
              Bounded Custom Token Lab — test how every component adapts to live overrides
            </CardHeader>
            <CardBody>
              <div class="wb-lab-grid">
                <Field label="Accent hue">
                  <div class="wb-swatches">
                    {ACCENT_PRESETS.map((a) => (
                      <button
                        key={a.label}
                        type="button"
                        class={`wb-dot-btn${(patch.accent ?? "") === a.value ? " on" : ""}`}
                        title={a.label}
                        onClick={() => setPatch((p) => ({ ...p, accent: a.value || undefined }))}
                      >
                        <span style={{ background: a.value || "var(--ui-ink-faint)" }} />
                        <span>{a.label}</span>
                      </button>
                    ))}
                  </div>
                </Field>
                <Field label="Corner radius">
                  <SegmentedControl
                    label="Corner radius"
                    value={patch.radius ?? "balanced"}
                    options={[
                      { value: "sharp", label: "Sharp" },
                      { value: "balanced", label: "Balanced" },
                      { value: "soft", label: "Soft" },
                      { value: "pill", label: "Pill" },
                    ]}
                    onChange={(r) => setPatch((p) => ({ ...p, radius: r as RadiusPreset }))}
                  />
                </Field>
                <Field label="Border weight">
                  <SegmentedControl
                    label="Border weight"
                    value={patch.borderWidth ?? "1px"}
                    options={[
                      { value: "1px", label: "1px crisp" },
                      { value: "1.5px", label: "1.5px tactile" },
                    ]}
                    onChange={(w) => setPatch((p) => ({ ...p, borderWidth: w as "1px" | "1.5px" }))}
                  />
                </Field>
                <Field label="Semantic card stripe">
                  <SegmentedControl
                    label="Card stripe"
                    value={patch.cardStripe ?? "0px"}
                    options={[
                      { value: "0px", label: "Off" },
                      { value: "3.5px", label: "3.5px edge" },
                    ]}
                    onChange={(s) => setPatch((p) => ({ ...p, cardStripe: s as "0px" | "3.5px" }))}
                  />
                </Field>
              </div>
            </CardBody>
          </Card>
        )}

        <div class="wb-nav">
          <Tabs
            label="Workbench views"
            variant={skin === "warm" ? "bar" : "pill"}
            value={section}
            items={[
              { id: "workspace", label: "Composed Workspace" },
              { id: "primitives", label: "Primitives & Controls", count: 14 },
              { id: "domain", label: "Fyr Domain Cards", count: 5 },
            ]}
            onChange={setSection}
          />
        </div>

        {section === "workspace" && (
          <div class="wb-workspace">
            <aside class="wb-inbox">
              <div class="wb-inbox-top">
                <SearchInput value={search} onInput={setSearch} placeholder="Filter threads…" kbd={mod("K")} />
                <IconButton label="New thread" variant="primary">+</IconButton>
              </div>
              <SectionHeader title="Your move" count={3} attention open={secOpen} onToggle={() => setSecOpen((o) => !o)} />
              {secOpen && (
                <div class="wb-list">
                  {filteredRows.map((r) => (
                    <ListRow
                      key={r.id}
                      selected={selectedRow === r.id}
                      onClick={() => setSelectedRow(r.id)}
                      lead={
                        r.state === "work" ? (
                          <Spinner label="Working" />
                        ) : (
                          <StatusDot tone={r.state === "ask" ? "beam" : r.state === "err" ? "err" : "ok"} pulse={r.state === "ask"} />
                        )
                      }
                      title={r.title}
                      sub={
                        <>
                          <span>{r.project}</span>
                          <Badge tone={r.tone} mono>{r.pr}</Badge>
                          <Badge tone={r.tagTone}>{r.tag}</Badge>
                        </>
                      }
                      end={r.age}
                    />
                  ))}
                </div>
              )}
              <div class="wb-meter-box">
                <span class="ui-hint">host-a load</span>
                <Meter value={34} tone="ok" label="Host CPU load" />
              </div>
            </aside>

            <main class="wb-thread">
              <div class="wb-th-head">
                <div class="wb-th-top">
                  <h2 class="wb-th-title">Fix websocket reconnect on sleep</h2>
                  <ButtonGroup>
                    <Button size="sm" pressed={pinned} onClick={() => setPinned((p) => !p)}>{pinned ? "Pinned" : "Pin"}</Button>
                    <Button size="sm" variant="primary" kbd="E">Settle</Button>
                  </ButtonGroup>
                </div>
                <StageTrack
                  steps={[
                    { id: "work", label: "WORK", state: "done" },
                    { id: "ci", label: "CI 4/4", state: "done" },
                    { id: "ask", label: "CHOICE", state: "now" },
                    { id: "merge", label: "MERGE", state: "pending" },
                  ]}
                  meta={
                    <>
                      <Badge mono>fix/ws-reconnect</Badge>
                      <Badge tone="ok" mono>#418</Badge>
                    </>
                  }
                />
              </div>

              <div class="wb-convo">
                <div class="ui-bubble owner">
                  Client loses events after Mac wakes from sleep — can we add a heartbeat + jittered backoff?
                </div>
                <div class="ui-bubble agent">
                  Fixed the silent drop after wake: added a <code>15s</code> ping watchdog and exponential backoff (<code>500ms → 15s</code> with ±20% jitter). All 18 tests pass and PR #418 is green.
                </div>

                <ActionCard
                  kind="question"
                  docked
                  header="Question from agent"
                  headerEnd={<Badge tone="beam" variant="solid">{askChoice.length ? "Selected ✓" : "Needs choice"}</Badge>}
                  lead={<div style={{ fontWeight: 600 }}>How should we handle queued outgoing messages while reconnecting?</div>}
                >
                  <OptionGrid options={ASK_OPTIONS} selected={askChoice} onSelect={(id) => setAskChoice([id])} />
                </ActionCard>

                <ActionCard
                  kind="command"
                  tone={runState === "ok" ? "ok" : runState === "running" ? "info" : "beam"}
                  header="Run on host-a"
                  headerEnd={<span class="ui-hint">Verify reconnect under packet drop</span>}
                  footer={
                    <ActionRow
                      inline
                      actions={[
                        {
                          id: "run",
                          kind: runState === "ok" ? "secondary" : "primary",
                          label: runState === "running" ? "Running…" : runState === "ok" ? "Run again" : "Run command",
                          loading: runState === "running",
                          onClick: runCmd,
                        },
                        { id: "copy", kind: "copy", text: "make test-ws && ./scripts/smoke.sh --drop=3s" },
                      ]}
                      trailing={
                        runState !== "idle" ? (
                          <span style={{ marginLeft: "auto" }}>
                            <Badge tone={runState === "ok" ? "ok" : "info"} mono>
                              {runState === "ok" ? "Exit 0 · 0.8s" : "Running…"}
                            </Badge>
                          </span>
                        ) : undefined
                      }
                    />
                  }
                >
                  <CodeWell>
                    make test-ws && ./scripts/smoke.sh --drop=3s
                    <span class={runState !== "idle" ? `ui-code-prog ${runState}` : "ui-code-prog"} aria-hidden="true" />
                  </CodeWell>
                </ActionCard>

                <div class="ui-offers">
                  <Chip variant="outline" onClick={() => setLastOffer("Opened PR diff")}>Review diff</Chip>
                  <Chip variant="outline" onClick={() => setLastOffer("Requested merge on #418")}>Merge #418</Chip>
                  <Chip variant="outline" onClick={() => setLastOffer("Queued cleanup")}>Trim debug logs</Chip>
                </div>
                {lastOffer && <Callout tone="ok" title="Action triggered">{lastOffer}</Callout>}
              </div>

              <div class="wb-comp">
                <Input value={reply} onInput={(e) => setReply((e.currentTarget as HTMLInputElement).value)} placeholder="Reply to agent…" />
                <Badge mono>Sonnet · High</Badge>
                <Button variant="primary" kbd={mod("↵")} onClick={() => setReply("")}>Send</Button>
              </div>
            </main>
          </div>
        )}

        {section === "primitives" && (
          <div class="wb-grid">
            <Card>
              <CardHeader>Buttons &amp; Actions</CardHeader>
              <CardBody>
                <ButtonGroup>
                  <Button variant="primary" kbd={mod("↵")}>Primary</Button>
                  <Button variant="accent">Accent</Button>
                  <Button variant="beam">Beacon</Button>
                  <Button>Default</Button>
                  <Button variant="ghost">Ghost</Button>
                  <Button variant="danger">Danger</Button>
                  <Button loading>Loading</Button>
                  <Button disabled>Disabled</Button>
                </ButtonGroup>
                <ButtonGroup>
                  <Button size="xs">Extra small</Button>
                  <Button size="sm">Small</Button>
                  <Button size="md">Medium</Button>
                  <Button pressed={pinned} onClick={() => setPinned((p) => !p)}>Toggle ({pinned ? "On" : "Off"})</Button>
                  <IconButton label="Add">+</IconButton>
                  <Kbd>{mod("K")}</Kbd>
                </ButtonGroup>
              </CardBody>
            </Card>

            <Card>
              <CardHeader>Badges, Chips &amp; Status</CardHeader>
              <CardBody>
                <ButtonGroup>
                  <Badge tone="neutral">Neutral</Badge>
                  <Badge tone="accent" dot>Accent</Badge>
                  <Badge tone="beam" dot pulse>Your move</Badge>
                  <Badge tone="ok" mono>#418 Passing</Badge>
                  <Badge tone="err" dot>CI failed</Badge>
                  <Badge tone="info" mono>12% CPU</Badge>
                </ButtonGroup>
                <ButtonGroup>
                  <Badge tone="beam" variant="solid">3</Badge>
                  <Badge tone="ok" variant="solid">Merged</Badge>
                  <Badge tone="err" variant="solid">Blocked</Badge>
                  <Badge tone="accent" variant="outline">Outline</Badge>
                  <Badge tone="ok" variant="outline" mono>v1.4.2</Badge>
                </ButtonGroup>
                <ButtonGroup>
                  {["Fyr", "API", "Web"].filter((c) => !removedChips.includes(c)).map((c) => (
                    <Chip key={c} tone="accent" dot onRemove={() => setRemovedChips((x) => [...x, c])}>
                      {c}
                    </Chip>
                  ))}
                  {removedChips.length > 0 && (
                    <Button size="xs" variant="ghost" onClick={() => setRemovedChips([])}>Restore chips</Button>
                  )}
                </ButtonGroup>
              </CardBody>
            </Card>

            <Card>
              <CardHeader>Form Controls</CardHeader>
              <CardBody>
                <Field label="Branch name" htmlFor="wb-branch" hint="Created inside an isolated Fyr worktree.">
                  <Input id="wb-branch" value="feat/themeable-component-library" />
                </Field>
                <Field label="Provider" htmlFor="wb-prov">
                  <Select id="wb-prov">
                    <option>Claude · Sonnet</option>
                    <option>Gemini · Pro</option>
                    <option>Codex · High</option>
                  </Select>
                </Field>
                <Field label="Validation example" error="Branch already exists on origin.">
                  <Input invalid value="main" />
                </Field>
                <Field label="Prompt">
                  <Textarea placeholder="Describe what the agent should build…" />
                </Field>
              </CardBody>
            </Card>

            <Card>
              <CardHeader>Navigation, Switches &amp; Telemetry</CardHeader>
              <CardBody>
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: "12px" }}>
                  <div>
                    <div class="ui-label">Auto-merge green PRs</div>
                    <div class="ui-hint">Merges automatically once checks and reviews pass.</div>
                  </div>
                  <Switch checked={switchOn} onChange={setSwitchOn} label="Auto-merge green PRs" />
                </div>
                <SegmentedControl
                  label="Theme mode"
                  value={segVal}
                  options={[
                    { value: "auto", label: "Auto" },
                    { value: "light", label: "Light" },
                    { value: "dark", label: "Dark" },
                  ]}
                  onChange={setSegVal}
                />
                <Meter value={34} tone="ok" label="Healthy load" />
                <Meter value={78} tone="beam" label="Warm load" />
                <Meter value={94} tone="err" label="Hot load" />
              </CardBody>
            </Card>
          </div>
        )}

        {section === "domain" && (
          <div class="wb-grid">
            <Card tone="beam">
              <CardHeader end={<Badge tone="beam">Multi-select</Badge>}>OptionGrid (Ask Card)</CardHeader>
              <CardBody>
                <OptionGrid options={ASK_OPTIONS} selected={multiChoice} multi onSelect={toggleMulti} />
              </CardBody>
              <CardFooter>
                <span class="ui-hint">Selected: {multiChoice.join(", ") || "none"}</span>
              </CardFooter>
            </Card>

            <ActionCard
              kind="command"
              tone={runState === "ok" ? "ok" : runState === "running" ? "info" : "beam"}
              header="Run on host-a"
              headerEnd={<span class="ui-hint">Run integration checks</span>}
              footer={
                <ActionRow
                  inline
                  actions={[
                    {
                      id: "run",
                      kind: runState === "ok" ? "secondary" : "primary",
                      label: runState === "running" ? "Running…" : runState === "ok" ? "Run again" : "Run command",
                      loading: runState === "running",
                      onClick: runCmd,
                    },
                    { id: "copy", kind: "copy", text: "nix develop --command make test" },
                  ]}
                  trailing={
                    runState === "ok" ? (
                      <span style={{ marginLeft: "auto" }}>
                        <Badge tone="ok" mono>Exit 0 · 0.8s</Badge>
                      </span>
                    ) : undefined
                  }
                />
              }
            >
              <CodeWell>
                nix develop --command make test
                <span class={runState !== "idle" ? `ui-code-prog ${runState}` : "ui-code-prog"} aria-hidden="true" />
              </CodeWell>
            </ActionCard>

            <Card>
              <CardHeader>Callouts &amp; CodeWell</CardHeader>
              <CardBody>
                <Callout tone="info" title="Worktree isolated">Changes stay off your main checkout until merged.</Callout>
                <Callout tone="beam" title="Waiting for your press">Sensitive production promotion requires explicit confirmation.</Callout>
                <Callout tone="err" title="Check failed" action={<Button size="xs" variant="danger">Retry</Button>}>
                  layout.e2e.mjs failed on viewport 390×844.
                </Callout>
                <CodeWell>{`import { Button, Card, ThemePicker } from "./ui/index.ts";`}</CodeWell>
              </CardBody>
            </Card>

            <Card>
              <CardHeader>StageTrack &amp; Bubbles</CardHeader>
              <CardBody>
                <StageTrack
                  steps={[
                    { id: "1", label: "WORK", state: "done" },
                    { id: "2", label: "CI", state: "fail" },
                    { id: "3", label: "REVIEW", state: "pending" },
                    { id: "4", label: "LIVE", state: "pending" },
                  ]}
                />
                <div class="ui-bubble owner">Can we make buttons feel crisp across every skin?</div>
                <div class="ui-bubble agent">Done — every component reads the same <code>--ui-*</code> token contract.</div>
              </CardBody>
            </Card>
          </div>
        )}
      </div>
    </div>
  );
}

const el = document.getElementById("app");
if (el) render(<Workbench />, el);
