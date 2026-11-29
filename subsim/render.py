"""Static map render (optional, needs matplotlib)."""
from __future__ import annotations


def render(game, path: str):
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    colors = plt.get_cmap("tab10")
    marker = {"factory": "s", "generator": "^", "mine": "o"}
    fig, ax = plt.subplots(figsize=(8, 8))
    for o in game.outposts.values():
        c = "#bbbbbb" if o.owner is None else colors(o.owner % 10)
        ax.scatter(o.x, o.y, marker=marker[o.kind], s=90, c=[c], edgecolors="k", linewidths=0.5, zorder=3)
        if o.owner is not None:
            ax.annotate(str(o.drillers), (o.x, o.y), xytext=(4, 4), textcoords="offset points", fontsize=7)
        if any(s.kind == "queen" and s.captive_of is None for s in o.specialists):
            ax.scatter(o.x, o.y, marker="*", s=40, c="gold", edgecolors="k", zorder=4)
    for s in game.subs.values():
        ax.scatter(s.x, s.y, marker=".", s=30, c=[colors(s.owner % 10)], zorder=2)
    ax.set_xlim(0, game.W); ax.set_ylim(0, game.H); ax.set_aspect("equal")
    r = game.result
    title = f"seed {game.seed}  t={game.t:.0f}h"
    if r:
        title += f"  winner P{r.winner} ({r.reason})"
    ax.set_title(title)
    labels = [f"P{p} {pl.name}: {pl.neptunium:.0f} Np{'' if pl.alive else ' (out)'}"
              for p, pl in game.players.items()]
    for p, lab in enumerate(labels):
        ax.scatter([], [], c=[colors(p % 10)], label=lab)
    ax.legend(loc="upper left", fontsize=7, framealpha=0.8)
    fig.savefig(path, dpi=110, bbox_inches="tight")
    plt.close(fig)
