package frames

import (
	"math"
	"strconv"

	"tidebound/engine"
)

// Package frames is the compact frame format the UI draws: stored as replay
// frames in Postgres (pgstore) and produced tick by tick by the WebAssembly
// replay (cmd/tidewasm). It depends on the engine only.
//
// Frame is one compact replay frame (frames.data). Port positions are stored
// once per game in games.map, so a frame holds only what changes. The UI
// decodes it in ui/src/lib/types.ts; keep the two in step.
//
//	ports:   [owner, crew, shield, kind (0 shipyard, 1 reactor, 2 rig), shield_on 0|1] per port id
//	ships:   [id, owner, x, y, crew, target_port, target_ship, gift 0|1, eta_h, specialist count]
//	players: [ore, ports, ore_rate, alive 0|1] per seat
//	specs:   {"port id": [[kind, owner, captive 0|1], ...]} for ports holding specialists,
//	         and {"s<ship id>": [...]} for ships carrying them
type Frame struct {
	T       float64             `json:"t"`
	Ports   [][5]float64        `json:"ports"`
	Ships   [][10]float64       `json:"ships"`
	Players [][4]float64        `json:"players"`
	Specs   map[string][][3]any `json:"specs,omitempty"`
}

// MapInfo is the static part of a game (games.map).
type MapInfo struct {
	W     float64      `json:"w"`
	H     float64      `json:"h"`
	Wrap  bool         `json:"wrap"`
	Ports [][2]float64 `json:"ports"`
	Names []string     `json:"names"`
}

var kindCode = map[engine.Kind]float64{engine.Shipyard: 0, engine.Reactor: 1, engine.Rig: 2}

func r1(v float64) float64 { return math.Round(v*10) / 10 }

func b(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

// Compact turns a full (unfogged) observation into a frame.
func Compact(o *engine.Observation) Frame {
	f := Frame{T: r1(o.T), Ports: make([][5]float64, len(o.Ports)), Ships: [][10]float64{},
		Players: make([][4]float64, len(o.Players))}
	for i, p := range o.Ports {
		f.Ports[i] = [5]float64{float64(p.Owner), float64(p.Crew), math.Floor(p.Shield), kindCode[p.Kind], b(p.ShieldOn)}
		if len(p.Specs) > 0 {
			if f.Specs == nil {
				f.Specs = map[string][][3]any{}
			}
			for _, s := range p.Specs {
				f.Specs[strconv.Itoa(p.ID)] = append(f.Specs[strconv.Itoa(p.ID)], [3]any{s.Kind, s.Owner, b(s.Captive)})
			}
		}
	}
	for _, s := range o.Ships {
		if len(s.Specs) > 0 {
			if f.Specs == nil {
				f.Specs = map[string][][3]any{}
			}
			k := "s" + strconv.Itoa(s.ID)
			for _, sp := range s.Specs {
				f.Specs[k] = append(f.Specs[k], [3]any{sp.Kind, sp.Owner, b(sp.Captive)})
			}
		}
		f.Ships = append(f.Ships, [10]float64{float64(s.ID), float64(s.Owner), r1(s.X), r1(s.Y), float64(s.Crew),
			float64(s.TargetPort), float64(s.TargetShip), b(s.Gift), r1(s.ETA), float64(len(s.Specs))})
	}
	for i, p := range o.Players {
		f.Players[i] = [4]float64{r1(p.Ore), float64(p.Ports), float64(p.OreRate), b(p.Alive)}
	}
	return f
}

// MapOf returns the static map of a game.
func MapOf(g *engine.Game) MapInfo {
	m := MapInfo{W: g.W, H: g.H, Wrap: g.Cfg.Wrap}
	for _, p := range g.Ports {
		m.Ports = append(m.Ports, [2]float64{r1(p.X), r1(p.Y)})
	}
	for _, p := range g.Players {
		m.Names = append(m.Names, p.Name)
	}
	return m
}

// Floats is a frame as a flat float32 slice, for the WebAssembly replay:
//
//	[t, ports, ships, players, players×4, ports×5, ships×10]
//
// with the same field order as Frame. Specialists are sent separately.
func Floats(o *engine.Observation, buf []float32) []float32 {
	f := Compact(o)
	buf = append(buf, float32(f.T), float32(len(f.Ports)), float32(len(f.Ships)), float32(len(f.Players)))
	for _, p := range f.Players {
		for _, v := range p {
			buf = append(buf, float32(v))
		}
	}
	for _, p := range f.Ports {
		for _, v := range p {
			buf = append(buf, float32(v))
		}
	}
	for _, s := range f.Ships {
		for _, v := range s {
			buf = append(buf, float32(v))
		}
	}
	return buf
}
