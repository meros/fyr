// Decision 0049 Pillar 4: One composable ActionCard primitive (built on ui/Card) and generalized ActionRow
// for all owner action surfaces across Desktop and Phone: Thread Dock (Decisions + DockRun), inline RunCard,
// NextSteps compact run cards, and ChangeCard (NeedLine + OfferBar).
import { Fragment, type ComponentChildren, type RefObject } from "preact";
import { useState } from "preact/hooks";
import type { RuleOfferText } from "../features/thread/approval.ts";
import { ChangeLine } from "../features/thread/decline-ui.tsx";
import { GITHUB_CHECK, GITHUB_CHECK_DESC, GITHUB_CHECKING, GITHUB_MERGE, type GitHubMerge } from "../features/changes/workflow-scope.ts";
import { useGitHubMergeRefresh } from "../features/changes/workflow-scope-ui.tsx";
import { Badge, Kbd } from "./Badge.tsx";
import { Button, IconButton, type ButtonVariant } from "./Button.tsx";
import { Card, CardFooter, CardHeader, CodeWell } from "./Card.tsx";
import { CopyButton } from "./CopyButton.tsx";
import { cx, type SurfaceElevation, type Tone } from "./cx.ts";
import { useFront } from "../app/front.ts";

export type ActionCardKind = "question" | "approval" | "merge" | "command";

const CHEV_UP = (
  <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M4 10l4-4 4 4" />
  </svg>
);

const CHEV_DOWN = (
  <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M4 6l4 4 4-4" />
  </svg>
);

// ---- RuleOfferBox (V0.approval-rule-suggest) ----

export interface ActionRuleOffer {
  offer: RuleOfferText;
  onRule(key: string, accept: boolean): unknown;
}

/** Suggested approval rule box rendered inside approval ActionCards/ActionRows on desktop and phone.
 *  Never steals focus (SPEC U26); touch-sized on phone (44 px buttons). */
export function RuleOfferBox({ offer, onRule }: ActionRuleOffer) {
  const { phone } = useFront();
  const [busy, setBusy] = useState<{ key: string; accept: boolean } | null>(null);
  const pending = busy && busy.key === offer.key ? busy : null;
  const press = async (accept: boolean) => {
    if (pending) return;
    setBusy({ key: offer.key, accept });
    try {
      await onRule(offer.key, accept);
    } finally {
      setBusy(null);
    }
  };
  // Touch size on phone (no hover, thumb target); desktop keeps compact xs buttons.
  const size = phone ? "md" : "xs";
  return (
    <div class={cx("rule-offer", phone && "m-rule-offer")} role="group" aria-label="Suggested approval rule">
      <div class="ro-head">
        You allowed <code>{offer.words}</code>
        {offer.outside ? " outside the sandbox" : ""} {offer.allows} times in a row. Add this line to the project's approval rules?
      </div>
      <CodeWell class="ro-line">{offer.rule}</CodeWell>
      <div class="ro-acts">
        <Button size={size} variant="default" loading={pending?.accept === true} disabled={!!pending} onClick={() => void press(true)}>
          Add rule
        </Button>
        <Button size={size} variant="ghost" loading={pending?.accept === false} disabled={!!pending} onClick={() => void press(false)}>
          Not this
        </Button>
      </div>
    </div>
  );
}

// ---- ActionRow ----

export type ActionButtonKind = "primary" | "secondary" | "danger" | "ghost";

export interface ActionButtonItem {
  id: string;
  kind?: ActionButtonKind;
  label: ComponentChildren;
  /** Tooltip on desktop; explanatory note under the row on phone (for non-primary choices). */
  desc?: string;
  /** Explicit tooltip override (falls back to desc). */
  title?: string;
  /** Keyboard hint shown on desktop only (omitted on phone). */
  kbd?: string;
  loading?: boolean;
  disabled?: boolean;
  pressed?: boolean;
  expanded?: boolean;
  class?: string;
  dataChoice?: string;
  dataDefault?: boolean;
  /** V0.round: the digit that presses it in a round, where the keys click the card's own buttons */
  dataKey?: string;
  onClick(): void;
}

