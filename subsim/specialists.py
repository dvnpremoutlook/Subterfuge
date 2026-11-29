"""Specialist framework.

The real game has ~29 specialists. Only the Queen is modelled faithfully;
the others here are simple original examples showing the three hook types
(combat effect, sub speed, outpost passive). Add your own by subclassing
Specialist and registering it in REGISTRY.
"""
from __future__ import annotations

from dataclasses import dataclass
from itertools import count

_ids = count(1)


@dataclass(eq=False)
class Specialist:
    owner: int
    kind: str = "generic"
    priority: int = 50          # lower acts first in the specialist phase
    hireable: bool = True
    captive_of: int | None = None
    id: int = 0

    def __post_init__(self):
        self.id = next(_ids)

    @property
    def active(self) -> bool:
        return self.captive_of is None

    # --- hooks (override as needed) ---
    def combat_effect(self, mine, enemy) -> dict:
        """Return effects applied simultaneously with same-priority specialists.
        Supported keys: 'kill_enemy' (int)."""
        return {}

    def speed_multiplier(self) -> float:
        return 1.0

    def shield_bonus(self) -> int:
        return 0


class Queen(Specialist):
    def __init__(self, owner: int):
        super().__init__(owner=owner, kind="queen", priority=99, hireable=False)


class Saboteur(Specialist):
    """Destroys up to 10 enemy drillers before shields act."""
    def __init__(self, owner: int):
        super().__init__(owner=owner, kind="saboteur", priority=1)

    def combat_effect(self, mine, enemy):
        return {"kill_enemy": 10}


class Pilot(Specialist):
    """Sub carrying a Pilot travels 50% faster."""
    def __init__(self, owner: int):
        super().__init__(owner=owner, kind="pilot", priority=50)

    def speed_multiplier(self):
        return 1.5


class Engineer(Specialist):
    """+10 max shield at the outpost where it is stationed."""
    def __init__(self, owner: int):
        super().__init__(owner=owner, kind="engineer", priority=50)

    def shield_bonus(self):
        return 10


REGISTRY = {"saboteur": Saboteur, "pilot": Pilot, "engineer": Engineer}


def make(kind: str, owner: int) -> Specialist:
    return REGISTRY[kind](owner)
