package engine

// None marks "no owner" / "no target".
const None = -1

// Specialist is one specialist unit. Kind matches an id in spec/specialists.json.
type Specialist struct {
	ID        int    `json:"id"`
	Kind      string `json:"kind"`
	Owner     int    `json:"owner"`
	CaptiveOf int    `json:"captive_of"` // None when free
	Dead      bool   `json:"-"`
}

// Free reports whether the specialist can act. R-SPEC-0, R-COMBAT-7
func (s *Specialist) Free() bool { return s.CaptiveOf == None && !s.Dead }

// Port is a fixed map location.
type Port struct {
	ID             int
	X, Y           float64
	Kind           Kind
	Owner          int
	Crew           int
	Shield         float64
	ShieldOn       bool
	Specs          []*Specialist
	NextProduction float64
	NextPayout     float64 // only meaningful for rigs
}

// Ship is a vessel in transit.
type Ship struct {
	ID         int
	Owner      int
	Crew       int
	Specs      []*Specialist
	X, Y       float64
	Gift       bool
	TargetPort int // None when intercepting
	TargetShip int // None when heading to a port
	Src        int // launch port; None after a redirect
	Length     float64
	Progress   float64
	LaunchedAt float64
	OrderedAt  float64 // when the launch was ordered. R-PACT-2
	AimedAt    int     // owner of the target (port or ship) when ordered. R-PACT-2
}

// Player is one seat in the game.
type Player struct {
	ID           int
	Name         string
	Ore          float64
	Alive        bool
	EliminatedAt float64
	RigsBuilt    int
	NextHire     float64
	Backers      map[int]bool
	Commodore    *Specialist
	Offers       []string // open hire offer awaiting a choice (deferred hirers)
}

type pendingLaunch struct {
	ExecuteAt  float64 `json:"execute_at"`
	Owner      int     `json:"owner"`
	Src        int     `json:"src"`
	Crew       int     `json:"crew"`
	SpecIDs    []int   `json:"spec_ids"`
	Gift       bool    `json:"gift"`
	TargetPort int     `json:"target_port"`
	TargetShip int     `json:"target_ship"`
	OrderID    int     `json:"order_id"`
	OrderedAt  float64 `json:"ordered_at"`
	AimedAt    int     `json:"-"`
}

// Event is one log entry. Keys: "t", "type", plus type-specific fields.
type Event map[string]any

// Result is the outcome of a finished game.
type Result struct {
	Winner int       `json:"winner"`
	Reason string    `json:"reason"` // "ore" | "last_standing" | "timeout" | "no_survivors"
	Hours  float64   `json:"hours"`
	Ore    []float64 `json:"ore"`
	Ports  []int     `json:"ports"`
	Alive  []bool    `json:"alive"`
}

func removeSpec(list []*Specialist, s *Specialist) []*Specialist {
	for i, x := range list {
		if x == s {
			return append(list[:i:i], list[i+1:]...)
		}
	}
	return list
}

func pruneDead(list []*Specialist) []*Specialist {
	out := list[:0:0]
	for _, s := range list {
		if !s.Dead {
			out = append(out, s)
		}
	}
	return out
}
