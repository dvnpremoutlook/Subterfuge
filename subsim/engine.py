"""Deterministic, headless Subterfuge-style game engine.

Time is in hours. The engine advances in fixed ticks (cfg.tick_h); inside a
tick, arrivals and in-transit encounters are resolved in exact time order.
"""
from __future__ import annotations

import math
import random
from dataclasses import dataclass, field
from itertools import count

from . import specialists as sp
from .config import Config
from .mapgen import generate
from .model import Outpost, PendingLaunch, Player, Sub


@dataclass
class GameResult:
    winner: int | None
    reason: str              # "neptunium" | "last_standing" | "timeout"
    hours: float
    neptunium: dict[int, float]
    outposts: dict[int, int]
    alive: dict[int, bool]
    events: list[dict] = field(default_factory=list)


class Game:
    def __init__(self, bots: list, seed: int = 0, cfg: Config | None = None,
                 names: list[str] | None = None, snapshot_every_h: float | None = None):
        self.cfg = cfg or Config()
        self.rng = random.Random(seed)
        self.seed = seed
        self.t = 0.0
        self.bots = bots
        n = len(bots)
        self.W, self.H, outposts, homes = generate(self.cfg, n, self.rng)
        self.outposts: dict[int, Outpost] = {o.id: o for o in outposts}
        self.subs: dict[int, Sub] = {}
        self.pending: list[PendingLaunch] = []
        self._sub_ids = count(1)
        self._order_ids = count(1)
        self.events: list[dict] = []
        self.snapshots: list[dict] = []
        self.snapshot_every_h = snapshot_every_h
        self.players: dict[int, Player] = {}
        self.result: GameResult | None = None

        for p in range(n):
            pl = Player(id=p, name=(names[p] if names else f"P{p}"),
                        next_hire=self.cfg.first_hire_h)
            q = sp.Queen(p)
            pl.queen = q
            self.players[p] = pl
            for k, oid in enumerate(homes[p]):
                o = self.outposts[oid]
                o.shield = self.cfg.max_shield(o.kind)
                o.next_production = self.cfg.factory_period_h
                if k == 0:
                    o.specialists.append(q)
                elif k <= self.cfg.start_garrisons:
                    o.drillers = self.cfg.start_drillers

        self._next_checkin = {p: getattr(b, "first_checkin_h", 0.0) for p, b in enumerate(bots)}
        for p, b in enumerate(bots):
            if hasattr(b, "setup"):
                b.setup(p, random.Random(seed * 1000 + p), self.cfg)

    # ------------------------------------------------------------ geometry
    def disp(self, ax, ay, bx, by):
        dx, dy = bx - ax, by - ay
        if self.cfg.wrap:
            dx = (dx + self.W / 2) % self.W - self.W / 2
            dy = (dy + self.H / 2) % self.H - self.H / 2
        return dx, dy

    def dist(self, ax, ay, bx, by):
        dx, dy = self.disp(ax, ay, bx, by)
        return math.hypot(dx, dy)

    def odist(self, a: int, b: int) -> float:
        A, B = self.outposts[a], self.outposts[b]
        return self.dist(A.x, A.y, B.x, B.y)

    def sub_speed(self, s: Sub) -> float:
        m = max([x.speed_multiplier() for x in s.specialists if x.active] or [1.0])
        return self.cfg.sub_speed * m

    # ------------------------------------------------------------ queries
    def owned(self, p: int):
        return [o for o in self.outposts.values() if o.owner == p]

    def total_drillers(self, p: int) -> int:
        return (sum(o.drillers for o in self.outposts.values() if o.owner == p)
                + sum(s.drillers for s in self.subs.values() if s.owner == p))

    def funded(self, p: int) -> bool:
        return bool(self.players[p].funders)

    def driller_cap(self, p: int) -> int:
        gens = sum(1 for o in self.owned(p) if o.kind == "generator")
        cap = self.cfg.queen_power + gens * self.cfg.generator_power
        if self.funded(p):
            cap += self.cfg.funded_power_bonus
        return cap

    def outpost_max_shield(self, o: Outpost) -> int:
        bonus = sum(s.shield_bonus() for s in o.specialists
                    if s.active and s.owner == o.owner)
        return self.cfg.max_shield(o.kind) + bonus

    def np_rate_per_day(self, p: int) -> int:
        own = self.owned(p)
        return sum(1 for o in own if o.kind == "mine") * len(own)

    def nearest_owned(self, p: int, x: float, y: float) -> Outpost | None:
        own = self.owned(p)
        return min(own, key=lambda o: self.dist(x, y, o.x, o.y)) if own else None

    def log(self, etype: str, **kw):
        self.events.append({"t": round(self.t, 3), "type": etype, **kw})

    # ------------------------------------------------------------ orders (bot API)
    def order_launch(self, p: int, src: int, drillers: int, target_outpost: int | None = None,
                     target_sub: int | None = None, spec_ids=(), gift=False) -> int | None:
        o = self.outposts.get(src)
        if o is None or o.owner != p or not self.players[p].alive:
            return None
        if (target_outpost is None) == (target_sub is None):
            return None
        if target_outpost is not None and (target_outpost not in self.outposts or target_outpost == src):
            return None
        if gift and target_outpost is not None and self.outposts[target_outpost].owner is None:
            return None
        oid = next(self._order_ids)
        self.pending.append(PendingLaunch(
            execute_at=self.t + self.cfg.launch_delay_h, owner=p, src=src,
            drillers=max(0, int(drillers)), spec_ids=list(spec_ids), gift=gift,
            target_outpost=target_outpost, target_sub=target_sub, order_id=oid))
        return oid

    def cancel_order(self, p: int, order_id: int) -> bool:
        for pl in self.pending:
            if pl.order_id == order_id and pl.owner == p:
                self.pending.remove(pl)
                return True
        return False

    def order_drill(self, p: int, oid: int) -> bool:
        o = self.outposts.get(oid)
        if o is None or o.owner != p or o.kind == "mine":
            return False
        cost = self.cfg.drill_cost(self.players[p].mines_drilled)
        if o.drillers < cost:
            return False
        o.drillers -= cost
        o.kind = "mine"
        o.shield = min(o.shield, self.outpost_max_shield(o))
        o.next_payout = self.t + 24.0
        self.players[p].mines_drilled += 1
        self.log("drill", player=p, outpost=oid, cost=cost)
        return True

    def order_shield(self, p: int, oid: int, on: bool) -> bool:
        o = self.outposts.get(oid)
        if o is None or o.owner != p:
            return False
        o.shield_on = on
        return True

    def order_fund(self, p: int, target: int) -> bool:
        if target == p or target not in self.players:
            return False
        if self.players[p].neptunium - self.players[target].neptunium < self.cfg.funding_gap:
            return False
        self.players[target].funders.add(p)
        return True

    # ------------------------------------------------------------ observation
    def observe(self, p: int) -> "Observation":
        from .observation import Observation
        return Observation.build(self, p)

    # ------------------------------------------------------------ combat
    def _combat(self, att: dict, dfn: dict, shield: float | None):
        """att/dfn: {'owner', 'drillers', 'specs'}; mutates drillers.
        Returns (winner_side | None, shield_left)."""
        # 1. specialist phase
        acts = sorted(
            [(s.priority, s, side, other) for side, other in ((att, dfn), (dfn, att))
             for s in side["specs"] if s.active and s.owner == side["owner"]],
            key=lambda x: x[0])
        i = 0
        while i < len(acts):
            pr = acts[i][0]
            group = []
            while i < len(acts) and acts[i][0] == pr:
                group.append(acts[i]); i += 1
            effects = [(other, s.combat_effect(side, other)) for _, s, side, other in group]
            for other, eff in effects:
                other["drillers"] = max(0, other["drillers"] - eff.get("kill_enemy", 0))
        # 2. shield phase
        if shield is not None:
            k = min(int(shield), att["drillers"])
            att["drillers"] -= k
            shield -= k
        # 3. driller phase
        a, d = att["drillers"], dfn["drillers"]
        if a != d:
            win, lose = (att, dfn) if a > d else (dfn, att)
            win["drillers"] = abs(a - d)
            lose["drillers"] = 0
        else:
            att["drillers"] = dfn["drillers"] = 0
            a_sp = any(s.active and s.owner == att["owner"] for s in att["specs"])
            d_sp = any(s.active and s.owner == dfn["owner"] for s in dfn["specs"])
            if a_sp and not d_sp:
                win, lose = att, dfn
            elif d_sp and not a_sp:
                win, lose = dfn, att
            else:
                return None, shield
        # 4. capture phase
        for s in lose["specs"]:
            if s.owner == lose["owner"] and s.captive_of is None:
                s.captive_of = win["owner"]
        return win, shield

    def _queen_check(self, specs):
        for s in specs:
            if s.kind == "queen" and s.captive_of is not None:
                self._eliminate(s.owner, f"queen captured by P{s.captive_of}")

    def _eliminate(self, p: int, why: str):
        pl = self.players[p]
        if not pl.alive:
            return
        pl.alive = False
        pl.eliminated_at = self.t
        pl.funders.clear()
        self.pending = [x for x in self.pending if x.owner != p]
        self.log("eliminated", player=p, why=why)

    def _transfer_outpost(self, o: Outpost, new_owner: int):
        old = o.owner
        if old is not None and o.kind == "mine":
            lost = self.players[old].neptunium * self.cfg.mine_loss_fraction
            self.players[old].neptunium -= lost
            self.log("mine_lost", player=old, outpost=o.id, np_lost=round(lost, 2))
        o.owner = new_owner
        o.next_production = self.t + self.cfg.factory_period_h
        if o.kind == "mine":
            o.next_payout = self.t + 24.0
        self.log("capture", outpost=o.id, kind=o.kind, frm=old, to=new_owner)

    def _send_home(self, specs, owner, x=0.0, y=0.0):
        """Specialists without a vessel go to the owner's nearest outpost."""
        if not specs:
            return
        home = self.nearest_owned(owner, x, y) if owner is not None else None
        if home:
            home.specialists.extend(specs)

    # ------------------------------------------------------------ arrivals & encounters
    def _arrive(self, s: Sub):
        o = self.outposts[s.target_outpost]
        s.alive = False
        self.subs.pop(s.id, None)
        if s.gift and o.owner is not None:
            o.drillers += s.drillers
            for x in s.specialists:
                if x.captive_of is None and x.kind != "queen":
                    x.owner = o.owner
            o.specialists.extend(s.specialists)
            self.log("gift", frm=s.owner, to=o.owner, outpost=o.id, drillers=s.drillers)
            return
        if o.owner == s.owner:
            o.drillers += s.drillers
            o.specialists.extend(s.specialists)
            return
        if o.owner is None:
            o.drillers = s.drillers
            o.specialists.extend(s.specialists)
            o.shield = 0.0
            self._transfer_outpost(o, s.owner)
            return
        att = {"owner": s.owner, "drillers": s.drillers, "specs": s.specialists}
        dfn = {"owner": o.owner, "drillers": o.drillers, "specs": o.specialists}
        shield = o.shield if o.shield_on else None
        before = (s.drillers, o.drillers, o.owner)
        win, left = self._combat(att, dfn, shield)
        if shield is not None:
            o.shield = max(0.0, left)
        self.log("combat", outpost=o.id, attacker=s.owner, defender=before[2],
                 att=before[0], dfn=before[1],
                 winner=(win["owner"] if win else before[2]))
        o.specialists = list(o.specialists) + list(s.specialists)
        if win is att:
            o.drillers = att["drillers"]
            self._transfer_outpost(o, s.owner)
        else:  # defender holds (includes full tie)
            o.drillers = dfn["drillers"]
        self._queen_check(o.specialists)

    def _sub_vs_sub(self, a: Sub, b: Sub):
        if a.gift and b.gift:
            return
        if a.gift or b.gift:
            g, other = (a, b) if a.gift else (b, a)
            g.owner = other.owner
            for x in g.specialists:
                if x.kind != "queen" and x.captive_of is None:
                    x.owner = other.owner
            g.gift = False
            self._redirect_home(g)
            self.log("gift_intercepted", to=other.owner, drillers=g.drillers)
            return
        A = {"owner": a.owner, "drillers": a.drillers, "specs": a.specialists}
        B = {"owner": b.owner, "drillers": b.drillers, "specs": b.specialists}
        win, _ = self._combat(A, B, None)
        self.log("sub_combat", a=a.owner, b=b.owner, a_dr=a.drillers, b_dr=b.drillers,
                 winner=(win["owner"] if win else None))
        if win is None:
            for s in (a, b):
                s.alive = False
                self.subs.pop(s.id, None)
                self._send_home(s.specialists, s.owner, s.x, s.y)
            return
        ws, ls = (a, b) if win is A else (b, a)
        ws.drillers = win["drillers"]
        ls.alive = False
        self.subs.pop(ls.id, None)
        captives = [x for x in ls.specialists if x.captive_of is not None]
        free = [x for x in ls.specialists if x.captive_of is None]
        self._send_home(free, ls.owner, ls.x, ls.y)
        home = self.nearest_owned(ws.owner, ws.x, ws.y)
        if home:
            home.specialists.extend(captives)
        self._queen_check(captives)
        if ws.target_sub == ls.id:
            self._redirect_home(ws)

    def _redirect_home(self, s: Sub):
        home = self.nearest_owned(s.owner, s.x, s.y)
        if home is None:
            s.alive = False
            self.subs.pop(s.id, None)
            return
        s.target_sub = None
        s.target_outpost = home.id
        s.src = None
        s.length = self.dist(s.x, s.y, home.x, home.y)
        s.progress = 0.0

    # ------------------------------------------------------------ tick phases
    def _launch_pending(self):
        due = [x for x in self.pending if x.execute_at <= self.t + 1e-9]
        self.pending = [x for x in self.pending if x.execute_at > self.t + 1e-9]
        for pl in due:
            o = self.outposts[pl.src]
            if o.owner != pl.owner or not self.players[pl.owner].alive:
                continue
            n = min(pl.drillers, o.drillers)
            specs = [x for x in o.specialists if x.id in pl.spec_ids and x.owner == pl.owner
                     and x.captive_of is None]
            if n == 0 and not specs:
                continue
            if pl.target_sub is not None and pl.target_sub not in self.subs:
                continue
            o.drillers -= n
            for x in specs:
                o.specialists.remove(x)
            s = Sub(id=next(self._sub_ids), owner=pl.owner, drillers=n, specialists=specs,
                    x=o.x, y=o.y, gift=pl.gift, target_outpost=pl.target_outpost,
                    target_sub=pl.target_sub, src=o.id, launched_at=self.t)
            if s.target_outpost is not None:
                s.length = self.odist(o.id, s.target_outpost)
            self.subs[s.id] = s
            self.log("launch", sub=s.id, player=pl.owner, src=o.id,
                     to=pl.target_outpost, intercept=pl.target_sub, drillers=n, gift=pl.gift)

    def _transit(self, dt: float):
        events = []
        subs = list(self.subs.values())
        for s in subs:
            v = self.sub_speed(s)
            if s.target_outpost is not None:
                tau = (s.length - s.progress) / v
                if tau <= dt:
                    events.append((tau, 1, s.id, None))
            else:
                tgt = self.subs.get(s.target_sub)
                if tgt is None:
                    continue
                d = self.dist(s.x, s.y, tgt.x, tgt.y)
                if d <= (v + self.sub_speed(tgt)) * dt:
                    events.append((d / (v + self.sub_speed(tgt)), 0, s.id, tgt.id))
        # opposite-direction subs on the same route meet head-on
        by_route = {}
        for s in subs:
            if s.src is not None and s.target_outpost is not None:
                by_route.setdefault((s.src, s.target_outpost), []).append(s)
        for (a, b), lst in by_route.items():
            if a > b:
                continue
            for s1 in lst:
                for s2 in by_route.get((b, a), []):
                    if s1.owner == s2.owner:
                        continue
                    v1, v2 = self.sub_speed(s1), self.sub_speed(s2)
                    gap = s1.length - s1.progress - s2.progress
                    tau = max(0.0, gap / (v1 + v2))
                    if tau <= dt:
                        events.append((tau, 0, s1.id, s2.id))
        events.sort(key=lambda e: (e[0], e[1], e[2]))
        for tau, _, a, b in events:
            sa = self.subs.get(a)
            if sa is None:
                continue
            if b is None:
                self._arrive(sa)
            else:
                sb = self.subs.get(b)
                if sb is None or sa.owner == sb.owner:
                    continue
                self._sub_vs_sub(sa, sb)
        # move survivors
        for s in list(self.subs.values()):
            step = self.sub_speed(s) * dt
            if s.target_outpost is not None:
                o = self.outposts[s.target_outpost]
                dx, dy = self.disp(s.x, s.y, o.x, o.y)
                rem = s.length - s.progress
                f = min(1.0, step / rem) if rem > 1e-9 else 1.0
                s.progress += step
            else:
                tgt = self.subs.get(s.target_sub)
                if tgt is None:
                    self._redirect_home(s)
                    continue
                dx, dy = self.disp(s.x, s.y, tgt.x, tgt.y)
                d = math.hypot(dx, dy)
                f = min(1.0, step / d) if d > 1e-9 else 1.0
            s.x = (s.x + dx * f) % self.W
            s.y = (s.y + dy * f) % self.H

    def _economy(self, dt: float):
        t1 = self.t + dt
        for o in self.outposts.values():
            p = o.owner
            if p is None or not self.players[p].alive:
                continue
            # shields
            mx = self.outpost_max_shield(o)
            if o.shield_on and o.shield < mx:
                o.shield = min(mx, o.shield + mx / self.cfg.shield_full_recharge_h * dt)
            # factories
            while o.kind == "factory" and o.next_production <= t1:
                o.next_production += self.cfg.factory_period_h
                if self.total_drillers(p) < self.driller_cap(p):
                    batch = self.cfg.factory_batch + (self.cfg.funded_batch_bonus if self.funded(p) else 0)
                    o.drillers += batch
            # mines
            while o.kind == "mine" and o.next_payout is not None and o.next_payout <= t1:
                o.next_payout += 24.0
                self.players[p].neptunium += len(self.owned(p))

    def _hiring(self):
        for p, pl in self.players.items():
            if not pl.alive or self.t < pl.next_hire:
                continue
            q = pl.queen
            at = next((o for o in self.outposts.values() if q in o.specialists and o.owner == p), None)
            if at is None or q.captive_of is not None:
                continue
            pl.next_hire += self.cfg.hire_period_h
            offers = self.rng.sample(sorted(sp.REGISTRY), k=min(3, len(sp.REGISTRY)))
            bot = self.bots[p]
            choice = bot.choose_hire(offers) if hasattr(bot, "choose_hire") else offers[0]
            if choice in offers:
                at.specialists.append(sp.make(choice, p))
                self.log("hire", player=p, kind=choice, outpost=at.id)

    def _funding(self):
        for p, pl in self.players.items():
            pl.funders = {f for f in pl.funders
                          if self.players[f].alive and
                          self.players[f].neptunium - pl.neptunium >= self.cfg.funding_gap}

    def _check_end(self) -> GameResult | None:
        for p, pl in self.players.items():
            if pl.alive and not self.owned(p) and not any(s.owner == p for s in self.subs.values()):
                self._eliminate(p, "no outposts")
        alive = [p for p, pl in self.players.items() if pl.alive]
        top = max(alive, key=lambda p: self.players[p].neptunium) if alive else None
        if top is not None and self.players[top].neptunium >= self.cfg.victory_neptunium:
            return self._result(top, "neptunium")
        if len(alive) == 1:
            return self._result(alive[0], "last_standing")
        if not alive:
            return self._result(None, "no_survivors")
        if self.t >= self.cfg.max_hours:
            return self._result(top, "timeout")
        return None

    def _result(self, winner, reason):
        return GameResult(
            winner=winner, reason=reason, hours=round(self.t, 2),
            neptunium={p: round(pl.neptunium, 2) for p, pl in self.players.items()},
            outposts={p: len(self.owned(p)) for p in self.players},
            alive={p: pl.alive for p, pl in self.players.items()},
            events=self.events)

    def _bots(self):
        for p, bot in enumerate(self.bots):
            if not self.players[p].alive or self.t + 1e-9 < self._next_checkin[p]:
                continue
            bot.act(self.observe(p), Orders(self, p))
            self._next_checkin[p] = self.t + bot.next_checkin_in(self.t)

    def snapshot(self) -> dict:
        return {
            "t": round(self.t, 2),
            "players": {p: {"np": round(pl.neptunium, 2), "alive": pl.alive,
                            "drillers": self.total_drillers(p), "cap": self.driller_cap(p),
                            "outposts": len(self.owned(p)), "np_rate": self.np_rate_per_day(p)}
                        for p, pl in self.players.items()},
            "outposts": [[o.id, round(o.x, 2), round(o.y, 2), o.kind, o.owner, o.drillers,
                          round(o.shield, 1)] for o in self.outposts.values()],
            "subs": [[s.id, s.owner, round(s.x, 2), round(s.y, 2), s.drillers,
                      s.target_outpost, s.gift] for s in self.subs.values()],
        }

    # ------------------------------------------------------------ main loop
    def step(self):
        dt = self.cfg.tick_h
        self._bots()
        self._launch_pending()
        self._transit(dt)
        self._economy(dt)
        self.t = round(self.t + dt, 9)
        self._hiring()
        self._funding()
        if self.snapshot_every_h and (self.t + 1e-9) % self.snapshot_every_h < dt:
            self.snapshots.append(self.snapshot())
        self.result = self._check_end()
        return self.result

    def run(self) -> GameResult:
        while self.result is None:
            self.step()
        return self.result


class Orders:
    """Per-player order handle passed to bots."""
    def __init__(self, game: Game, player: int):
        self._g, self._p = game, player

    def launch(self, src, target, drillers, specialists=(), gift=False):
        return self._g.order_launch(self._p, src, drillers, target_outpost=target,
                                    spec_ids=specialists, gift=gift)

    def intercept(self, src, sub_id, drillers, specialists=()):
        return self._g.order_launch(self._p, src, drillers, target_sub=sub_id, spec_ids=specialists)

    def cancel(self, order_id):
        return self._g.cancel_order(self._p, order_id)

    def drill(self, outpost):
        return self._g.order_drill(self._p, outpost)

    def shield(self, outpost, on: bool):
        return self._g.order_shield(self._p, outpost, on)

    def fund(self, player):
        return self._g.order_fund(self._p, player)