export interface ActionCopyItem {
  id: string;
  kind: "copy";
  text: string;
  label?: string;
  copiedLabel?: string;
  disabled?: boolean;
  class?: string;
}

export type ActionItem = ActionButtonItem | ActionCopyItem;

export interface ActionChangeLine {
  value: string;
  busy?: boolean;
  class?: string;
  onInput(value: string): void;
  onSend(): void;
  onCancel(): void;
}

export interface ActionRowProps {
  actions?: readonly ActionItem[];
  /** Convenience copy button appended to the row when no inline `kind: "copy"` action is supplied. */
  copy?: string | Omit<ActionCopyItem, "id" | "kind">;
  /** GitHub-only merge (V0.workflow-scope + V0.github-merge-recheck): renders Merge on GitHub + Check now. */
  githubMerge?: GitHubMerge | null;
  /** Callback for `change.refresh` when Check now or return-to-Fyr refresh fires. */
  onRefresh?(change: string): void;
  /** Inline Change… decline-reason input rendered under the action row when open. */
  changeLine?: ActionChangeLine | null;
  /** Optional suggested approval-rule box rendered directly above the buttons. */
  ruleOffer?: ActionRuleOffer | null;
  /** Disables action buttons while a submission is in flight. */
  busy?: boolean;
  /** Inline mode (e.g. ChangeCard NeedLine inside Callout inline): renders controls as direct flex siblings without outer wrapper divs. */
  inline?: boolean;
  /** The phone layout; the front's (useFront) when left out. The conversation's run cards (runcard-ui.tsx) pass false:
   *  they draw the desktop row on both fronts. */
  phone?: boolean;
  /** Optional elements rendered before the buttons in the row. */
  leading?: ComponentChildren;
  /** Optional elements rendered after the buttons in the row. */
  trailing?: ComponentChildren;
  /** Class on the outer container (non-inline mode). */
  class?: string;
  /** Class on the inner button row (non-inline mode). */
  rowClass?: string;
}

function variantFor(kind?: ActionButtonKind): ButtonVariant {
  if (kind === "danger") return "danger";
  if (kind === "primary") return "primary";
  if (kind === "ghost") return "ghost";
  return "default";
}

function lowerFirst(s: string): string {
  return s ? s[0].toLowerCase() + s.slice(1) : s;
}

