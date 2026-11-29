// Package conformance runs the scenarios in spec/scenarios against the engine
// and checks that every rule in spec/rules.md is covered.
package conformance

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
	"tidebound/spec"
)

type scenario struct {
	Name    string                 `json:"name"`
	Rules   []string               `json:"rules"`
	Config  json.RawMessage        `json:"config"`
	Map     struct{ W, H float64 } `json:"map"`
	Players int                    `json:"players"`
	Ore     []float64              `json:"ore"`
	Ports   []struct {
		X, Y          float64
		Kind          engine.Kind `json:"kind"`
		Owner         *int        `json:"owner"`
		Crew          int         `json:"crew"`
		Shield        *float64    `json:"shield"`
		ShieldOn      *bool       `json:"shield_on"`
		Specs         []string    `json:"specs"`
		Captives      []string    `json:"captives"`
		CaptivesOwner int         `json:"captives_owner"`
	} `json:"ports"`
	Orders []order `json:"orders"`
	Checks []check `json:"checks"`
}

type order struct {
	At     float64  `json:"at"`
	Player int      `json:"player"`
	Type   string   `json:"type"`
	Src    int      `json:"src"`
	Target int      `json:"target"`
	Crew   int      `json:"crew"`
	Specs  []string `json:"specs"`
	Gift   bool     `json:"gift"`
	Ship   int      `json:"ship"`
	Order  int      `json:"order"`
	On     bool     `json:"on"`
	Kind   string   `json:"kind"`
	Text   string   `json:"text"`
	Hours  float64  `json:"hours"`
	Pact   int      `json:"pact"`
	Reject bool     `json:"reject"` // expect the order to be refused
}

type check struct {
	At     float64 `json:"at"`
	Expect expect  `json:"expect"`
}

type expect struct {
	Ports []struct {
		ID        int          `json:"id"`
		Owner     *int         `json:"owner"`
		Crew      *int         `json:"crew"`
		Shield    *float64     `json:"shield"`
		Kind      *engine.Kind `json:"kind"`
		Specs     *[]string    `json:"specs"`
		Captives  *[]string    `json:"captives"`
		SpecCount *int         `json:"spec_count"`
	} `json:"ports"`
	Players []struct {
		ID        int      `json:"id"`
		Alive     *bool    `json:"alive"`
		Ore       *float64 `json:"ore"`
		Cap       *int     `json:"cap"`
		RigsBuilt *int     `json:"rigs_built"`
		Backed    *bool    `json:"backed"`
		RigCost   *int     `json:"rig_cost"`
		Offers    *int     `json:"offers"`
	} `json:"players"`
	Ships    *int `json:"ships"`
	ShipList []struct {
		ID     int      `json:"id"`
		Alive  *bool    `json:"alive"`
		Owner  *int     `json:"owner"`
		Crew   *int     `json:"crew"`
		Target *int     `json:"target_port"`
		Speed  *float64 `json:"speed"`
	} `json:"ship_list"`
	Events   []map[string]any `json:"events"`
	NoEvents []string         `json:"no_events"`
	Result   *struct {
		Winner *int    `json:"winner"`
		Reason *string `json:"reason"`
	} `json:"result"`
	Running *bool `json:"running"`
	Pacts   []struct {
		ID       int     `json:"id"`
		Status   *string `json:"status"`
		BrokenBy *int    `json:"broken_by"`
	} `json:"pacts"`
	Inbox []struct {
		Player int `json:"player"`
		Count  int `json:"count"`
	} `json:"inbox"`
	Fog []struct {
		Player  int   `json:"player"`
		Port    *int  `json:"port"`
		Ship    *int  `json:"ship"`
		Visible bool  `json:"visible"`
		Specs   *bool `json:"sees_specs"`
	} `json:"fog"`
}

// deferring is a passive seat that leaves hire offers open for "hire" orders.
type deferring struct{ *bots.Passive }

func (deferring) DeferHire() bool { return true }

func loadScenarios(t *testing.T) map[string]scenario {
	out := map[string]scenario{}
	for name, raw := range spec.ScenarioFiles() {
		var sc scenario
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&sc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = sc
	}
	return out
}

