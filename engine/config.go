package engine

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Kind is a port type.
type Kind string

const (
	Shipyard Kind = "shipyard"
	Reactor  Kind = "reactor"
	Rig      Kind = "rig"
)

// Config holds every tunable number. Field comments name the rule that uses it.
type Config struct {
	ShipyardBatch     int     `json:"shipyard_batch"`      // R-PROD-1
	ShipyardPeriodH   float64 `json:"shipyard_period_h"`   // R-PROD-1
	BaseCap           int     `json:"base_cap"`            // R-CAP-1
	ReactorCap        int     `json:"reactor_cap"`         // R-CAP-1
	BackingCapBonus   int     `json:"backing_cap_bonus"`   // R-BACK-1
	BackingBatchBonus int     `json:"backing_batch_bonus"` // R-BACK-1
	BackingGap        float64 `json:"backing_gap"`         // R-BACK-1
	WeakShield        int     `json:"weak_shield"`         // R-SHIELD-1
	StrongShield      int     `json:"strong_shield"`       // R-SHIELD-1
	ShieldRechargeH   float64 `json:"shield_recharge_h"`   // R-SHIELD-2
	LaunchDelayH      float64 `json:"launch_delay_h"`      // R-LAUNCH-1
	StartPorts        int     `json:"start_ports"`         // R-MAP-2
	StartGarrisons    int     `json:"start_garrisons"`     // R-MAP-2
	StartCrew         int     `json:"start_crew"`          // R-MAP-2
	RigLossFraction   float64 `json:"rig_loss_fraction"`   // R-ORE-3
	RigPayoutH        float64 `json:"rig_payout_h"`        // R-ORE-1
	VictoryOre        float64 `json:"victory_ore"`         // R-WIN-1
	FirstHireH        float64 `json:"first_hire_h"`        // R-HIRE-1
	HirePeriodH       float64 `json:"hire_period_h"`       // R-HIRE-1
	HireOffers        int     `json:"hire_offers"`         // R-HIRE-1

	// Diplomacy.
	MaxMessageChars int     `json:"max_message_chars"` // R-MSG-1
	MessageBudget   int     `json:"message_budget"`    // R-MSG-3
	MessageWindowH  float64 `json:"message_window_h"`  // R-MSG-3
	MaxPactH        float64 `json:"max_pact_h"`        // R-PACT-1
	ProposalTTLH    float64 `json:"proposal_ttl_h"`    // R-PACT-1
	PactNoticeH     float64 `json:"pact_notice_h"`     // R-PACT-3
	BindingPacts    bool    `json:"binding_pacts"`     // R-PACT-4
	MaxPacts        int     `json:"max_pacts"`         // R-PACT-5 (0 = no limit)

	// Not in any published rulebook: calibration guesses.
	Wrap             bool    `json:"wrap"`               // R-MAP-1
	AreaPerPlayer    float64 `json:"area_per_player"`    // R-MAP-1
	ShipSpeed        float64 `json:"ship_speed"`         // R-MOVE-1
	SonarRadius      float64 `json:"sonar_radius"`       // R-FOG-1
	DormantPerPlayer int     `json:"dormant_per_player"` // R-MAP-2
	StartKinds       []Kind  `json:"start_kinds"`        // R-MAP-2
	DormantShipyardW float64 `json:"dormant_shipyard_weight"`
	DormantReactorW  float64 `json:"dormant_reactor_weight"`
	RigCosts         []int   `json:"rig_costs"`     // R-ORE-2
	RigCostStep      int     `json:"rig_cost_step"` // R-ORE-2
	TickH            float64 `json:"tick_h"`        // R-TIME-1
	MaxHours         float64 `json:"max_hours"`     // R-WIN-3
}

// DefaultConfig returns the standard rules.
func DefaultConfig() *Config {
	return &Config{
		ShipyardBatch: 6, ShipyardPeriodH: 8,
		BaseCap: 150, ReactorCap: 50,
		BackingCapBonus: 50, BackingBatchBonus: 2, BackingGap: 20,
		WeakShield: 10, StrongShield: 20, ShieldRechargeH: 48,
		LaunchDelayH: 10.0 / 60,
		StartPorts:   5, StartGarrisons: 4, StartCrew: 40,
		RigLossFraction: 0.20, RigPayoutH: 24,
		VictoryOre: 200, FirstHireH: 4, HirePeriodH: 18, HireOffers: 3,
		MaxMessageChars: 320, MessageBudget: 10, MessageWindowH: 24, MaxPactH: 168, ProposalTTLH: 24, PactNoticeH: 6, MaxPacts: 2,

		Wrap: true, AreaPerPlayer: 1600, ShipSpeed: 2, SonarRadius: 25,
		DormantPerPlayer: 6,
		StartKinds:       []Kind{Shipyard, Shipyard, Shipyard, Reactor, Reactor},
		DormantShipyardW: 0.5, DormantReactorW: 0.5,
		RigCosts: []int{50, 100, 150, 200, 250, 300}, RigCostStep: 50,
		TickH: 0.1, MaxHours: 24 * 21,
	}
}

// RigCost is the crew cost of a player's n-th rig (0-based). R-ORE-2
func (c *Config) RigCost(n int) int {
	if n < len(c.RigCosts) {
		return c.RigCosts[n]
	}
	return c.RigCosts[len(c.RigCosts)-1] + (n-len(c.RigCosts)+1)*c.RigCostStep
}

// BaseMaxShield is a kind's shield before bonuses. R-SHIELD-1
func (c *Config) BaseMaxShield(k Kind) int {
	if k == Reactor {
		return c.StrongShield
	}
	return c.WeakShield
}

// Set overrides one field by its JSON name, e.g. Set("ship_speed", "1.5").
func (c *Config) Set(key, value string) error {
	raw, _ := json.Marshal(c)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	if _, ok := m[key]; !ok {
		return fmt.Errorf("unknown config key %q", key)
	}
	v := strings.TrimSpace(value)
	if !json.Valid([]byte(v)) {
		v = fmt.Sprintf("%q", v)
	}
	m[key] = json.RawMessage(v)
	raw, _ = json.Marshal(m)
	return json.Unmarshal(raw, c)
}

// Apply merges a JSON object of overrides into the config.
func (c *Config) Apply(overrides json.RawMessage) error {
	if len(overrides) == 0 {
		return nil
	}
	return json.Unmarshal(overrides, c)
}
