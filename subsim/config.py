"""Game constants.

Values in the first block come from the published Subterfuge rulebook.
Values in the second block are NOT published; they are reasonable guesses,
exposed so you can calibrate them against real games.
"""
from __future__ import annotations

from dataclasses import dataclass, field


@dataclass
class Config:
    # ---------------- From the official rulebook ----------------
    factory_batch: int = 6             # drillers per factory per cycle
    factory_period_h: float = 8.0      # hours per production cycle
    queen_power: int = 150             # base electrical output (driller cap)
    generator_power: int = 50          # extra cap per generator
    funded_power_bonus: int = 50
    funded_batch_bonus: int = 2
    funding_gap: float = 20.0          # Np lead required to fund someone
    weak_shield: int = 10
    strong_shield: int = 20
    shield_full_recharge_h: float = 48.0
    launch_delay_h: float = 10 / 60    # subs launch 10 min after the order
    start_outposts: int = 5
    start_garrisons: int = 4           # 4 outposts x 40 drillers, 5th holds the Queen
    start_drillers: int = 40
    mine_loss_fraction: float = 0.20   # Np lost when one of your mines is taken
    victory_neptunium: float = 200.0
    first_hire_h: float = 4.0
    hire_period_h: float = 18.0

    # ---------------- Assumptions (not in the rulebook) ----------------
    wrap: bool = True                  # toroidal map
    area_per_player: float = 1600.0    # map area per player (units^2)
    sub_speed: float = 2.0             # map units per hour
    sonar_radius: float = 25.0
    dormant_per_player: int = 6
    # kinds of the 5 starting outposts; index 0 holds the Queen
    start_kinds: tuple = ("factory", "factory", "factory", "generator", "generator")
    dormant_kind_weights: dict = field(
        default_factory=lambda: {"factory": 0.5, "generator": 0.5})
    shield_by_kind: dict = field(
        default_factory=lambda: {"factory": "weak", "generator": "strong", "mine": "weak"})
    # cost of the player's n-th drilled mine (0-based); last step repeats
    drill_costs: tuple = (50, 100, 150, 200, 250, 300)
    drill_cost_step: int = 50
    # full driller tie at an outpost: "defender" keeps it with 0 drillers
    # full tie sub vs sub: both subs sink, specialists return home
    tick_h: float = 0.1                # simulation resolution (6 min)
    max_hours: float = 24 * 21         # hard stop

    def drill_cost(self, n_drilled: int) -> int:
        if n_drilled < len(self.drill_costs):
            return self.drill_costs[n_drilled]
        extra = n_drilled - len(self.drill_costs) + 1
        return self.drill_costs[-1] + extra * self.drill_cost_step

    def max_shield(self, kind: str) -> int:
        return self.strong_shield if self.shield_by_kind.get(kind) == "strong" else self.weak_shield