func build(t *testing.T, sc scenario) *engine.Game {
	cfg := engine.DefaultConfig()
	cfg.Wrap = false
	cfg.FirstHireH = 1e9
	if err := cfg.Apply(sc.Config); err != nil {
		t.Fatalf("config: %v", err)
	}
	n := sc.Players
	if n == 0 {
		n = 2
	}
	var bs []engine.Bot
	for i := 0; i < n; i++ {
		bs = append(bs, &deferring{bots.NewPassive()})
	}
	l := engine.Layout{W: sc.Map.W, H: sc.Map.H, Ore: sc.Ore}
	if l.W == 0 {
		l.W, l.H = 100, 100
	}
	for _, p := range sc.Ports {
		owner := engine.None
		if p.Owner != nil {
			owner = *p.Owner
		}
		kind := p.Kind
		if kind == "" {
			kind = engine.Shipyard
		}
		l.Ports = append(l.Ports, engine.PortLayout{X: p.X, Y: p.Y, Kind: kind, Owner: owner, Crew: p.Crew,
			Shield: p.Shield, ShieldOn: p.ShieldOn, Specs: p.Specs, Captives: p.Captives, CapOf: p.CaptivesOwner})
	}
	return engine.NewFromLayout(bs, 1, cfg, nil, l)
}

func specIDs(g *engine.Game, port int, kinds []string, owner int) []int {
	var ids []int
	used := map[int]bool{}
	for _, k := range kinds {
		for _, s := range g.Ports[port].Specs {
			if s.Kind == k && s.Owner == owner && !used[s.ID] {
				ids = append(ids, s.ID)
				used[s.ID] = true
				break
			}
		}
	}
	return ids
}

