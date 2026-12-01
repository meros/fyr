#!/usr/bin/env bash
# A local merge queue (V0.merge-queue): test many open PRs in one gate run instead of one runner job each.
#
#   scripts/merge-queue.sh [-n] <pr>...     # e.g. scripts/merge-queue.sh 796 801 807
#
# It builds a merge train, the branch mq/train-<first pr>: origin/main with each PR's head merged in the order given.
# A PR that conflicts with main or with the PRs before it is left out and named, and its thread rebases it. It then
# checks the train quickly (go build, go vet, gofmt, the web typecheck) and runs the PR gate on it, the same steps as
# pr.yml and scripts/ci-local.sh (make test-ci, the Nix packages, gitleaks over origin/main..train), under the same
# one-gate-at-a-time lock. When the gate passes, it posts the commit status local/test=success on each PR's head,
# provided the head is still the one it tested. Fyr reads that as the PR's CI (V0.ci-superseded-checks, V0.merge-queue),
# so the merge asks open on every PR of the train at once, and a PR's own queued or cancelled runner job no longer holds
# it. The merges stay the owner's (or auto-merge's), one PR at a time; merged in the train's order, main ends on the
# tree the gate tested.
#
# FYR_MQ_HOST=<ssh host> runs the gate on that host (in ~/.cache/fyr-mq there) instead of here: a host with the Nix
# store and Chrome, and spare cores. -n builds and checks the train but runs no gate and posts nothing.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

dry=0
if [ "${1:-}" = -n ]; then dry=1; shift; fi
[ $# -gt 0 ] || { sed -n '2,4p' "$0" >&2; exit 2; }

repo=$(gh repo view --json nameWithOwner -q .nameWithOwner)
train=mq/train-$1
wt="$(git rev-parse --git-common-dir)/mq-worktree"
heads="$(git rev-parse --git-common-dir)/mq-${1}.heads"

# A PR whose base is not main (a stacked PR) would merge into its parent's branch, not main, so the train's status
# would not hold for what lands: it is left out until its thread retargets it to main (V0.merge-queue (4)).
bases=$(gh pr list --state open --limit 200 --json number,baseRefName -q '.[] | "\(.number) \(.baseRefName)"')
keep=()
for n in "$@"; do
	base=$(awk -v n="$n" '$1 == n {print $2}' <<<"$bases")
	if [ "$base" = main ]; then
		keep+=("$n")
	else
		why="not an open PR"
		[ -z "$base" ] || why="its base is $base, not main; retarget it to main"
		echo "merge-queue: left out #$n: $why"
	fi
done
[ ${#keep[@]} -gt 0 ] || { echo "merge-queue: no PR to test" >&2; exit 1; }
set -- "${keep[@]}"

git fetch -q origin main
for n in "$@"; do git fetch -q origin "+pull/$n/head:refs/mq/pr-$n"; done
[ -d "$wt" ] || git worktree add -q --detach "$wt" origin/main
cd "$wt"
git reset -q --hard
git checkout -q -B "$train" origin/main
main=$(git rev-parse origin/main)
# Fyr reads this line, and the status names it, so a green counts only while main is still this commit (V0.fresh-ci).
echo "merge-queue: main $main"

: >"$heads"
left=()
for n in "$@"; do
	if git merge -q --no-ff --no-edit -m "train: merge #$n" "refs/mq/pr-$n" >/dev/null 2>&1; then
		echo "$n $(git rev-parse "refs/mq/pr-$n")" >>"$heads"
	else
		git merge --abort
		left+=("$n")
	fi
done
[ ${#left[@]} -eq 0 ] || echo "merge-queue: left out (conflict; rebase on main after this train): ${left[*]/#/#}"
[ -s "$heads" ] || { echo "merge-queue: no PR merged cleanly" >&2; exit 1; }
echo "merge-queue: train $train = main + $(awk '{printf "#%s ", $1}' "$heads")"

nix develop --command bash -c 'go build ./... && go vet ./... && test -z "$(gofmt -l $(git ls-files "*.go"))" &&
	cd web && npm ci --no-audit --no-fund --silent && npm run -s typecheck'
echo "merge-queue: quick checks passed"
[ "$dry" -eq 0 ] || exit 0

git push -q -f origin "$train"
sha=$(git rev-parse HEAD)
# The browser tests need google-chrome on PATH. The runner's service has it on its own PATH (its NixOS module), and an
# ssh shell on that host may not: borrow it from the runner unit.
gate='set -e; command -v google-chrome >/dev/null || PATH="$(systemctl show "github-runner-*" -p Environment 2>/dev/null |
	grep -o "/nix/store/[^:]*google-chrome/bin" | head -1):$PATH"; command -v google-chrome >/dev/null ||
	{ echo "merge-queue: no google-chrome on this host" >&2; exit 2; }
	git fetch -q origin main '"$train"' && git checkout -q --detach '"$sha"' &&
	nix develop --command make test-ci && nix build .#fyr .#fyr-desktop --no-link &&
	nix shell --inputs-from . nixpkgs#gitleaks -c gitleaks git --config .gitleaks.toml --redact --log-opts=origin/main..'"$sha"' .'
log=$(mktemp -t fyr-merge-queue.XXXXXX.log)
started=$(date +%s)
set +e
if [ -n "${FYR_MQ_HOST:-}" ]; then
	ssh -o BatchMode=yes "$FYR_MQ_HOST" 'd=$HOME/.cache/fyr-mq; mkdir -p $d; cd $d; [ -d fyr ] || git clone -q '"https://github.com/$repo"' fyr; cd fyr; '"$gate" 2>&1 | tee "$log"
	rc=${PIPESTATUS[0]}
else
	# One gate at a time on this host, the lock scripts/ci-local.sh holds (V0.fix-flakes).
	lock="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/fyr-ci-local.lock"
	(exec 9>>"$lock"; flock 9; bash -c "$gate" 9>&-) 2>&1 | tee "$log"
	rc=${PIPESTATUS[0]}
fi
set -e
took=$(($(date +%s) - started))
if [ "$rc" -ne 0 ]; then
	echo "merge-queue: the gate FAILED on the train (exit $rc); log $log. No status posted. Bisect by running a shorter train." >&2
	exit "$rc"
fi

prs=$(awk '{printf "#%s ", $1}' "$heads")
while read -r n h; do
	now=$(gh pr view "$n" --json headRefOid -q .headRefOid)
	if [ "$now" != "$h" ]; then
		echo "merge-queue: #$n moved to $now after the train took $h; no status, it goes into the next train"
		continue
	fi
	gh api -X POST "repos/$repo/statuses/$h" -f state=success -f context=local/test \
		-f description="passed in merge train ${sha:0:12} on main ${main:0:12} (${took}s): ${prs% }" >/dev/null
	echo "merge-queue: local/test=success on #$n ($h)"
	sleep 1 # serialize writes (content-creation limits)
done <"$heads"
echo "merge-queue: merge in this order: ${prs% }"
