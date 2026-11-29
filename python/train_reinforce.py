"""Train a linear re-ranker for the tactical policy with REINFORCE (numpy only).

The policy proposes candidate attacks; this model learns which to take.
Weights are written as JSON that the Go side loads with -ranker, giving a
"ranked" seat in tidesim and tideworker jobs.

    python3 python/train_reinforce.py --episodes 2000 --out ranker.json
    go run ./cmd/tidesim -ranker ranker.json -bots ranked,greedy,greedy-aggro,greedy-miner,greedy,random

This is the smallest learner that closes the loop. For a stronger one, keep
tidegym and replace the linear scorer with a small torch network and PPO;
the candidate features are the same.
"""
import argparse
import json
import os
import sys

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from tidegym import TideEnv  # noqa: E402

DEFAULT_SEATS = ["greedy", "greedy-aggro", "greedy-miner", "greedy", "random"]


def softmax(z):
    z = z - z.max()
    e = np.exp(z)
    return e / e.sum()


def init_weights(n, names):
    """Start close to the heuristic: prefer the policy's own ranking, attack rather than idle."""
    w = np.zeros(n)
    w[names.index("heuristic_rank/k")] = -3.0
    w[names.index("noop")] = -1.0
    return w


def run_episode(env, w, seed, seats, rng, temp, greedy=False):
    obs = env.reset(seed, seats)
    grads, steps = np.zeros_like(w), 0
    while not obs["done"]:
        X = np.asarray(obs["cands"], dtype=float)
        p = softmax(X @ w / temp)
        a = int(p.argmax()) if greedy else int(rng.choice(len(p), p=p))
        grads += (X[a] - p @ X) / temp  # gradient of log pi(a)
        steps += 1
        obs = env.step(a)
    return obs["reward"], obs.get("winner") == obs["seat"], grads, steps


def evaluate(env, w, seeds, seats):
    rng = np.random.default_rng(0)
    rs, wins = [], 0
    for s in seeds:
        r, won, _, _ = run_episode(env, w, s, seats, rng, 1.0, greedy=True)
        rs.append(r)
        wins += won
    return float(np.mean(rs)), wins / len(seeds)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--episodes", type=int, default=1000)
    ap.add_argument("--lr", type=float, default=0.5)
    ap.add_argument("--temp", type=float, default=1.0)
    ap.add_argument("--seats", default=",".join(DEFAULT_SEATS))
    ap.add_argument("--archive", default=None)
    ap.add_argument("--eval-every", type=int, default=200)
    ap.add_argument("--eval-games", type=int, default=40)
    ap.add_argument("--out", default="ranker.json")
    ap.add_argument("--seed", type=int, default=1)
    args = ap.parse_args()

    seats = args.seats.split(",")
    env = TideEnv(archive=args.archive)
    names = env.features
    w = init_weights(len(names), names)
    rng = np.random.default_rng(args.seed)
    eval_seeds = list(range(10_000_000, 10_000_000 + args.eval_games))
    base, base_wr = evaluate(env, w, eval_seeds, seats)
    print(f"start: eval reward {base:.3f}, win rate {base_wr:.2f}")
    best, best_w = base, w.copy()
    baseline, recent = None, []
    for ep in range(1, args.episodes + 1):
        r, won, g, steps = run_episode(env, w, args.seed * 1_000_003 + ep, seats, rng, args.temp)
        baseline = r if baseline is None else 0.98 * baseline + 0.02 * r
        if steps:
            w += args.lr * (r - baseline) * g / np.sqrt(steps)
        recent.append(r)
        if ep % args.eval_every == 0 or ep == args.episodes:
            ev, wr = evaluate(env, w, eval_seeds, seats)
            mark = ""
            if ev > best:
                best, best_w, mark = ev, w.copy(), "  (best)"
            print(f"ep {ep:5d}  train {np.mean(recent):.3f}  eval reward {ev:.3f}  win rate {wr:.2f}{mark}")
            recent = []
    with open(args.out, "w") as f:
        json.dump({"features": names, "weights": best_w.tolist(), "eval_reward": best,
                   "start_eval_reward": base, "seats": seats}, f, indent=1)
    print(f"wrote {args.out} (eval reward {best:.3f} vs {base:.3f} at start)")
    env.close()


if __name__ == "__main__":
    main()
