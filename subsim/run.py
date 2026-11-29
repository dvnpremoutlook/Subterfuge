"""Batch runner.

  python -m subsim.run --games 100 --bots greedy,greedy,greedy,random --out results.csv
  python -m subsim.run --games 1 --seed 7 --replay replay.jsonl --render final.png
"""
from __future__ import annotations

import argparse
import csv
import json
import os
import sys
import time
from collections import Counter
from concurrent.futures import ProcessPoolExecutor

from .bots import GreedyBot, PassiveBot, RandomBot
from .config import Config
from .engine import Game

BOTS = {"greedy": GreedyBot, "random": RandomBot, "passive": PassiveBot,
        "greedy-aggro": lambda: GreedyBot(aggression=1.0, margin=2, drill_at=10),
        "greedy-miner": lambda: GreedyBot(aggression=0.3, drill_at=6, reserve=15)}


def play(args):
    seed, bot_names, cfg_over, replay_every = args
    cfg = Config(**cfg_over)
    g = Game([BOTS[b]() for b in bot_names], seed=seed, cfg=cfg, names=bot_names,
             snapshot_every_h=replay_every)
    r = g.run()
    row = {"seed": seed, "winner": r.winner,
           "winner_bot": bot_names[r.winner] if r.winner is not None else "",
           "reason": r.reason, "hours": r.hours,
           "captures": sum(1 for e in r.events if e["type"] == "capture"),
           "eliminations": sum(1 for e in r.events if e["type"] == "eliminated")}
    for p in r.neptunium:
        row[f"np_{p}"] = r.neptunium[p]
        row[f"outposts_{p}"] = r.outposts[p]
    return row, g


def main(argv=None):
    ap = argparse.ArgumentParser(description="Headless Subterfuge-style simulator")
    ap.add_argument("--games", type=int, default=20)
    ap.add_argument("--seed", type=int, default=0, help="first seed")
    ap.add_argument("--bots", default="greedy,greedy,greedy,greedy,random,random",
                    help=f"comma list from: {', '.join(BOTS)}")
    ap.add_argument("--out", help="CSV of per-game results")
    ap.add_argument("--replay", help="JSONL snapshots + events (first game only)")
    ap.add_argument("--replay-every", type=float, default=1.0, help="hours between snapshots")
    ap.add_argument("--render", help="PNG of the final map (first game only, needs matplotlib)")
    ap.add_argument("--set", action="append", default=[], metavar="KEY=VALUE",
                    help="override a Config field, e.g. --set sub_speed=1.5")
    ap.add_argument("--workers", type=int, default=os.cpu_count() or 1)
    a = ap.parse_args(argv)

    bot_names = a.bots.split(",")
    cfg_over = {}
    for kv in a.set:
        k, v = kv.split("=", 1)
        cfg_over[k] = json.loads(v) if v[:1] in "[{\"0123456789-tf" else v
        if isinstance(cfg_over[k], list):
            cfg_over[k] = tuple(cfg_over[k])

    t0 = time.time()
    jobs = [(a.seed + i, bot_names, cfg_over,
             a.replay_every if (i == 0 and a.replay) else None) for i in range(a.games)]
    rows = []
    first_game = None
    if a.workers > 1 and a.games > 1:
        first_row, first_game = play(jobs[0])
        rows.append(first_row)
        with ProcessPoolExecutor(a.workers) as ex:
            for row, _ in ex.map(play, jobs[1:]):
                rows.append(row)
    else:
        for j in jobs:
            row, g = play(j)
            rows.append(row)
            first_game = first_game or g

    if a.out:
        keys = sorted({k for r in rows for k in r}, key=lambda k: (k.startswith(("np_", "outposts_")), k))
        with open(a.out, "w", newline="") as f:
            w = csv.DictWriter(f, keys)
            w.writeheader()
            w.writerows(rows)
    if a.replay and first_game:
        with open(a.replay, "w") as f:
            f.write(json.dumps({"meta": {"seed": first_game.seed, "W": first_game.W,
                                         "H": first_game.H, "bots": bot_names}}) + "\n")
            for s in first_game.snapshots:
                f.write(json.dumps({"snapshot": s}) + "\n")
            for e in first_game.events:
                f.write(json.dumps({"event": e}) + "\n")
    if a.render and first_game:
        from .render import render
        render(first_game, a.render)

    dt = time.time() - t0
    wins = Counter(r["winner_bot"] or "none" for r in rows)
    reasons = Counter(r["reason"] for r in rows)
    seats = Counter(bot_names)
    print(f"{len(rows)} games in {dt:.1f}s  ({dt / len(rows):.2f}s/game)")
    print("avg length: %.1f h" % (sum(r["hours"] for r in rows) / len(rows)))
    print("end reasons:", dict(reasons))
    print("wins by bot type (win rate per seat):")
    for b, n in seats.items():
        print(f"  {b:14s} {wins.get(b, 0):4d} wins   {wins.get(b, 0) / (len(rows) * n):.1%} per seat")
    return rows


if __name__ == "__main__":
    sys.exit(0 if main() is not None else 1)