/** Generalized action button row shared across Decision cards, Run cards, DockRun, and ChangeCard. */
export function ActionRow({
  actions = [],
  copy,
  githubMerge,
  onRefresh,
  changeLine,
  ruleOffer,
  busy = false,
  inline = false,
  phone: phoneProp,
  leading,
  trailing,
  class: className,
  rowClass,
}: ActionRowProps) {
  // Phone layout: omits desktop keyboard hints and renders secondary choice descriptions below the row.
  const front = useFront();
  const phone = phoneProp ?? front.phone;
  const { checking, onOpenGitHub, onCheckNow } = useGitHubMergeRefresh(githubMerge, onRefresh);
  const canCheck = !!githubMerge?.change && !!onRefresh;
  const hasInlineCopy = actions.some((a) => a.kind === "copy");
  const copySpec: Omit<ActionCopyItem, "id" | "kind"> | null =
    !hasInlineCopy && copy ? (typeof copy === "string" ? { text: copy } : copy) : null;

  const githubControls = githubMerge ? (
    <>
      <a
        class={cx("ui-btn primary sm btn sm p", inline ? "ghm" : "dec-gh ghm")}
        href={githubMerge.url}
        target="_blank"
        rel="noreferrer"
        title={githubMerge.why}
        onClick={onOpenGitHub}
        onAuxClick={(e) => {
          if (e.button === 1) onOpenGitHub();
        }}
      >
        {GITHUB_MERGE}
      </a>
      {canCheck && (
        <Button
          size="sm"
          loading={checking}
          class={cx("btn sm", inline ? "ghchk" : "dec-op dec-check ghchk")}
          data-action="check-github"
          title={GITHUB_CHECK_DESC}
          onClick={onCheckNow}
        >
          {inline ? (checking ? GITHUB_CHECKING : GITHUB_CHECK) : <span class="a">{checking ? GITHUB_CHECKING : GITHUB_CHECK}</span>}
        </Button>
      )}
      {inline && <span class="chnq ghwhy">{githubMerge.why}</span>}
    </>
  ) : null;

  const actionControls = (
    <>
      {actions.map((item) => {
        if (item.kind === "copy") {
          return (
            <CopyButton
              key={item.id}
              text={item.text}
              label={item.label}
              copiedLabel={item.copiedLabel}
              size="sm"
              disabled={item.disabled}
              class={cx("btn sm", item.class)}
            />
          );
        }
        const isPrimary = item.kind === "primary";
        const isDanger = item.kind === "danger";
        return (
          <Button
            key={item.id}
            variant={variantFor(item.kind)}
            size="sm"
            loading={item.loading}
            disabled={busy || item.disabled}
            pressed={item.pressed}
            class={cx("btn sm", isPrimary && "p", isDanger && "bad", item.class)}
            data-choice={item.dataChoice}
            data-key={item.dataKey}
            data-default={item.dataDefault ? "" : undefined}
            aria-expanded={item.expanded}
            title={item.title ?? (item.desc || undefined)}
            onClick={item.onClick}
          >
            {item.dataChoice ? <span class="a">{item.label}</span> : item.label}
            {!phone && item.kbd && <Kbd>{item.kbd}</Kbd>}
          </Button>
        );
      })}
      {copySpec && (
        <CopyButton
          text={copySpec.text}
          label={copySpec.label}
          copiedLabel={copySpec.copiedLabel}
          size="sm"
          disabled={copySpec.disabled}
          class={cx("btn sm", copySpec.class)}
        />
      )}
    </>
  );

  const changeLineEl = changeLine ? (
    <ChangeLine
      class={cx(inline && "chchgf", changeLine.class)}
      value={changeLine.value}
      busy={!!changeLine.busy}
      onInput={changeLine.onInput}
      onSend={changeLine.onSend}
      onCancel={changeLine.onCancel}
    />
  ) : null;

  if (inline) {
    return (
      <>
        {leading}
        {githubControls}
        {actionControls}
        {trailing}
        {changeLineEl}
      </>
    );
  }

  const notes =
    phone && !inline
      ? [
          ...(canCheck ? [{ label: GITHUB_CHECK, desc: GITHUB_CHECK_DESC }] : []),
          ...actions
            .filter((a): a is ActionButtonItem => a.kind !== "copy" && a.kind !== "primary" && !!a.desc)
            .map((a) => ({ label: typeof a.label === "string" ? a.label : a.id, desc: a.desc! })),
        ]
      : [];

  return (
    <>
      {ruleOffer && <RuleOfferBox offer={ruleOffer.offer} onRule={ruleOffer.onRule} />}
      <div class={cx("ui-ar", className)}>
        <div class={cx("ui-ar-row", rowClass)}>
          {leading}
          {githubControls}
          {actionControls}
          {trailing}
        </div>
        {githubMerge && <p class="dec-note">{githubMerge.why}</p>}
        {notes.length > 0 && (
          <p class="dec-note">
            {notes.map((c, i) => (
              <Fragment key={c.label}>
                {i > 0 && " "}
                <b>{c.label}:</b> {lowerFirst(c.desc)}
              </Fragment>
            ))}
          </p>
        )}
        {changeLineEl}
      </div>
    </>
  );
}

// ---- ActionCard ----

