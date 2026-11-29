"""Example bots. Subclass Bot and implement act()."""
from __future__ import annotations

import random


class Bot:
    checkin_h = 4.0          # how often the bot "opens the app"
    checkin_jitter_h = 1.0
    first_checkin_h = 0.0

    def setup(self, player: int, rng: random.Random, cfg):
        self.me, self.rng, self.cfg = player, rng, cfg

    def next_checkin_in(self, t: float) -> float:
        return max(0.25, self.checkin_h + self.rng.uniform(-self.checkin_jitter_h, self.checkin_jitter_h))

    def choose_hire(self, offers: list[str]) -> str | None:
        return self.rng.choice(offers)

    def act(self, obs, orders):
        pass


class PassiveBot(Bot):
    """Never moves. Useful as a baseline / punching bag."""
    def choose_hire(self, offers):
        return None


class RandomBot(Bot):
    def act(self, obs, orders):
        mine = [o for o in obs.mine() if o.drillers and o.drillers > 5]
        if not mine or self.rng.random() < 0.5:
            return
        src = self.rng.choice(mine)
        tgt = self.rng.choice([o for o in obs.outposts.values() if o.id != src.id])
        orders.launch(src.id, tgt.id, self.rng.randint(1, src.drillers))


class GreedyBot(Bot):
    """Expands to the cheapest visible targets, defends against visible
    incoming subs, and drills mines once it has enough outposts.

    Tunables: reserve (drillers kept home), margin (attack overkill),
    drill_at (outposts owned before it starts mining), aggression (0..1,
    willingness to attack players rather than only dormant outposts).
    """
    def __init__(self, reserve=8, margin=4, drill_at=8, aggression=0.7, checkin_h=4.0):
        self.reserve, self.margin, self.drill_at = reserve, margin, drill_at
        self.aggression, self.checkin_h = aggression, checkin_h

    def choose_hire(self, offers):
        for pref in ("engineer", "saboteur", "pilot"):
            if pref in offers:
                return pref
        return offers[0]

    def act(self, obs, orders):
        me = obs.me
        mine = {o.id: o for o in obs.mine()}
        if not mine:
            return
        avail = {i: o.drillers for i, o in mine.items()}

        # 1) defence: hostile subs heading for my outposts
        for s in obs.subs:
            if s.owner == me or s.gift or s.target_outpost not in mine:
                continue
            o = mine[s.target_outpost]
            need = s.drillers - int(o.shield or 0) - o.drillers + 1
            if need <= 0:
                avail[o.id] = max(0, avail[o.id] - s.drillers + int(o.shield or 0))
                continue
            for src in sorted(mine, key=lambda i: obs.dist(i, o.id)):
                if src == o.id or avail[src] <= self.reserve:
                    continue
                if s.eta_h is not None and obs.travel_h(src, o.id) + 0.2 > s.eta_h:
                    continue
                send = min(avail[src] - self.reserve, need)
                orders.launch(src, o.id, send)
                avail[src] -= send
                need -= send
                if need <= 0:
                    break
            avail[o.id] = 0

        # 2) drill a mine
        if len(mine) >= self.drill_at:
            cands = [i for i, o in mine.items() if o.kind != "mine" and "queen" not in o.specialists
                     and avail[i] >= obs.drill_cost + self.reserve]
            gens = sum(1 for o in mine.values() if o.kind == "generator")
            facs = sum(1 for o in mine.values() if o.kind == "factory")
            headroom = obs.my_cap - obs.my_total_drillers
            prefer = "generator" if (headroom > 60 or facs <= 2) and gens > 1 else "factory"
            if cands:
                cands.sort(key=lambda i: (mine[i].kind != prefer, -avail[i]))
                if orders.drill(cands[0]):
                    avail[cands[0]] -= obs.drill_cost
                    self.drill_site = None
            else:
                # no single outpost can afford it: consolidate drillers at one site
                site = getattr(self, "drill_site", None)
                if site not in mine or mine[site].kind == "mine":
                    pool = [i for i, o in mine.items() if o.kind == prefer
                            and "queen" not in o.specialists] or \
                           [i for i, o in mine.items() if o.kind != "mine" and "queen" not in o.specialists]
                    site = max(pool, key=lambda i: avail[i]) if pool else None
                    self.drill_site = site
                if site is not None:
                    need = obs.drill_cost + self.reserve - avail[site]
                    for src in sorted(mine, key=lambda i: obs.dist(i, site)):
                        if need <= 0:
                            break
                        spare = avail[src] - 2 * self.reserve
                        if src == site or spare <= 0:
                            continue
                        send = min(spare, need)
                        orders.launch(src, site, send)
                        avail[src] -= send
                        need -= send

        # 3) expansion / attack
        targets = []
        for o in obs.outposts.values():
            if o.owner == me:
                continue
            if o.owner is not None:
                if o.drillers is None or self.rng.random() > self.aggression:
                    continue
            near = min(mine, key=lambda i: obs.dist(i, o.id))
            d = obs.dist(near, o.id)
            defenders = 0 if o.owner is None else (o.drillers + int(o.shield or 0))
            if o.owner is not None and o.kind == "factory":
                defenders += int(6 * (d / obs.sub_speed) / 8) + 6
            need = defenders + 1 + (self.margin if o.owner is not None else 0)
            bonus = 0.6 if o.kind == "mine" else 1.0
            targets.append((need * (d + 5) * bonus, o.id, need))
        targets.sort()
        committed = set(s.target_outpost for s in obs.subs if s.owner == me)
        for _, tid, need in targets[:6]:
            if tid in committed:
                continue
            srcs = sorted((i for i in mine if avail[i] - self.reserve >= need),
                          key=lambda i: obs.dist(i, tid))
            if srcs:
                orders.launch(srcs[0], tid, need)
                avail[srcs[0]] -= need
