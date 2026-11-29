from __future__ import annotations

from dataclasses import dataclass, field

from .specialists import Specialist


@dataclass(eq=False)
class Outpost:
    id: int
    x: float
    y: float
    kind: str                       # "factory" | "generator" | "mine"
    owner: int | None = None        # None = dormant
    drillers: int = 0
    shield: float = 0.0
    shield_on: bool = True
    specialists: list[Specialist] = field(default_factory=list)
    next_production: float = 0.0
    next_payout: float | None = None


@dataclass(eq=False)
class Sub:
    id: int
    owner: int
    drillers: int
    specialists: list[Specialist]
    x: float
    y: float
    gift: bool = False
    # target: an outpost id, or a sub id when intercepting
    target_outpost: int | None = None
    target_sub: int | None = None
    src: int | None = None          # launch outpost (None after a redirect)
    length: float = 0.0             # route length when src -> target_outpost
    progress: float = 0.0
    launched_at: float = 0.0
    alive: bool = True


@dataclass(eq=False)
class Player:
    id: int
    name: str
    neptunium: float = 0.0
    alive: bool = True
    eliminated_at: float | None = None
    mines_drilled: int = 0
    next_hire: float = 0.0
    funders: set[int] = field(default_factory=set)
    queen: Specialist | None = None


@dataclass
class PendingLaunch:
    execute_at: float
    owner: int
    src: int
    drillers: int
    spec_ids: list[int]
    gift: bool
    target_outpost: int | None
    target_sub: int | None
    order_id: int