export interface ActionCardProps {
  kind: ActionCardKind;
  as?: "section" | "article" | "div";
  id?: string;
  tone?: Tone;
  elevation?: SurfaceElevation;
  /** Docked above the thread composer (desktop or phone). */
  docked?: boolean;
  /** Collapsible state for docked phone cards (or any collapsible ActionCard). */
  collapsed?: boolean;
  onCollapse?: () => void;
  collapseLabel?: string;
  /** Count of additional queued decisions/run requests shown as `+{more} more` on both fronts. */
  more?: number;
  /** Set true when the caller renders its own combined `more` indicator inside `headerEnd`. */
  hideMoreBadge?: boolean;
  icon?: ComponentChildren;
  header: ComponentChildren;
  headerEnd?: ComponentChildren;
  lead?: ComponentChildren;
  children?: ComponentChildren;
  /** Rendered inside the Card shell below the scrollable body (e.g. phone "↓ N more options" band). */
  bodyAfter?: ComponentChildren;
  footer?: ComponentChildren;
  class?: string;
  headerClass?: string;
  bodyClass?: string;
  footerClass?: string;
  bodyRef?: RefObject<HTMLDivElement | null>;
  onBodyScroll?: () => void;
  "aria-label"?: string;
  /** SPEC U26: marks surfaces holding owner work against background reload. */
  "data-fyr-busy"?: string;
  tabIndex?: number;
  onKeyDown?: (e: KeyboardEvent) => void;
  /** The phone layout; the front's (useFront) when left out. The conversation's run cards (runcard-ui.tsx) pass false:
   *  they draw the desktop card on both fronts. */
  phone?: boolean;
}

/** One composable card shell for every owner action surface across Desktop and Phone. */
export function ActionCard({
  kind,
  as = "div",
  id,
  tone = "beam",
  elevation,
  docked = false,
  collapsed = false,
  onCollapse,
  collapseLabel,
  more = 0,
  hideMoreBadge = false,
  icon,
  header,
  headerEnd,
  lead,
  children,
  bodyAfter,
  footer,
  class: className,
  headerClass,
  bodyClass,
  footerClass,
  bodyRef,
  onBodyScroll,
  "aria-label": ariaLabel,
  "data-fyr-busy": fyrBusy,
  tabIndex,
  onKeyDown,
  phone: phoneProp,
}: ActionCardProps) {
  // Phone layout: a 44 px collapse toggle and touch ergonomics.
  const front = useFront();
  const phone = phoneProp ?? front.phone;
  const resolvedElevation: SurfaceElevation = elevation ?? (docked ? "float" : "raised");
  return (
    <Card
      as={as}
      id={id}
      tone={tone}
      elevation={resolvedElevation}
      class={cx("ui-ac", docked && "ui-ac-dock", phone && "ui-ac-phone", collapsed && "collapsed", className)}
      aria-label={ariaLabel}
      data-fyr-busy={fyrBusy}
      data-action-kind={kind}
      tabIndex={tabIndex}
      onKeyDown={onKeyDown}
    >
      <CardHeader raw class={cx("ui-ac-h", headerClass)} onClick={onCollapse}>
        {icon}
        {header}
        {phone && onCollapse && <span class="sp" />}
        {more > 0 && !hideMoreBadge && (
          <Badge tone="beam" variant="soft" class="ml">
            +{more} more
          </Badge>
        )}
        {headerEnd}
        {onCollapse && (
          <IconButton
            variant="ghost"
            label={collapseLabel ?? (collapsed ? "Show the card" : "Show the conversation")}
            class={phone ? "b44" : "ui-ac-tog"}
            onClick={(e) => {
              e.stopPropagation();
              onCollapse();
            }}
          >
            {collapsed ? CHEV_UP : CHEV_DOWN}
          </IconButton>
        )}
      </CardHeader>
      {!collapsed && (
        <div ref={bodyRef} class={cx("ui-card-b ui-ac-b", bodyClass)} onScroll={onBodyScroll}>
          {lead}
          {children}
        </div>
      )}
      {!collapsed && bodyAfter}
      {!collapsed && footer && <CardFooter class={cx("ui-ac-f", footerClass)}>{footer}</CardFooter>}
    </Card>
  );
}
