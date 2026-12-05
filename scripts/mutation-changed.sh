#!/usr/bin/env bash
# Mutation-tests only the lines changed since a git ref (default origin/main):
# Go through gremlins --diff, frontend TS/Svelte through Stryker's
# `--mutate file:start-end`. The pre-push hook runs this; `make mutation`
# runs everything.
#
#   scripts/mutation-changed.sh [base-ref]
set -euo pipefail

base="${1:-origin/main}"
cd "$(git rev-parse --show-toplevel)"
status=0
echo "── Changes since $(git rev-parse --short "$(git merge-base "$base" HEAD)") (from $base) up to $(git rev-parse --short HEAD):"
git diff --merge-base --stat "$base" -- api frontend/src | tail -n 1 | sed 's/^/     /'

# ── Go ────────────────────────────────────────────────────────────────────────
# Same files the full run mutates (see api/.gremlins.yaml).
go_changed=$(git diff --merge-base --name-only "$base" -- api \
	| grep '\.go$' | grep -v '_test\.go$' | grep -vE '^api/(testhelper|cmd)/' || true)
if [ -n "$go_changed" ]; then
	echo "── Go: mutating changed lines in"
	sed 's/^/     /' <<<"$go_changed"
	# gremlins runs `git diff` inside api/ but names mutants by module-relative
	# path (handlers/x.go); diff.relative makes git print paths the same way,
	# otherwise nothing matches and no mutant runs. (An empty diff would make
	# gremlins mutate everything, hence the check above.)
	#
	# Report only: the efficacy floor holds for the full run (mutation.yml), not
	# for a handful of changed lines, where one equivalent mutant (which gremlins
	# can't mark, unlike Stryker) would fail the push. Survivors are listed, and
	# in CI they go to the job summary.
	log=$(mktemp)
	GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=diff.relative GIT_CONFIG_VALUE_0=true \
		make --no-print-directory mutation-api \
		MUTATION_ARGS="--diff $base --threshold-efficacy 0 --threshold-mcover 0" 2>&1 | tee "$log" || status=1
	survivors=$(grep -aE '^ *(LIVED|NOT COVERED)' "$log" || true)
	if [ -n "$survivors" ]; then
		echo "── Go: survivors in changed lines (check each: kill it, or confirm it's equivalent)"
		sed 's/^/     /' <<<"$survivors"
		if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
			{ echo "### Go mutants that survived in changed lines"; echo '```'; echo "$survivors"; echo '```'; } >>"$GITHUB_STEP_SUMMARY"
		fi
	fi
	rm -f "$log"
else
	echo "── Go: no changed source files"
fi

# ── Frontend ──────────────────────────────────────────────────────────────────
# Changed line ranges as Stryker mutate entries (src/lib/x.ts:12-30), for the
# same files stryker.config.mjs mutates.
ranges=$(git diff --merge-base -U0 "$base" -- frontend/src | awk '
	/^\+\+\+ / { f = ($2 == "/dev/null") ? "" : substr($2, 3); next }
	/^@@ / {
		if (f !~ /^frontend\/src\/.*\.(ts|svelte)$/ || f ~ /\.test\.ts$|\.d\.ts$|^frontend\/src\/tests\/|\/Toast\.svelte$/) next
		split(substr($3, 2), a, ",")
		n = (2 in a) ? a[2] : 1
		if (n > 0) print substr(f, 10) ":" a[1] "-" (a[1] + n - 1)
	}')
if [ -n "$ranges" ]; then
	echo "── Frontend: mutating changed lines in"
	sed 's/^/     /' <<<"$ranges"
	(cd frontend && ./node_modules/.bin/stryker run --mutate "$(paste -sd, <<<"$ranges")") || status=1
else
	echo "── Frontend: no changed source lines"
fi

exit $status
