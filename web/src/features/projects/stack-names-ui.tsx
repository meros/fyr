// V0.stack-explains-itself: the names a stack's commands use for the projects' folders. One component for `Save as
// stack` and the Stacks editor in Settings, on desktop and phone. Folded: an owner with no command never needs it.
// It stands below the command fields, so opening by itself while the owner types moves nothing they type in (U26).

import { useId, useState } from "preact/hooks";
import type { Project } from "../../state/types/project.ts";
import { Disclosure } from "../../ui/Disclosure.tsx";
import { cx } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { ProjectIcon } from "./project-ui.tsx";
import { findProject, recordOf } from "./projects.ts";
import { MAX_STACK_ENV_SLUG, envVarName, stackNamesOpen, stackNameProblems, type StackProject } from "./stacks.ts";

export function StackNames({
  items,
  projects,
  hasCommand,
  disabled,
  onChange,
}: {
  items: readonly StackProject[];
  projects: Project[];
  /** a Try or Rollback command is typed */
  hasCommand: boolean;
  disabled?: boolean;
  onChange(next: StackProject[]): void;
}) {
  const { phone } = useFront();
  const uid = useId();
  const [pressed, setPressed] = useState<boolean | null>(null);
  const problems = stackNameProblems(items);
  const bad = problems.some(Boolean);
  const open = stackNamesOpen(bad, hasCommand, pressed);

  const rename = (idx: number, raw: string) => {
    setPressed(true); // the field stays while the owner types in it, also when the last error goes
    const envSlug = raw.toUpperCase().replace(/[^A-Z0-9_]/g, "");
    onChange(items.map((it, i) => (i === idx ? { ...it, envSlug } : it)));
  };

  if (!items.length) return null;
  return (
    <Disclosure
      class={cx("stk-nms", phone && "phone")}
      open={open}
      // An error is never hidden: the fold does not close while a name is wrong.
      onToggle={(next) => !bad && setPressed(next)}
      summary={
        <span class="stk-nms-s">
          <b>Folder names for the commands</b>
          <span>How a Try or Rollback command finds each project.</span>
        </span>
      }
    >
      <ul class="stk-nms-l">
        {items.map((it, idx) => {
          const pr = recordOf(projects, it.projectId) ?? findProject(projects, it.projectId);
          const name = pr?.name ?? it.projectId;
          const problem = problems[idx];
          const errId = `${uid}-e${idx}`;
          return (
            <li key={it.projectId}>
              <span class="stk-nm-p">
                <ProjectIcon project={pr} name={name} size={18} />
                <b class="ell">{name}</b>
              </span>
              <input
                class="mono stk-nm-in"
                value={it.envSlug}
                maxLength={MAX_STACK_ENV_SLUG}
                disabled={disabled}
                autocapitalize="characters"
                autocomplete="off"
                spellcheck={false}
                aria-label={`Folder name for ${name}`}
                aria-invalid={!!problem}
                aria-describedby={problem ? errId : undefined}
                onInput={(e) => rename(idx, (e.target as HTMLInputElement).value)}
              />
              {problem && (
                <span class="stk-nm-e" id={errId} role="alert">
                  {problem}
                </span>
              )}
              <span class="stk-nm-d">
                <code>${envVarName(it.envSlug.trim())}</code> is the combined copy of {name}, or its normal folder when nothing changed there.
              </span>
            </li>
          );
        })}
      </ul>
      <p class="stk-nm-more">
        Also set: <code>$FYR_WS_CACHE_DIR</code>, a folder for build files that is kept between tries; <code>$FYR_WS_MANIFEST</code>, a file that lists the
        projects, their folders and branches; <code>$FYR_WS_ID</code> and <code>$FYR_WS_TITLE</code>, which workspace it is.
      </p>
    </Disclosure>
  );
}
