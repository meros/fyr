// V0.board-view: a change's targets in the words the owner knows. An agent names a target as kind:name
// ("repo:github.com/acme/deploy"); the card shows the project whose git origin it is, else owner/name.

import type { Project } from "../../state/types/project.ts";

/** A git remote as host/owner/name, lower case: https, ssh and scp forms and a trailing .git are one repo. */
export function repoKey(remote: string): string {
  return remote
    .trim()
    .replace(/^[a-z+]+:\/\//i, "")
    .replace(/^[^@/]+@/, "")
    .replace(/^([^/:]+):(?!\d)/, "$1/")
    .replace(/\.git$/i, "")
    .replace(/\/+$/, "")
    .toLowerCase();
}

/** One target as the card shows it. A repo is its project's name when the project's origin is that repo, else
 *  owner/name; any other target keeps its own words. */
export function targetLabel(target: string, project?: Pick<Project, "name" | "repo">): string {
  const m = /^repo:(.+)$/.exec(target);
  if (!m) return target;
  const key = repoKey(m[1]);
  if (project?.repo && repoKey(project.repo) === key) return project.name;
  const parts = key.split("/");
  return parts.length >= 3 ? parts.slice(-2).join("/") : key;
}
