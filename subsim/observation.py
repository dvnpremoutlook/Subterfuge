"""Fog-of-war view handed to bots.

Visible to everyone: every outpost's position, kind and owner, plus all
players' Neptunium. Driller counts, shields and subs are visible only
inside your sonar (within cfg.sonar_radius of any outpost you own).
"""
from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class OutpostView:
    id: int
    x: float
    y: float
    kind: str
    owner: int | None
    drillers: int | None      # None = outside sonar
    shield: float | None
    shield_on: bool | None
    specialists: tuple        # kinds of specialists you can see there (own only)
    spec_ids: tuple


@dataclass(frozen=True)
class SubView:
    id: int
    owner: int
    x: float
    y: float
    drillers: int
    gift: bool
    target_outpost: int | None
    target_sub: int | None
    eta_h: float | None


@dataclass
class Observation:
    t: float
    me: int
    outposts: dict
    subs: list
    neptunium: dict
    alive: dict
    my_cap: int
    my_total_drillers: int
    np_rate_per_day: int
    drill_cost: int
    sub_speed: float
    _game: object = None

    def dist(self, a: int, b: int) -> float:
        return self._game.odist(a, b)

    def travel_h(self, a: int, b: int) -> float:
        return self.dist(a, b) / self.sub_speed

    def mine(self):
        return [o for o in self.outposts.values() if o.owner == self.me]

    @classmethod
    def build(cls, g, p: int) -> "Observation":
        own = g.owned(p)
        R = g.cfg.sonar_radius

        def seen(x, y):
            return any(g.dist(x, y, o.x, o.y) <= R for o in own)

        ov = {}
        for o in g.outposts.values():
            vis = o.owner == p or seen(o.x, o.y)
            mine = o.owner == p
            ov[o.id] = OutpostView(
                id=o.id, x=o.x, y=o.y, kind=o.kind, owner=o.owner,
                drillers=o.drillers if vis else None,
                shield=round(o.shield, 2) if vis else None,
                shield_on=o.shield_on if vis else None,
                specialists=tuple(s.kind for s in o.specialists if mine and s.owner == p and s.active),
                spec_ids=tuple(s.id for s in o.specialists if mine and s.owner == p and s.active))
        sv = []
        for s in g.subs.values():
            if s.owner == p or seen(s.x, s.y):
                eta = None
                if s.target_outpost is not None:
                    eta = (s.length - s.progress) / g.sub_speed(s)
                sv.append(SubView(s.id, s.owner, s.x, s.y, s.drillers, s.gift,
                                  s.target_outpost, s.target_sub, eta))
        return cls(
            t=g.t, me=p, outposts=ov, subs=sv,
            neptunium={q: pl.neptunium for q, pl in g.players.items()},
            alive={q: pl.alive for q, pl in g.players.items()},
            my_cap=g.driller_cap(p), my_total_drillers=g.total_drillers(p),
            np_rate_per_day=g.np_rate_per_day(p),
            drill_cost=g.cfg.drill_cost(g.players[p].mines_drilled),
            sub_speed=g.cfg.sub_speed, _game=g)
