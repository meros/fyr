#!/usr/bin/env bash
# testcache.sh <name> <input>... -- <command>...: runs the command unless it passed before with the same inputs, as
# `go test` caches a package's result (V0.make-test-speed). make test runs the web checks and the e2e tests through it;
# make test-ci, the gate, never does. An input is
#   a directory     every file under it (node_modules left out), by path and content;
#   a file          its path and content;
#   go              every Go file of the checkout and go.mod, go.sum (tracked or not, not ignored);
#   cmd:<command>   what the command prints (a tool's version: `cmd:node --version`);
#   env:<NAME>      the variable's value.
# A pass leaves a stamp named by the hash in ~/.cache/fyr/make-test (XDG_CACHE_HOME); a failure leaves none. NOCACHE=1
# runs the command whatever the stamps say. Stamps older than 14 days are removed.
set -euo pipefail

name=$1
shift
inputs=()
while [ $# -gt 0 ] && [ "$1" != "--" ]; do
	inputs+=("$1")
	shift
done
[ "${1:-}" = "--" ] || {
	echo "testcache: usage: testcache.sh <name> <input>... -- <command>..." >&2
	exit 2
}
shift

if [ "${NOCACHE:-}" = 1 ]; then
	exec "$@"
fi

dir=${XDG_CACHE_HOME:-$HOME/.cache}/fyr/make-test
key=$(
	{
		printf 'name %s\ncommand' "$name"
		printf ' %q' "$@"
		printf '\n'
		for in in "${inputs[@]}"; do
			case $in in
			cmd:*) printf '%s => ' "$in" && sh -c "${in#cmd:}" 2>&1 ;;
			env:*) v=${in#env:} && printf '%s=%s\n' "$v" "${!v:-}" ;;
			go) git ls-files -co --exclude-standard -- '*.go' go.mod go.sum | sort | xargs -r -d '\n' sha256sum ;;
			*)
				if [ -d "$in" ]; then
					find "$in" -name node_modules -prune -o -type f -print | LC_ALL=C sort | xargs -r -d '\n' sha256sum
				elif [ -e "$in" ]; then
					sha256sum "$in"
				else
					echo "testcache: no input $in" >&2
					exit 2
				fi
				;;
			esac
		done
	} | sha256sum | cut -c1-32
)
stamp=$dir/$name-$key

if [ -e "$stamp" ]; then
	echo "$name: passed before with these inputs (cached; NOCACHE=1 runs it)"
	exit 0
fi
"$@"
mkdir -p "$dir"
touch "$stamp"
find "$dir" -type f -mtime +14 -delete 2>/dev/null || true
