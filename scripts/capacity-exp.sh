#!/usr/bin/env bash
# Capacity experiment (docs/CAPACITY.md): policy heads at the production
# width 32 (control) against the same networks widened exactly to 64 hidden
# units (treatment; new units start with zero output weights, so the policy
# is unchanged at the start), both from v20525, three paired training seeds
# (21, 22, 23), 50,000 games per run. Everything else is production: critic
# (width 32), learning rate 0.003, PPO settings, league, reward. Steps:
#   1. clean build with the commit embedded, and provenance;
#   2. pin v20525, v29403 and v32565, and set production back to v20525;
#   3. preflight: no earlier job used these training seeds; smoke run (500
#      games per arm, one seed): every anchor loads, both arms update, actor
#      widths 32 and 64 with critics at 32, the new units learned, no
#      non-finite training signal, the build has a revision;
#   4. the full run: 6 x 50,000 games; head-to-heads on 5,000 map pairs,
#      anchors and the start on 1,000;
#   5. production back to v20525 (every arm's end is pinned);
#   6. outputs pushed to data/capacity-exp.
# Needs Postgres ($TIDE_DB) and no other training worker or heavy load.
#
#   bash scripts/capacity-exp.sh
#   FIRST_SEED=24 SEEDS=2 bash scripts/capacity-exp.sh   # the confirmation, only after a passed screen
set -euo pipefail

FROM="${FROM:-20525}"
ANCHORS="${ANCHORS:-15105,13229,9000,11073}"
GAMES="${GAMES:-50000}"
SEEDS="${SEEDS:-3}"
FIRST_SEED="${FIRST_SEED:-21}"
WIDTHS="${WIDTHS:-32,64}"
PAIRS="${PAIRS:-1000}"
H2H_PAIRS="${H2H_PAIRS:-5000}"
PIN="${PIN:-20525,29403,32565}"
BRANCH="data/capacity-exp"
if [ "$FIRST_SEED" != 21 ]; then BRANCH="data/capacity-exp-seed$FIRST_SEED"; fi
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi
commit="$(git rev-parse HEAD)"

echo "== clean build of $commit (fresh worktree; the commit is embedded)"
rm -rf /tmp/tide-capacity-build
git worktree add --detach /tmp/tide-capacity-build HEAD >/dev/null
(cd /tmp/tide-capacity-build && go build -ldflags "-X tidebound/arena.BuildCommit=$commit" -o /tmp/tideworker-capacity ./cmd/tideworker)
git worktree remove --force /tmp/tide-capacity-build
tw=/tmp/tideworker-capacity
cmd=("$tw" -experiment "width=$WIDTHS" -exp-from "$FROM" -exp-anchors "$ANCHORS" -exp-first-seed "$FIRST_SEED")
{
  echo "head: $commit"
  echo "go: $(go version)"
  echo "date: $(date -u +%FT%TZ)"
  echo "cpus: $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo unknown)"
  echo "settings: FROM=$FROM WIDTHS=$WIDTHS ANCHORS=$ANCHORS GAMES=$GAMES SEEDS=$SEEDS FIRST_SEED=$FIRST_SEED PAIRS=$PAIRS H2H_PAIRS=$H2H_PAIRS"
  echo "command: ${cmd[*]} -exp-seeds $SEEDS -exp-games $GAMES -bench-pairs $PAIRS -exp-h2h-pairs $H2H_PAIRS -exp-out capacity-exp.json"
  echo "tracked changes (git status --porcelain --untracked-files=no): none (checked)"
  echo "untracked files: $(git status --porcelain --untracked-files=all | grep -c '^??' || true)"
} > capacity-provenance.txt
cat capacity-provenance.txt

echo "== pin $PIN; production back to v$FROM (the training lock refuses this while another worker trains)"
for v in ${PIN//,/ }; do "$tw" -pin "$v" 2>&1 | tee -a capacity-provenance.txt; done
"$tw" -rollback-to "$FROM" 2>&1 | tee -a capacity-provenance.txt

echo "== preflight: training seeds $FIRST_SEED..$((FIRST_SEED + SEEDS - 1)) unused by earlier jobs"
if command -v psql >/dev/null; then
  seeds=""
  for ((k = FIRST_SEED; k < FIRST_SEED + SEEDS; k++)); do seeds="$seeds${seeds:+,}$((1000003 * k))"; done
  used="$(psql "${TIDE_DB:-postgres://tide@127.0.0.1:5432/tidebound}" -At -c \
    "SELECT count(*) FROM jobs WHERE (params->>'seed')::bigint IN ($seeds) AND (params->>'games')::int > 500")"  # smoke runs (500 games) aside
  echo "earlier jobs with these seeds: $used" | tee -a capacity-provenance.txt
  [ "$used" = 0 ] || { echo "training seeds already used; choose FIRST_SEED again" >&2; exit 1; }
else
  echo "(psql not installed; seed preflight skipped)" | tee -a capacity-provenance.txt
fi

echo "== smoke run: 500 games per arm, one seed (also loads every anchor)"
"${cmd[@]}" -exp-seeds 1 -exp-games 500 -bench-pairs 20 -exp-h2h-pairs 20 -exp-out capacity-smoke.json 2>&1 | tee capacity-smoke.log
fail() { echo "smoke run: $1 — stopping before the full run (see capacity-smoke.json)" >&2; exit 1; }
[ -s capacity-smoke.json ] || fail "no report was written"
grep -q '"failed":' capacity-smoke.json && fail "an arm failed"
grep -q '"code_revision": "unknown"' capacity-smoke.json && fail "the build has no code revision"
[ "$(grep -cE '"updates": [1-9]' capacity-smoke.json)" -ge 2 ] || fail "an arm made no updates"
grep -q '"actor_width": 32' capacity-smoke.json || fail "no control arm at width 32"
grep -q '"actor_width": 64' capacity-smoke.json || fail "no treatment arm at width 64"
[ "$(grep -c '"critic_width": 32' capacity-smoke.json)" -eq 2 ] || fail "a critic isn't at width 32"
grep -qE '"tactics/capacity_new_update": [0-9.e-]*[1-9]' capacity-smoke.json || fail "the new tactics units didn't learn"
grep -qE '"diplomacy/capacity_new_update": [0-9.e-]*[1-9]' capacity-smoke.json || fail "the new diplomacy units didn't learn"
grep -qE '"tactics/capacity_new_in_update": [0-9.e-]*[1-9]' capacity-smoke.json || fail "the new units' input weights never moved"
grep -qE '"non_finite_signals": [1-9]' capacity-smoke.json && fail "non-finite training signals"
grep -q '"LR": 0.003' capacity-smoke.json || fail "not at the production rate 0.003"

echo "== full run: $SEEDS seeds x 2 arms x $GAMES games"
"${cmd[@]}" -exp-seeds "$SEEDS" -exp-games "$GAMES" -bench-pairs "$PAIRS" -exp-h2h-pairs "$H2H_PAIRS" -exp-out capacity-exp.json 2>&1 | tee capacity-exp.log

echo "== production back to v$FROM (every arm's end is pinned)"
"$tw" -rollback-to "$FROM" 2>&1 | tee -a capacity-exp.log

echo "== push outputs to $BRANCH"
gzip -kf capacity-smoke.log capacity-exp.log
git checkout -B "$BRANCH"
git add -f capacity-provenance.txt capacity-smoke.json capacity-smoke.log.gz capacity-exp.json capacity-exp.log.gz
git commit -m "v$FROM capacity experiment, training seeds $FIRST_SEED+"
git push -u origin "$BRANCH"
git checkout "$start_branch"
echo "done: outputs on $BRANCH"
