#!/usr/bin/env bash
# Strategic continuation-value pilot on v15105 (docs/STRATEGIC-PILOT.md):
# smoke run, fidelity check, the 100-state pilot, analysis, then push the
# outputs to the data/cv-pilot branch. Read-only: trains nothing.
#
#   bash scripts/cv-pilot.sh            # networks 15105
#   NETWORKS=16000 bash scripts/cv-pilot.sh
set -euo pipefail

NETWORKS="${NETWORKS:-15105}"
cd "$(git rev-parse --show-toplevel)"
start_branch="$(git rev-parse --abbrev-ref HEAD)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "commit or stash your changes first (the build records the code revision)" >&2
  exit 1
fi

echo "== build"
go build -o /tmp/tidecv ./cmd/tidecv

echo "== smoke run: 10 states (stops by itself if any replay check fails)"
/tmp/tidecv run -networks "$NETWORKS" -states 10 -out cv-smoke.jsonl
/tmp/tidecv analyse -in cv-smoke.jsonl -out cv-smoke-analysis.json > cv-smoke-analysis.txt
cat cv-smoke-analysis.txt
for field in states_failing_replay invalid_continuations; do
  if ! grep -q "\"$field\": 0," cv-smoke-analysis.json; then
    echo "smoke run: $field is not 0 — stopping before the pilot (see cv-smoke-analysis.txt)" >&2
    exit 1
  fi
done

echo "== pilot: 100 states"
/tmp/tidecv run -networks "$NETWORKS" -states 100 -out cv-pilot.jsonl
/tmp/tidecv analyse -in cv-pilot.jsonl -out cv-pilot-analysis.json > cv-pilot-analysis.txt
cat cv-pilot-analysis.txt

echo "== push outputs to data/cv-pilot"
gzip -kf cv-smoke.jsonl cv-pilot.jsonl
git checkout -B data/cv-pilot
git add -f cv-smoke.jsonl.gz cv-smoke-analysis.json cv-smoke-analysis.txt \
  cv-pilot.jsonl.gz cv-pilot-analysis.json cv-pilot-analysis.txt
git commit -m "v$NETWORKS continuation-value pilot"
git push -u origin data/cv-pilot
git checkout "$start_branch"
echo "done: outputs on data/cv-pilot"
