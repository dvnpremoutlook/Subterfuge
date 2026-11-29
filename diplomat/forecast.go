package diplomat

import (
	"fmt"
	"math"

	"tidebound/bots"
	"tidebound/engine"
)

// Forecast is the result of the forecast_attack tool.
type Forecast struct {
	OK       bool    `json:"ok"`
	Reason   string  `json:"reason,omitempty"`
	TravelH  float64 `json:"travel_h,omitempty"`
	Captures bool    `json:"captures"`
	CrewLeft int     `json:"crew_left"`
	Note     string  `json:"note,omitempty"`
}

// forecastAttack simulates sending crew from one of my ports to a port, with
// the real engine, on a two-port copy built only from what I can see. It
// assumes no reinforcements, no unseen specialists and no interceptions.
func forecastAttack(obs *engine.Observation, cfg *engine.Config, src, target, crew int) Forecast {
	if obs == nil || src < 0 || src >= len(obs.Ports) || target < 0 || target >= len(obs.Ports) || src == target {
		return Forecast{Reason: "bad port id"}
	}
	s, t := obs.Ports[src], obs.Ports[target]
	if s.Owner != obs.Me {
		return Forecast{Reason: fmt.Sprintf("port %d is not yours", src)}
	}
	if t.Owner == obs.Me {
		return Forecast{Reason: "target is already yours"}
	}
	if t.Owner != engine.None && !t.Visible {
		return Forecast{Reason: fmt.Sprintf("port %d is outside your sonar; its crew is unknown", target)}
	}
	crew = min(max(crew, 0), s.Crew)
	if crew == 0 {
		return Forecast{Reason: "no crew to send"}
	}
	c := *cfg
	c.FirstHireH = math.Inf(1)
	c.BindingPacts = false
	owner := engine.None
	if t.Owner != engine.None {
		owner = 1
	}
	var specs []string
	for _, sp := range t.Specs {
		if !sp.Captive && sp.Owner == t.Owner && sp.Kind != engine.SpCommodore {
			specs = append(specs, sp.Kind)
		}
	}
	shield, on := t.Shield, t.ShieldOn
	lay := engine.Layout{W: obs.W, H: obs.H, Ports: []engine.PortLayout{
		{X: s.X, Y: s.Y, Kind: s.Kind, Owner: 0, Crew: crew},
		{X: t.X, Y: t.Y, Kind: t.Kind, Owner: owner, Crew: t.Crew, Shield: &shield, ShieldOn: &on, Specs: specs},
	}}
	c.Wrap = obs.Wrap
	g := engine.NewFromLayout([]engine.Bot{bots.NewPassive(), bots.NewPassive()}, 1, &c, nil, lay)
	if g.OrderLaunch(0, 0, crew, 1, engine.None, nil, false) == 0 {
		return Forecast{Reason: "launch would be rejected"}
	}
	travel := g.PortDist(0, 1) / c.ShipSpeed
	for g.T < travel+c.LaunchDelayH+c.TickH*2 && g.Result == nil {
		g.Step()
	}
	f := Forecast{OK: true, TravelH: math.Round(travel*10) / 10, Captures: g.Ports[1].Owner == 0}
	if f.Captures {
		f.CrewLeft = g.Ports[1].Crew
	}
	f.Note = "assumes no reinforcements, interceptions or unseen specialists"
	if owner != engine.None && len(t.Specs) == 0 {
		f.Note += "; enemy specialists there are not visible to you"
	}
	return f
}
