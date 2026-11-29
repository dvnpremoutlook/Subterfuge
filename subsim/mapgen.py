from __future__ import annotations

import math
import random

from .config import Config
from .model import Outpost


def generate(cfg: Config, n_players: int, rng: random.Random):
    """Returns (width, height, outposts, home_clusters).

    Players are placed on a jittered grid so starts are spread out; each gets
    5 outposts in a small cluster. Dormant outposts fill the rest of the map
    with a minimum spacing.
    """
    side = math.sqrt(cfg.area_per_player * n_players)
    W = H = side
    cols = math.ceil(math.sqrt(n_players))
    rows = math.ceil(n_players / cols)
    cw, ch = W / cols, H / rows
    cells = [(c, r) for r in range(rows) for c in range(cols)]
    rng.shuffle(cells)

    outposts: list[Outpost] = []
    homes: list[list[int]] = []
    min_gap = 4.0

    def ok(x, y):
        for o in outposts:
            dx = abs(o.x - x); dy = abs(o.y - y)
            if cfg.wrap:
                dx = min(dx, W - dx); dy = min(dy, H - dy)
            if dx * dx + dy * dy < min_gap * min_gap:
                return False
        return True

    for p in range(n_players):
        c, r = cells[p]
        cx = (c + 0.5) * cw + rng.uniform(-0.1, 0.1) * cw
        cy = (r + 0.5) * ch + rng.uniform(-0.1, 0.1) * ch
        ids = []
        for k, kind in enumerate(cfg.start_kinds[: cfg.start_outposts]):
            for _ in range(200):
                if k == 0:
                    x, y = cx, cy
                else:
                    a = rng.uniform(0, 2 * math.pi)
                    d = rng.uniform(6, 11)
                    x, y = (cx + d * math.cos(a)) % W, (cy + d * math.sin(a)) % H
                if ok(x, y):
                    break
            o = Outpost(id=len(outposts), x=x, y=y, kind=kind, owner=p)
            outposts.append(o)
            ids.append(o.id)
        homes.append(ids)

    kinds = list(cfg.dormant_kind_weights)
    weights = [cfg.dormant_kind_weights[k] for k in kinds]
    target = cfg.dormant_per_player * n_players
    tries = 0
    while target > 0 and tries < 20000:
        tries += 1
        x, y = rng.uniform(0, W), rng.uniform(0, H)
        if ok(x, y):
            kind = rng.choices(kinds, weights)[0]
            outposts.append(Outpost(id=len(outposts), x=x, y=y, kind=kind))
            target -= 1
    return W, H, outposts, homes
