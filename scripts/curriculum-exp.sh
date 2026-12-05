#!/usr/bin/env bash
# Opponent-curriculum experiment (docs/CURRICULUM.md): control (production
# league) against treatment (half of the past-opponent seats from frozen
# v9000 and v11073, the other half recent snapshots), both from v16703, same
# current-network seats, reward and PPO settings. A smoke run first (500
# games per arm) must load every anchor, train both arms and give the
# treatment fixed-opponent seats; then 50,000 games per arm, benchmarked
# against the start, held-out anchors (15105, 13229) and the fixed archive,
# at equal games and equal wall time. Outputs go to the
# data/curriculum-exp branch. Needs Postgres ($TIDE_DB) and no other
# training worker running.
#
#   bash scripts/curriculum-exp.sh
#   FIXED=9000+11073 HELD_OUT=15105,13229 bash scripts/curriculum-exp.sh
set -euo pipefail

FROM="${FROM:-16703}"
FIXED="${FIXED:-9000+11073}"
HELD_OUT="${HELD_OUT:-15105,13229}"
GAMES="${GAMES:-50000}"
PAIRS="${PAIRS:-500}"
DB="${TIDE_DB:-postgres://tide@127.0.0.1:5432/tidebound}"
ANCHORS="$HELD_OUT,${FIXED//+/,}"
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi
commit="$(git rev-parse HEAD)"

echo "== clean build of $commit (fresh worktree; the commit is embedded)"
rm -rf /tmp/tide-curriculum-build
git worktree add --detach /tmp/tide-curriculum-build HEAD >/dev/null
(cd /tmp/tide-curriculum-build && go build -ldflags "-X tidebound/arena.BuildCommit=$commit" -o /tmp/tideworker-curriculum ./cmd/tideworker)
git worktree remove --force /tmp/tide-curriculum-build
{
  echo "head: $commit"
  echo "go: $(go version)"
  echo "date: $(date -u +%FT%TZ)"
  echo "settings: FROM=$FROM FIXED=$FIXED HELD_OUT=$HELD_OUT GAMES=$GAMES PAIRS=$PAIRS"
  echo "command: tideworker -experiment fixed=none,$FIXED -exp-from $FROM -exp-games $GAMES -bench-pairs $PAIRS -exp-anchors $ANCHORS -exp-out curriculum-exp.json"
  echo "tracked changes (git status --porcelain --untracked-files=no): none (checked)"
  echo "untracked files: $(git status --porcelain --untracked-files=all | grep -c '^??' || true)"
} > curriculum-provenance.txt
echo "== earlier fixed-opponent experiments in the database (preflight, for reference)"
if command -v psql >/dev/null; then
  psql "$DB" -At -c "SELECT j.id, j.status, j.label, j.games_done, b.a || ' vs ' || b.b, round((b.data->>'share')::numeric, 3), round((b.data->>'diff')::numeric, 3)
    FROM jobs j LEFT JOIN benchmarks b ON b.job_id = j.id WHERE j.label LIKE 'experiment: fixed%' ORDER BY j.id, b.id" \
    | tee curriculum-earlier.txt || echo "(query failed)" | tee curriculum-earlier.txt
else
  echo "(psql not installed; skipped)" | tee curriculum-earlier.txt
fi
cat curriculum-provenance.txt

echo "== smoke run: 500 games per arm (also loads every anchor)"
/tmp/tideworker-curriculum -experiment "fixed=none,$FIXED" -exp-from "$FROM" -exp-games 500 \
  -bench-pairs 20 -exp-anchors "$ANCHORS" -exp-out curriculum-smoke.json 2>&1 | tee curriculum-smoke.log
fail() { echo "smoke run: $1 — stopping before the full run (see curriculum-smoke.json)" >&2; exit 1; }
[ -s curriculum-smoke.json ] || fail "no report was written"
grep -q '"failed":' curriculum-smoke.json && fail "an arm failed"
grep -q '"code_revision": "unknown"' curriculum-smoke.json && fail "the build has no code revision"
[ "$(grep -cE '"updates": [1-9]' curriculum-smoke.json)" -ge 2 ] || fail "an arm made no updates"
grep -qE '"fixed 0": [1-9]' curriculum-smoke.json || fail "the treatment played no fixed-opponent seats"

echo "== full run: $GAMES games per arm"
/tmp/tideworker-curriculum -experiment "fixed=none,$FIXED" -exp-from "$FROM" -exp-games "$GAMES" \
  -bench-pairs "$PAIRS" -exp-anchors "$ANCHORS" -exp-out curriculum-exp.json 2>&1 | tee curriculum-exp.log

echo "== push outputs to data/curriculum-exp"
gzip -kf curriculum-smoke.log curriculum-exp.log
git checkout -B data/curriculum-exp
git add -f curriculum-provenance.txt curriculum-earlier.txt curriculum-smoke.json curriculum-smoke.log.gz \
  curriculum-exp.json curriculum-exp.log.gz
git commit -m "v$FROM opponent-curriculum experiment"
git push -u origin data/curriculum-exp
git checkout "$start_branch"
echo "done: outputs on data/curriculum-exp"