func issue(t *testing.T, g *engine.Game, o order) {
	var ok bool
	switch o.Type {
	case "launch":
		ok = g.OrderLaunch(o.Player, o.Src, o.Crew, o.Target, engine.None, specIDs(g, o.Src, o.Specs, o.Player), o.Gift) != 0
	case "intercept":
		ok = g.OrderLaunch(o.Player, o.Src, o.Crew, engine.None, o.Ship, specIDs(g, o.Src, o.Specs, o.Player), false) != 0
	case "cancel":
		ok = g.CancelOrder(o.Player, o.Order)
	case "rig":
		ok = g.OrderBuildRig(o.Player, o.Target)
	case "shield":
		ok = g.OrderShield(o.Player, o.Target, o.On)
	case "back":
		ok = g.OrderBack(o.Player, o.Target)
	case "hire":
		kind := o.Kind
		if strings.HasPrefix(kind, "@") { // "@0" = first open offer
			i := int(kind[1] - '0')
			if offers := g.Players[o.Player].Offers; i < len(offers) {
				kind = offers[i]
			}
		}
		ok = g.OrderHire(o.Player, kind)
	case "say":
		ok = g.OrderSay(o.Player, o.Target, o.Text) != 0
	case "propose":
		ok = g.OrderPropose(o.Player, o.Target, o.Hours, o.Text) != 0
	case "accept":
		ok = g.OrderAccept(o.Player, o.Pact, o.Text)
	case "reject":
		ok = g.OrderReject(o.Player, o.Pact, o.Text)
	case "withdraw":
		ok = g.OrderWithdraw(o.Player, o.Pact, o.Text)
	default:
		t.Fatalf("unknown order type %q", o.Type)
	}
	if ok == o.Reject {
		t.Errorf("t=%.2f order %+v: accepted=%v, want accepted=%v", g.T, o, ok, !o.Reject)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.011 }

func kindsOf(list []*engine.Specialist, captive bool) []string {
	out := []string{}
	for _, s := range list {
		if (s.CaptiveOf != engine.None) == captive {
			out = append(out, s.Kind)
		}
	}
	sort.Strings(out)
	return out
}

func sorted(xs []string) []string {
	out := append([]string{}, xs...)
	sort.Strings(out)
	return out
}

func subset(want, got map[string]any) bool {
	for k, v := range want {
		if !reflect.DeepEqual(v, got[k]) {
			return false
		}
	}
	return true
}

func normEvent(e engine.Event) map[string]any {
	raw, _ := json.Marshal(e)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func verify(t *testing.T, g *engine.Game, e expect) {
	at := fmt.Sprintf("t=%.2f", g.T)
	for _, w := range e.Ports {
		o := g.Ports[w.ID]
		if w.Owner != nil && o.Owner != *w.Owner {
			t.Errorf("%s port %d owner=%d want %d", at, w.ID, o.Owner, *w.Owner)
		}
		if w.Crew != nil && o.Crew != *w.Crew {
			t.Errorf("%s port %d crew=%d want %d", at, w.ID, o.Crew, *w.Crew)
		}
		if w.Shield != nil && !near(o.Shield, *w.Shield) {
			t.Errorf("%s port %d shield=%.3f want %.3f", at, w.ID, o.Shield, *w.Shield)
		}
		if w.Kind != nil && o.Kind != *w.Kind {
			t.Errorf("%s port %d kind=%s want %s", at, w.ID, o.Kind, *w.Kind)
		}
		if w.Specs != nil && !reflect.DeepEqual(kindsOf(o.Specs, false), sorted(*w.Specs)) {
			t.Errorf("%s port %d specs=%v want %v", at, w.ID, kindsOf(o.Specs, false), sorted(*w.Specs))
		}
		if w.SpecCount != nil && len(o.Specs) != *w.SpecCount {
			t.Errorf("%s port %d has %d specialists want %d", at, w.ID, len(o.Specs), *w.SpecCount)
		}
		if w.Captives != nil && !reflect.DeepEqual(kindsOf(o.Specs, true), sorted(*w.Captives)) {
			t.Errorf("%s port %d captives=%v want %v", at, w.ID, kindsOf(o.Specs, true), sorted(*w.Captives))
		}
	}
	for _, w := range e.Players {
		p := g.Players[w.ID]
		if w.Alive != nil && p.Alive != *w.Alive {
			t.Errorf("%s player %d alive=%v want %v", at, w.ID, p.Alive, *w.Alive)
		}
		if w.Ore != nil && !near(p.Ore, *w.Ore) {
			t.Errorf("%s player %d ore=%.3f want %.3f", at, w.ID, p.Ore, *w.Ore)
		}
		if w.Cap != nil && g.CrewCap(w.ID) != *w.Cap {
			t.Errorf("%s player %d cap=%d want %d", at, w.ID, g.CrewCap(w.ID), *w.Cap)
		}
		if w.RigsBuilt != nil && p.RigsBuilt != *w.RigsBuilt {
			t.Errorf("%s player %d rigs=%d want %d", at, w.ID, p.RigsBuilt, *w.RigsBuilt)
		}
		if w.Backed != nil && g.Backed(w.ID) != *w.Backed {
			t.Errorf("%s player %d backed=%v want %v", at, w.ID, g.Backed(w.ID), *w.Backed)
		}
		if w.RigCost != nil && g.RigCostFor(w.ID) != *w.RigCost {
			t.Errorf("%s player %d rig cost=%d want %d", at, w.ID, g.RigCostFor(w.ID), *w.RigCost)
		}
		if w.Offers != nil && len(p.Offers) != *w.Offers {
			t.Errorf("%s player %d offers=%v want %d", at, w.ID, p.Offers, *w.Offers)
		}
	}
	if e.Ships != nil && len(g.Ships) != *e.Ships {
		t.Errorf("%s ships=%d want %d", at, len(g.Ships), *e.Ships)
	}
	for _, w := range e.ShipList {
		s := g.ShipByID(w.ID)
		if w.Alive != nil && (s != nil) != *w.Alive {
			t.Errorf("%s ship %d alive=%v want %v", at, w.ID, s != nil, *w.Alive)
			continue
		}
		if s == nil {
			if w.Owner != nil || w.Crew != nil || w.Target != nil || w.Speed != nil {
				t.Errorf("%s ship %d does not exist", at, w.ID)
			}
			continue
		}
		if w.Owner != nil && s.Owner != *w.Owner {
			t.Errorf("%s ship %d owner=%d want %d", at, w.ID, s.Owner, *w.Owner)
		}
		if w.Crew != nil && s.Crew != *w.Crew {
			t.Errorf("%s ship %d crew=%d want %d", at, w.ID, s.Crew, *w.Crew)
		}
		if w.Target != nil && s.TargetPort != *w.Target {
			t.Errorf("%s ship %d target=%d want %d", at, w.ID, s.TargetPort, *w.Target)
		}
		if w.Speed != nil && !near(g.ShipSpeed(s), *w.Speed) {
			t.Errorf("%s ship %d speed=%.3f want %.3f", at, w.ID, g.ShipSpeed(s), *w.Speed)
		}
	}
	var evs []map[string]any
	for _, ev := range g.Events {
		evs = append(evs, normEvent(ev))
	}
	for _, w := range e.Events {
		found := false
		for _, ev := range evs {
			if subset(w, ev) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s missing event %v\n  events: %v", at, w, evs)
		}
	}
	for _, typ := range e.NoEvents {
		for _, ev := range evs {
			if ev["type"] == typ {
				t.Errorf("%s unexpected event %v", at, ev)
			}
		}
	}
	if e.Running != nil && (g.Result == nil) != *e.Running {
		t.Errorf("%s running=%v want %v (result %+v)", at, g.Result == nil, *e.Running, g.Result)
	}
	if e.Result != nil {
		if g.Result == nil {
			t.Errorf("%s game still running, want result", at)
		} else {
			if e.Result.Winner != nil && g.Result.Winner != *e.Result.Winner {
				t.Errorf("%s winner=%d want %d", at, g.Result.Winner, *e.Result.Winner)
			}
			if e.Result.Reason != nil && g.Result.Reason != *e.Result.Reason {
				t.Errorf("%s reason=%s want %s", at, g.Result.Reason, *e.Result.Reason)
			}
		}
	}
	for _, w := range e.Pacts {
		k := g.PactByID(w.ID)
		if k == nil {
			t.Errorf("%s pact %d does not exist", at, w.ID)
			continue
		}
		if w.Status != nil && k.Status != *w.Status {
			t.Errorf("%s pact %d status=%s want %s", at, w.ID, k.Status, *w.Status)
		}
		if w.BrokenBy != nil && k.BrokenBy != *w.BrokenBy {
			t.Errorf("%s pact %d broken_by=%d want %d", at, w.ID, k.BrokenBy, *w.BrokenBy)
		}
	}
	for _, w := range e.Inbox {
		if n := len(g.Observe(w.Player).Messages); n != w.Count {
			t.Errorf("%s player %d sees %d messages want %d", at, w.Player, n, w.Count)
		}
	}
	for _, f := range e.Fog {
		ob := g.Observe(f.Player)
		if f.Port != nil {
			pv := ob.Ports[*f.Port]
			if pv.Visible != f.Visible {
				t.Errorf("%s player %d sees port %d=%v want %v", at, f.Player, *f.Port, pv.Visible, f.Visible)
			}
			if f.Specs != nil && (len(pv.Specs) > 0) != *f.Specs {
				t.Errorf("%s player %d sees specs at port %d=%v want %v", at, f.Player, *f.Port, pv.Specs, *f.Specs)
			}
		}
		if f.Ship != nil {
			seen := false
			for _, s := range ob.Ships {
				if s.ID == *f.Ship {
					seen = true
				}
			}
			if seen != f.Visible {
				t.Errorf("%s player %d sees ship %d=%v want %v", at, f.Player, *f.Ship, seen, f.Visible)
			}
		}
	}
}

func run(t *testing.T, sc scenario) {
	g := build(t, sc)
	orders := append([]order(nil), sc.Orders...)
	sort.SliceStable(orders, func(i, j int) bool { return orders[i].At < orders[j].At })
	checks := append([]check(nil), sc.Checks...)
	sort.SliceStable(checks, func(i, j int) bool { return checks[i].At < checks[j].At })
	for _, c := range checks {
		for {
			for len(orders) > 0 && orders[0].At <= g.T+1e-9 {
				issue(t, g, orders[0])
				orders = orders[1:]
			}
			if g.T+1e-9 >= c.At || g.Result != nil {
				break
			}
			g.Step()
		}
		verify(t, g, c.Expect)
	}
}

func TestScenarios(t *testing.T) {
	scs := loadScenarios(t)
	var names []string
	for n := range scs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sc := scs[n]
		t.Run(strings.TrimSuffix(n, ".json"), func(t *testing.T) {
			if len(sc.Rules) == 0 {
				t.Fatal("scenario lists no rules")
			}
			if len(sc.Checks) == 0 {
				t.Fatal("scenario has no checks")
			}
			run(t, sc)
		})
	}
}
