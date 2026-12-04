#!/usr/bin/env bash
# Scenario-start PPO experiment (docs/SCENARIO-START.md): control (ordinary
# self-play) against treatment (10% of games start from replay-verified
# mid-game positions), same start networks, reward, PPO settings and
# opponent schedule. A smoke run first (500 games per arm) must show real
# updates and no failed restores; then 50,000 games per arm, benchmarked at
# equal games and equal wall time; outputs go to the data/scenario-exp
# branch. Needs Postgres ($TIDE_DB) and no other training worker running.
#
#   bash scripts/scenario-exp.sh
#   FROM=16000 ANCHORS=9000,15105 bash scripts/scenario-exp.sh
set -euo pipefail

FROM="${FROM:-15105}"
ANCHORS="${ANCHORS:-9000}"
GAMES="${GAMES:-50000}"
PAIRS="${PAIRS:-500}"
SOURCES="${SOURCES:-1000}"
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi

echo "== clean build (from a fresh worktree of HEAD, so the revision isn't +dirty)"
rm -rf /tmp/tide-scenario-build
git worktree add --detach /tmp/tide-scenario-build HEAD >/dev/null
(cd /tmp/tide-scenario-build && go build -o /tmp/tideworker-scenario ./cmd/tideworker)
git worktree remove --force /tmp/tide-scenario-build
{
  echo "head: $(git rev-parse HEAD)"
  echo "go: $(go version)"
  echo "date: $(date -u +%FT%TZ)"
  echo "settings: FROM=$FROM ANCHORS=$ANCHORS GAMES=$GAMES PAIRS=$PAIRS SOURCES=$SOURCES"
  echo "binary: $(go version -m /tmp/tideworker-scenario | grep -E 'vcs\.(revision|modified)' | tr -s '\t ' ' ' | paste -sd ' ')"
  echo "working tree (git status --porcelain --untracked-files=all):"
  git status --porcelain --untracked-files=all
} > scenario-provenance.txt
cat scenario-provenance.txt

echo "== smoke run: 500 games per arm"
/tmp/tideworker-scenario -experiment scenario=0,0.1 -exp-from "$FROM" -exp-games 500 \
  -exp-scenario-sources 50 -bench-pairs 50 -exp-out scenario-smoke.json 2>&1 | tee scenario-smoke.log
fail() { echo "smoke run: $1 — stopping before the full run (see scenario-smoke.json)" >&2; exit 1; }
grep -q '"failed":' scenario-smoke.json && fail "an arm failed"
grep -qE '"scenario_restore_failed": [1-9]' scenario-smoke.json && fail "a scenario restore failed"
grep -qE '"rejected": [1-9]' scenario-smoke.json && fail "a pool scenario failed its replay check"
grep -qE '"scenario_games": [1-9]' scenario-smoke.json || fail "the treatment played no scenario games"
[ "$(grep -cE '"updates": [1-9]' scenario-smoke.json)" -ge 2 ] || fail "an arm made no updates"

echo "== full run: $GAMES games per arm"
/tmp/tideworker-scenario -experiment scenario=0,0.1 -exp-from "$FROM" -exp-games "$GAMES" \
  -exp-scenario-sources "$SOURCES" -bench-pairs "$PAIRS" -exp-anchors "$ANCHORS" \
  -exp-out scenario-exp.json 2>&1 | tee scenario-exp.log

echo "== push outputs to data/scenario-exp"
gzip -kf scenario-smoke.log scenario-exp.log
git checkout -B data/scenario-exp
git add -f scenario-provenance.txt scenario-smoke.json scenario-smoke.log.gz scenario-exp.json scenario-exp.log.gz
git commit -m "v$FROM scenario-start experiment"
git push -u origin data/scenario-exp
git checkout "$start_branch"
echo "done: outputs on data/scenario-exp"
