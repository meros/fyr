#!/usr/bin/env bash
# gate-proof.sh <tree>: exits 0 when a PR's gate (pr.yml) passed on exactly this git tree, else 1 (V0.fast-to-installed).
# pr.yml ends by keeping an artifact named gate-<tree>. A tree names every file of the checkout, the tests and pr.yml
# itself included, so the same tree is the same gate on the same code. Anyone's fork can upload an artifact by that
# name from a workflow of its own, so only a run counts that is pr.yml's, for a pull request, on a branch of this
# repository, and green. Whatever cannot be read is no proof: the caller then runs the gate.
set -euo pipefail
tree=${1:?usage: gate-proof.sh <tree>}
repo=${GITHUB_REPOSITORY:-meros/fyr}

runs=$(gh api "repos/$repo/actions/artifacts?name=gate-$tree&per_page=20" --jq '.artifacts[]
	| select(.expired | not) | .workflow_run | select(.head_repository_id == .repository_id) | .id') || exit 1
for id in $runs; do
	run=$(gh api "repos/$repo/actions/runs/$id" --jq '[.path, .event, .conclusion] | join(" ")') || continue
	if [ "$run" = ".github/workflows/pr.yml pull_request success" ]; then
		echo "gate-proof: run $id passed the gate on tree $tree"
		exit 0
	fi
done
echo "gate-proof: no PR gate passed on tree $tree"
exit 1
