import pytest

from subsim import Config, Game, GreedyBot, PassiveBot, RandomBot
from subsim.model import Outpost, Sub


def blank_game(n=2, **cfg):
    g = Game([PassiveBot() for _ in range(n)], seed=1, cfg=Config(**cfg))
    return g


def place(g, oid, x, y, kind="factory", owner=None, drillers=0, shield=0.0):
    o = g.outposts[oid]
    o.x, o.y, o.kind, o.owner, o.drillers, o.shield = x, y, kind, owner, drillers, shield
    return o


# --- rulebook examples -------------------------------------------------------

def test_shield_phase_example():
    g = blank_game()
    att = {"owner": 0, "drillers": 5, "specs": []}
    dfn = {"owner": 1, "drillers": 0, "specs": []}
    win, shield = g._combat(att, dfn, 8)
    assert shield == 3 and att["drillers"] == 0


def test_driller_phase_example():
    g = blank_game()
    att = {"owner": 0, "drillers": 27, "specs": []}
    dfn = {"owner": 1, "drillers": 11, "specs": []}
    win, _ = g._combat(att, dfn, None)
    assert win is att and att["drillers"] == 16


def test_neptunium_formula():
    g = blank_game()
    owned = g.owned(0)
    # give player 0 seven outposts, two of which are mines
    extra = [o for o in g.outposts.values() if o.owner is None][: 7 - len(owned)]
    for o in extra:
        o.owner = 0
    mines = g.owned(0)[:2]
    for o in mines:
        o.kind = "mine"
    assert g.np_rate_per_day(0) == 14


def test_mine_capture_costs_20_percent():
    g = blank_game()
    o = g.owned(1)[1]
    o.kind = "mine"
    g.players[1].neptunium = 50
    g._transfer_outpost(o, 0)
    assert g.players[1].neptunium == pytest.approx(40)


def test_driller_cap():
    g = blank_game()
    gens = sum(1 for o in g.owned(0) if o.kind == "generator")
    assert g.driller_cap(0) == 150 + 50 * gens


def test_production_stops_at_cap():
    g = blank_game()
    f = next(o for o in g.owned(0) if o.kind == "factory")
    f.drillers = 10_000
    before = f.drillers
    for _ in range(int(9 / g.cfg.tick_h)):
        g.step()
    assert f.drillers == before


def test_factory_produces_6_per_8h():
    g = blank_game()
    f = next(o for o in g.owned(0) if o.kind == "factory")
    before = f.drillers
    for _ in range(int(8.05 / g.cfg.tick_h)):
        g.step()
    assert f.drillers == before + 6


def test_launch_delay_and_dormant_capture():
    g = blank_game()
    src = g.owned(0)[1]
    tgt = next(o for o in g.outposts.values() if o.owner is None)
    g.order_launch(0, src.id, 10, target_outpost=tgt.id)
    g.step(); g.step()  # t=0.2h but the launch check ran at t=0.1 < 10 min
    assert not g.subs
    g.step()
    assert len(g.subs) == 1
    while g.subs:
        g.step()
    assert tgt.owner == 0 and tgt.drillers == 10


def test_head_on_subs_fight():
    g = blank_game()
    a = g.owned(0)[1]
    b = g.owned(1)[1]
    a.drillers, b.drillers = 30, 20
    g.order_launch(0, a.id, 30, target_outpost=b.id)
    g.order_launch(1, b.id, 20, target_outpost=a.id)
    for _ in range(3):
        g.step()
    for _ in range(2000):
        if any(e["type"] == "sub_combat" for e in g.events):
            break
        g.step()
    ev = next(e for e in g.events if e["type"] == "sub_combat")
    assert ev["winner"] == 0
    survivor = next(s for s in g.subs.values())
    assert survivor.owner == 0 and survivor.drillers == 10


def test_queen_capture_eliminates():
    g = blank_game(n=3)
    q_home = next(o for o in g.owned(1) if any(s.kind == "queen" for s in o.specialists))
    q_home.drillers = 0
    q_home.shield = 0
    attacker = g.owned(0)[1]
    attacker.drillers = 50
    g.order_launch(0, attacker.id, 50, target_outpost=q_home.id)
    for _ in range(5000):
        if not g.players[1].alive:
            break
        g.step()
    assert not g.players[1].alive


def test_drill_mine_costs_drillers():
    g = blank_game()
    o = g.owned(0)[1]
    o.drillers = 60
    assert g.order_drill(0, o.id)
    assert o.kind == "mine" and o.drillers == 10
    assert g.players[0].mines_drilled == 1


def test_determinism():
    def once():
        g = Game([GreedyBot(), GreedyBot(), RandomBot()], seed=42)
        r = g.run()
        return r.winner, r.hours, r.neptunium
    assert once() == once()


def test_full_game_ends():
    r = Game([GreedyBot() for _ in range(4)], seed=3).run()
    assert r.reason in {"neptunium", "last_standing", "timeout"}
    assert r.hours <= Config().max_hours + 1
