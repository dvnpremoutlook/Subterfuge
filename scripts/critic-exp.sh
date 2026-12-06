#!/usr/bin/env bash
# Critic experiment (docs/CRITIC.md): the existing critic (control) against
# the existing critic plus a residual state critic (treatment), both from
# v20525, three paired training seeds (11, 12, 13), 50,000 games per run.
# Everything else is production: actor, learning rate 0.003, PPO settings,
# league, reward. Steps:
#   1. clean build with the commit embedded, and provenance;
#   2. pin v20525, v29403 and v32565, and set production back to v20525;
#   3. smoke run (500 games per arm, one seed): every anchor loads, both
#      arms update, the treatment has a residual critic and the control
#      none, no non-finite training signal, the build has a revision;
#   4. the full run: 6 x 50,000 games; head-to-heads on 5,000 map pairs,
#      anchors and the start on 1,000;
#   5. production back to v20525 (every arm's end is pinned);
#   6. outputs pushed to data/critic-exp.
# Needs Postgres ($TIDE_DB) and no other training worker or heavy load.
#
#   bash scripts/critic-exp.sh
#   FIRST_SEED=14 SEEDS=2 bash scripts/critic-exp.sh   # the confirmation, only after a passed screen
set -euo pipefail

FROM="${FROM:-20525}"
ANCHORS="${ANCHORS:-15105,13229,9000,11073}"
GAMES="${GAMES:-50000}"
SEEDS="${SEEDS:-3}"
FIRST_SEED="${FIRST_SEED:-11}"
PAIRS="${PAIRS:-1000}"
H2H_PAIRS="${H2H_PAIRS:-5000}"
PIN="${PIN:-20525,29403,32565}"
BRANCH="data/critic-exp"
if [ "$FIRST_SEED" != 11 ]; then BRANCH="data/critic-exp-seed$FIRST_SEED"; fi
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi
commit="$(git rev-parse HEAD)"

echo "== clean build of $commit (fresh worktree; the commit is embedded)"
rm -rf /tmp/tide-critic-build
git worktree add --detach /tmp/tide-critic-build HEAD >/dev/null
(cd /tmp/tide-critic-build && go build -ldflags "-X tidebound/arena.BuildCommit=$commit" -o /tmp/tideworker-critic ./cmd/tideworker)
git worktree remove --force /tmp/tide-critic-build
tw=/tmp/tideworker-critic
cmd=("$tw" -experiment "critic=base,residual" -exp-from "$FROM" -exp-anchors "$ANCHORS" -exp-first-seed "$FIRST_SEED")
{
  echo "head: $commit"
  echo "go: $(go version)"
  echo "date: $(date -u +%FT%TZ)"
  echo "cpus: $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo unknown)"
  echo "settings: FROM=$FROM ANCHORS=$ANCHORS GAMES=$GAMES SEEDS=$SEEDS FIRST_SEED=$FIRST_SEED PAIRS=$PAIRS H2H_PAIRS=$H2H_PAIRS"
  echo "command: ${cmd[*]} -exp-seeds $SEEDS -exp-games $GAMES -bench-pairs $PAIRS -exp-h2h-pairs $H2H_PAIRS -exp-out critic-exp.json"
  echo "tracked changes (git status --porcelain --untracked-files=no): none (checked)"
  echo "untracked files: $(git status --porcelain --untracked-files=all | grep -c '^??' || true)"
} > critic-provenance.txt
cat critic-provenance.txt

echo "== pin $PIN; production back to v$FROM (the training lock refuses this while another worker trains)"
for v in ${PIN//,/ }; do "$tw" -pin "$v" 2>&1 | tee -a critic-provenance.txt; done
"$tw" -rollback-to "$FROM" 2>&1 | tee -a critic-provenance.txt

echo "== smoke run: 500 games per arm, one seed (also loads every anchor)"
"${cmd[@]}" -exp-seeds 1 -exp-games 500 -bench-pairs 20 -exp-h2h-pairs 20 -exp-out critic-smoke.json 2>&1 | tee critic-smoke.log
fail() { echo "smoke run: $1 — stopping before the full run (see critic-smoke.json)" >&2; exit 1; }
[ -s critic-smoke.json ] || fail "no report was written"
grep -q '"failed":' critic-smoke.json && fail "an arm failed"
grep -q '"code_revision": "unknown"' critic-smoke.json && fail "the build has no code revision"
[ "$(grep -cE '"updates": [1-9]' critic-smoke.json)" -ge 2 ] || fail "an arm made no updates"
[ "$(grep -c '"residual_critic": true' critic-smoke.json)" -eq 1 ] || fail "not exactly one residual arm"
[ "$(grep -c '"tactics/res_grad_norm"' critic-smoke.json)" -ge 1 ] || fail "the residual critic didn't learn"
[ "$(grep -c '"diplomacy/res_grad_norm"' critic-smoke.json)" -ge 1 ] || fail "the diplomacy residual didn't learn"
grep -qE '"non_finite_signals": [1-9]' critic-smoke.json && fail "non-finite training signals"
grep -q '"LR": 0.003' critic-smoke.json || fail "not at the production rate 0.003"

echo "== full run: $SEEDS seeds x 2 arms x $GAMES games"
"${cmd[@]}" -exp-seeds "$SEEDS" -exp-games "$GAMES" -bench-pairs "$PAIRS" -exp-h2h-pairs "$H2H_PAIRS" -exp-out critic-exp.json 2>&1 | tee critic-exp.log

echo "== production back to v$FROM (every arm's end is pinned)"
"$tw" -rollback-to "$FROM" 2>&1 | tee -a critic-exp.log

echo "== push outputs to $BRANCH"
gzip -kf critic-smoke.log critic-exp.log
git checkout -B "$BRANCH"
git add -f critic-provenance.txt critic-smoke.json critic-smoke.log.gz critic-exp.json critic-exp.log.gz
git commit -m "v$FROM critic experiment, training seeds $FIRST_SEED+"
git push -u origin "$BRANCH"
git checkout "$start_branch"
echo "done: outputs on $BRANCH"
