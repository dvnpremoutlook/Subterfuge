#!/usr/bin/env bash
# Learning-rate experiment (docs/LEARNING-RATE.md): control (production
# learning rate) against treatment (2x, every agent's tactics and diplomacy
# trainers, policy and value heads alike), both from v20525, same seats,
# league, reward and PPO settings. A smoke run first (500 games per arm)
# must load every anchor, train both arms, record a build revision and show
# the treatment's rate at exactly twice the control's; then 50,000 games
# per arm, benchmarked against the start and the anchors at equal games and
# equal wall time. Outputs go to the data/lr-exp branch. Needs Postgres
# ($TIDE_DB) and no other training worker (or other heavy load) running.
#
#   bash scripts/lr-exp.sh
#   SEED=2 PAIRS=5000 bash scripts/lr-exp.sh   # the confirmation: an independent training seed,
#                                              # fresh benchmark seeds, outputs on data/lr-exp-seed2
#   MULT=1,1.5 PAIRS=500 bash scripts/lr-exp.sh
set -euo pipefail

FROM="${FROM:-20525}"
MULT="${MULT:-1,2}"
ANCHORS="${ANCHORS:-15105,13229,9000,11073}"
GAMES="${GAMES:-50000}"
PAIRS="${PAIRS:-1000}"
SEED="${SEED:-1}"
BRANCH="data/lr-exp"
if [ "$SEED" != 1 ]; then BRANCH="data/lr-exp-seed$SEED"; fi
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi
commit="$(git rev-parse HEAD)"

echo "== clean build of $commit (fresh worktree; the commit is embedded)"
rm -rf /tmp/tide-lr-build
git worktree add --detach /tmp/tide-lr-build HEAD >/dev/null
(cd /tmp/tide-lr-build && go build -ldflags "-X tidebound/arena.BuildCommit=$commit" -o /tmp/tideworker-lr ./cmd/tideworker)
git worktree remove --force /tmp/tide-lr-build
cmd=(/tmp/tideworker-lr -experiment "lr_multiplier=$MULT" -exp-from "$FROM" -exp-anchors "$ANCHORS" -exp-first-seed "$SEED")
{
  echo "head: $commit"
  echo "go: $(go version)"
  echo "date: $(date -u +%FT%TZ)"
  echo "cpus: $(getconf _NPROCESSORS_ONLN 2>/dev/null || echo unknown)"
  echo "settings: FROM=$FROM MULT=$MULT ANCHORS=$ANCHORS GAMES=$GAMES PAIRS=$PAIRS SEED=$SEED"
  echo "command: ${cmd[*]} -exp-games $GAMES -bench-pairs $PAIRS -exp-out lr-exp.json"
  echo "tracked changes (git status --porcelain --untracked-files=no): none (checked)"
  echo "untracked files: $(git status --porcelain --untracked-files=all | grep -c '^??' || true)"
} > lr-provenance.txt
cat lr-provenance.txt

echo "== smoke run: 500 games per arm (also loads every anchor)"
"${cmd[@]}" -exp-games 500 -bench-pairs 20 -exp-out lr-smoke.json 2>&1 | tee lr-smoke.log
fail() { echo "smoke run: $1 — stopping before the full run (see lr-smoke.json)" >&2; exit 1; }
[ -s lr-smoke.json ] || fail "no report was written"
grep -q '"failed":' lr-smoke.json && fail "an arm failed"
grep -q '"code_revision": "unknown"' lr-smoke.json && fail "the build has no code revision"
[ "$(grep -cE '"updates": [1-9]' lr-smoke.json)" -ge 2 ] || fail "an arm made no updates"
grep -q '"LR": 0.003' lr-smoke.json || fail "the control isn't at the production rate 0.003"
if [ "$MULT" = "1,2" ]; then
  grep -q '"LR": 0.006' lr-smoke.json || fail "the treatment isn't at 0.006"
fi

echo "== full run: $GAMES games per arm"
"${cmd[@]}" -exp-games "$GAMES" -bench-pairs "$PAIRS" -exp-out lr-exp.json 2>&1 | tee lr-exp.log

echo "== push outputs to $BRANCH"
gzip -kf lr-smoke.log lr-exp.log
git checkout -B "$BRANCH"
git add -f lr-provenance.txt lr-smoke.json lr-smoke.log.gz lr-exp.json lr-exp.log.gz
git commit -m "v$FROM learning-rate experiment, training seed $SEED"
git push -u origin "$BRANCH"
git checkout "$start_branch"
echo "done: outputs on $BRANCH"
