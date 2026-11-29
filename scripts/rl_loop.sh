#!/usr/bin/env bash
# Live RL loop for one GPU: serve and collect, then train, then repeat.
#
#   1. start llama-server (Docker) with the latest LoRA adapter, if any
#   2. queue an RL job: the learner (llm-<persona>@v<N>) samples candidate
#      decisions that playouts score; with an adapter loaded, an
#      llm-<persona>@base seat plays the untrained model in the same games
#   3. wait for the job (a tideworker must be running, pointed at PORT)
#   4. stop the server to free the GPU and run the GRPO trainer -> v<N+1>
#
# Usage (from the repo root, TIDE_DB exported, a worker running):
#   scripts/rl_loop.sh
# Settings come from the environment; the defaults are below.
set -euo pipefail

ITERS=${ITERS:-5}                 # train this many new versions
GAMES=${GAMES:-12}                # games per collection round
PERSONA=${PERSONA:-strategist}    # the learner's persona
GROUP=${GROUP:-4}                 # candidates per decision
ROLLOUTS=${ROLLOUTS:-4}           # playouts per candidate
ARCHIVE=${ARCHIVE:-}              # tuned archive name in the database (optional)
PORT=${PORT:-8081}
SLOTS=${SLOTS:-4}                 # llama-server parallel slots (candidates are sampled in parallel)
CTX=${CTX:-32768}                 # total context, split across slots (8k each at 4 slots)
EFFORT=${EFFORT:-low}
IMAGE=${IMAGE:-ghcr.io/ggml-org/llama.cpp:server-cuda}
MODEL=${MODEL:-ggml-org/gpt-oss-20b-GGUF}
ADAPTERS=${ADAPTERS:-$PWD/adapters}
# Model download cache shared with the container. Both llama.cpp's own cache
# and the Hugging Face cache point here, whichever this llama-server uses for
# -hf, so the 12 GB model is downloaded once, not on every start.
CACHE=${CACHE:-$HOME/.cache/llama.cpp}
PYTHON=${PYTHON:-python3}         # a Python with torch + unsloth + peft (+ psycopg)
export CONVERT_PYTHON=${CONVERT_PYTHON:-python3}  # a separate Python with llama.cpp's requirements, for GGUF export
LLAMA_CPP=${LLAMA_CPP:-$HOME/llama.cpp}
TRAIN_ARGS=${TRAIN_ARGS:-}        # extra grpo_train.py flags
: "${TIDE_DB:?export TIDE_DB first}"

mkdir -p "$ADAPTERS" "$CACHE"
psqlq() { psql "$TIDE_DB" -qtAX -c "$1"; }

start_server() {
  local v=$1 lora=()
  [ "$v" -gt 0 ] && lora=(--lora "/adapters/v$v.gguf")
  docker rm -f tide-llm >/dev/null 2>&1 || true
  docker run -d --name tide-llm --gpus all -p "127.0.0.1:$PORT:8080" \
    -v "$CACHE:/cache" -e LLAMA_CACHE=/cache -e HF_HOME=/cache/hf -v "$ADAPTERS:/adapters:ro" \
    "$IMAGE" -hf "$MODEL" --jinja -ngl 99 -fa on -c "$CTX" -np "$SLOTS" --host 0.0.0.0 --port 8080 \
    --chat-template-kwargs "{\"reasoning_effort\":\"$EFFORT\"}" "${lora[@]}" >/dev/null
  echo "waiting for llama-server (v$v)..."
  until curl -sf "http://127.0.0.1:$PORT/v1/models" >/dev/null; do
    if ! docker ps -q -f name=tide-llm | grep -q .; then
      docker logs --tail 30 tide-llm; echo "llama-server exited" >&2; exit 1
    fi
    sleep 5
  done
}

stop_server() { docker stop tide-llm >/dev/null 2>&1 || true; }
trap stop_server EXIT

for ((i = 1; i <= ITERS; i++)); do
  V=$(psqlq "SELECT coalesce(max(version), 0) FROM adapters")
  echo "=== round $i/$ITERS: collecting with v$V"
  if [ "$V" -gt 0 ] && [ ! -f "$ADAPTERS/v$V.gguf" ]; then
    echo "missing $ADAPTERS/v$V.gguf (convert the adapter, see grpo_train.py)" >&2; exit 1
  fi
  start_server "$V"

  seats="\"llm-$PERSONA@v$V\",\"dip-strategist\",\"dip-opportunist\",\"dip-loyal\",\"dip-paranoid\""
  lora=false
  if [ "$V" -gt 0 ]; then seats="$seats,\"llm-$PERSONA@base\""; lora=true; fi
  archive=""
  [ -n "$ARCHIVE" ] && archive=",\"archive\":\"$ARCHIVE\""
  seed=$(( (i * 7919 + V * 104729) % 1000000 ))
  params="{\"seats\":[$seats],\"games\":$GAMES,\"seed\":$seed,\"rl\":{\"group\":$GROUP,\"rollouts\":$ROLLOUTS},\"rl_version\":\"v$V\",\"lora\":$lora,\"reflect\":true$archive}"
  job=$(psqlq "INSERT INTO jobs (label, params) VALUES ('rl round v$V', '$params') RETURNING id")
  echo "queued job $job; a tideworker picks it up"
  while :; do
    st=$(psqlq "SELECT status || ' ' || games_done FROM jobs WHERE id = $job")
    case "$st" in
      done*) echo "job $job done"; break ;;
      failed*|cancelled*) echo "job $job $st: $(psqlq "SELECT error FROM jobs WHERE id = $job")" >&2; exit 1 ;;
    esac
    printf '\r  %s/%s games' "${st#* }" "$GAMES"
    sleep 20
  done

  stop_server
  echo "training v$((V + 1))..."
  "$PYTHON" python/rl/grpo_train.py --adapters "$ADAPTERS" --llama-cpp "$LLAMA_CPP" $TRAIN_ARGS
done
echo "done: $(psqlq "SELECT max(version) FROM adapters") adapter versions"
