// Decision 0049 (Pillar 5.1): repo-level Auto-merge rules (moved from the retired Automation page to Projects
// and ProjectEditor → Agents & Policy). Each host keeps its own list; a thread's merge ask is judged by the host
// the thread runs on.

import { useEffect, useState } from "preact/hooks";
import { repoKey, sortRepos, type AutoMergeRepo } from "../features/changes/automerge.ts";
import { Empty, Group, LoadError, Row, SaveField, Skeleton, Switch } from "./settings-rows.tsx";

export interface AutoMergeProps {
  hostName: string;
  label: string;
  repos: AutoMergeRepo[] | null;
  reposErr: string | null;
  loadRepos(): Promise<void>;
  runRepo(repo: string, on: boolean): Promise<string | null>;
  /** Compact heading/footer when embedded inside ProjectEditor → Agents & Policy */
  inProject?: boolean;
}

export function AutoMergeGroup({ hostName, label, repos: rawRepos, reposErr, loadRepos, runRepo, inProject }: AutoMergeProps) {
  const [repoErr, setRepoErr] = useState<{ repo: string; text: string } | null>(null);
  const [q, setQ] = useState("");

  if (rawRepos === null && reposErr) {
    return <LoadError text={reposErr} onRetry={() => void loadRepos()} />;
  }
  if (rawRepos === null) {
    return <Skeleton rows={2} label="Loading auto-merge rules" />;
  }

  const repos = sortRepos(rawRepos);
  const shown = q.trim() ? repos.filter((r) => r.repo.includes(q.trim().toLowerCase())) : repos;

  return (
    <Group
      title="Auto-merge"
      label="Auto-merge"
      foot={inProject ? "Repo-level rule on this host: in a repo that is on, an agent's merge ask merges once checks pass on that head." : "In a repo that is on, an agent's merge ask merges once the checks pass on the head it asked for."}
      how={hostName ? `This list is for threads that run on ${label}; a thread on another host follows that host's list.` : undefined}
    >
      {repos.length > 8 && (
        <div class="sr srch">
          <input class="pq" type="search" placeholder={`Search ${repos.length} repos`} aria-label="Search repos" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
        </div>
      )}
      {!repos.length && (
        <Empty text={hostName ? `No repos on ${label} yet: no thread there has a pull request. A repo shows here once one does, or add it below.` : "No repos yet. A repo shows here once a thread has a pull request in it, or add it below."} />
      )}
      {shown.map((r) => (
        <Row
          key={r.repo}
          label
          title={r.repo}
          mono
          error={repoErr?.repo === r.repo ? repoErr.text : null}
          end={<AutoMergeSwitch repo={r.repo} on={r.on} run={runRepo} onError={(e) => setRepoErr(e ? { repo: r.repo, text: e } : null)} />}
        />
      ))}
      <RepoAdd run={runRepo} />
    </Group>
  );
}

function AutoMergeSwitch({ repo, on, run, onError }: { repo: string; on: boolean; run(repo: string, on: boolean): Promise<string | null>; onError(e: string | null): void }) {
  const [pending, setPending] = useState<boolean | null>(null);
  useEffect(() => setPending(null), [on]);
  return (
    <Switch
      on={pending ?? on}
      disabled={pending !== null}
      label={`Auto-merge ${repo}`}
      onChange={async (v) => {
        setPending(v);
        onError(null);
        const e = await run(repo, v);
        setPending(null);
        onError(e);
      }}
    />
  );
}

function RepoAdd({ run }: { run(repo: string, on: boolean): Promise<string | null> }) {
  const [err, setErr] = useState<string | null>(null);
  return (
    <Row error={err} class="fieldrow">
      <SaveField value="" label="Repo to add" placeholder="owner/repo" mono clears alwaysButton button="Add" onError={setErr} check={(v) => (repoKey(v) ? null : "Write it as owner/repo.")} onSave={(v) => run(repoKey(v), true)} />
    </Row>
  );
}
