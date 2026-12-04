package policy

import "math"

// AttackDiag tallies how a learned attack head spreads its probability over
// the kinds of option it is offered: the hint's choice, ordinary attacks,
// attacks that commit the reserve, specialist packages and launching
// nothing. It reads the options (as the policy built them, before any
// diagnostic scaling) and the probabilities the head played with; it
// changes nothing. Counts are of decisions (one pick among options), not
// of options. All covers every decision; First the first attack pick of a
// check-in; Later the picks after it.
type AttackDiag struct {
	All   DiagTally `json:"all"`   // every attack decision
	First DiagTally `json:"first"` // the first pick of a check-in
	Later DiagTally `json:"later"` // later picks (after a launch this check-in)
}

// DiagTally is one group of decisions. Sums; DiagTally.Metrics turns them
// into rates.
type DiagTally struct {
	Decisions float64 `json:"decisions"` // with at least 2 options
	Singles   float64 `json:"singles"`   // with 1 option: no choice (not in the rates)
	Options   float64 `json:"options"`   // summed over decisions, "launch nothing" included
	OptCrew   float64 `json:"opt_crew"`  // crew-only attacks keeping the reserve
	OptPkg    float64 `json:"opt_pkg"`   // package attacks (reserve or not)
	OptRes    float64 `json:"opt_res"`   // attacks committing the reserve (crew-only or package)
	Entropy   float64 `json:"entropy"`   // H(p) / log K, summed

	PNoop      float64 `json:"p_noop"`
	NoopTaken  float64 `json:"noop_taken"`  // sampled (or greedy) choice
	NoopArgmax float64 `json:"noop_argmax"` // launching nothing is the most likely option

	// the hint: an attack option, "launch nothing", or neither marked
	AttackHinted, PHint, HintTaken float64
	HoldHinted, PNoopHoldHinted    float64
	PNoopAttackHinted              float64
	Unhinted                       float64

	ResDec, PRes, ResTaken float64 // decisions offering a reserve attack; total probability on them; taken
	ResRank                float64 // rank of the most likely reserve attack among all options (1 = top)
	GapN, Gap              float64 // log-probability of the best reserve attack minus the best ordinary attack

	PkgDec, PPkg, PkgTaken float64

	// by game phase (hour / game length: thirds): decisions offering a
	// reserve attack and the probability on them
	PhaseResDec, PhasePRes [3]float64
}

// Add tallies one decision at attack pick `pick` of a check-in: the options
// (attack features as built by the policy), each option's probability at
// the temperature it was played and the choice.
func (d *AttackDiag) Add(opts [][]float64, p []float64, chosen, pick int) {
	if len(p) != len(opts) || len(opts) == 0 || len(opts[0]) <= FeatReserve {
		return // not the learned attack features
	}
	d.All.add(opts, p, chosen)
	if pick == 0 {
		d.First.add(opts, p, chosen)
	} else {
		d.Later.add(opts, p, chosen)
	}
}

func (d *DiagTally) add(opts [][]float64, p []float64, chosen int) {
	if len(opts) < 2 {
		d.Singles++
		return
	}
	d.Decisions++
	d.Options += float64(len(opts))
	h := 0.0
	argmax := 0
	for i, q := range p {
		if q > 0 {
			h -= q * math.Log(q)
		}
		if q > p[argmax] {
			argmax = i
		}
	}
	d.Entropy += h / math.Log(float64(len(opts)))
	var pRes, pPkg, bestRes, bestOrd, pNoop float64
	hasRes, hasPkg, hint, holdHint := false, false, -1, false
	for i, o := range opts {
		if o[FeatNoop] > 0 {
			pNoop += p[i]
			if o[FeatHint] > 0 {
				holdHint = true
			}
			if i == chosen {
				d.NoopTaken++
			}
			if i == argmax {
				d.NoopArgmax++
			}
			continue
		}
		if o[FeatReserve] > 0 {
			hasRes = true
			d.OptRes++
			pRes += p[i]
			bestRes = math.Max(bestRes, p[i])
		} else {
			bestOrd = math.Max(bestOrd, p[i])
		}
		if o[FeatPackage] > 0 {
			hasPkg = true
			d.OptPkg++
			pPkg += p[i]
		} else if o[FeatReserve] == 0 {
			d.OptCrew++
		}
		if o[FeatHint] > 0 && hint < 0 {
			hint = i
		}
	}
	d.PNoop += pNoop
	switch {
	case hint >= 0:
		d.AttackHinted++
		d.PHint += p[hint]
		d.PNoopAttackHinted += pNoop
		if chosen == hint {
			d.HintTaken++
		}
	case holdHint:
		d.HoldHinted++
		d.PNoopHoldHinted += pNoop
	default:
		d.Unhinted++
	}
	if hasRes {
		d.ResDec++
		d.PRes += pRes
		if ch := opts[chosen]; ch[FeatNoop] == 0 && ch[FeatReserve] > 0 {
			d.ResTaken++
		}
		rank := 1.0
		for _, q := range p {
			if q > bestRes {
				rank++
			}
		}
		d.ResRank += rank
		if bestOrd > 0 && bestRes > 0 {
			d.GapN++
			d.Gap += math.Log(bestRes) - math.Log(bestOrd)
		}
		ph := min(2, max(0, int(3*opts[0][FeatHour])))
		d.PhaseResDec[ph]++
		d.PhasePRes[ph] += pRes
	}
	if hasPkg {
		d.PkgDec++
		d.PPkg += pPkg
		if ch := opts[chosen]; ch[FeatNoop] == 0 && ch[FeatPackage] > 0 {
			d.PkgTaken++
		}
	}
}

// Merge adds another tally.
func (d *AttackDiag) Merge(o AttackDiag) {
	d.All.merge(o.All)
	d.First.merge(o.First)
	d.Later.merge(o.Later)
}

func (d *DiagTally) merge(o DiagTally) {
	d.Decisions += o.Decisions
	d.Singles += o.Singles
	d.Options += o.Options
	d.OptCrew += o.OptCrew
	d.OptPkg += o.OptPkg
	d.OptRes += o.OptRes
	d.Entropy += o.Entropy
	d.PNoop += o.PNoop
	d.NoopTaken += o.NoopTaken
	d.NoopArgmax += o.NoopArgmax
	d.AttackHinted += o.AttackHinted
	d.PHint += o.PHint
	d.HintTaken += o.HintTaken
	d.HoldHinted += o.HoldHinted
	d.PNoopHoldHinted += o.PNoopHoldHinted
	d.PNoopAttackHinted += o.PNoopAttackHinted
	d.Unhinted += o.Unhinted
	d.ResDec += o.ResDec
	d.PRes += o.PRes
	d.ResTaken += o.ResTaken
	d.ResRank += o.ResRank
	d.GapN += o.GapN
	d.Gap += o.Gap
	d.PkgDec += o.PkgDec
	d.PPkg += o.PPkg
	d.PkgTaken += o.PkgTaken
	for i := range d.PhaseResDec {
		d.PhaseResDec[i] += o.PhaseResDec[i]
		d.PhasePRes[i] += o.PhasePRes[i]
	}
}

// Metrics writes the tallies as rates: all decisions under prefix (e.g.
// "att_"), first picks under prefix+"first_" and later picks under
// prefix+"later_". seatGames, when positive, gives decisions per seat and
// game. Rates whose denominator is zero are left out.
func (d AttackDiag) Metrics(out map[string]float64, prefix string, seatGames float64) {
	d.All.Metrics(out, prefix, seatGames)
	d.First.Metrics(out, prefix+"first_", seatGames)
	d.Later.Metrics(out, prefix+"later_", seatGames)
}

// Metrics writes one tally's rates under prefix.
func (d DiagTally) Metrics(out map[string]float64, prefix string, seatGames float64) {
	put := func(k string, a, b float64) {
		if b > 0 {
			out[prefix+k] = a / b
		}
	}
	put("decisions", d.Decisions, seatGames)
	put("singles", d.Singles, seatGames)
	put("options", d.Options, d.Decisions)
	put("opt_crew", d.OptCrew, d.Decisions)
	put("opt_pkg", d.OptPkg, d.Decisions)
	put("opt_res", d.OptRes, d.Decisions)
	put("entropy", d.Entropy, d.Decisions)
	put("p_noop", d.PNoop, d.Decisions)
	put("noop_taken", d.NoopTaken, d.Decisions)
	put("noop_argmax", d.NoopArgmax, d.Decisions)
	put("hint_dec", d.AttackHinted, d.Decisions)
	put("p_hint", d.PHint, d.AttackHinted)
	put("hint_taken", d.HintTaken, d.AttackHinted)
	put("p_noop_attack_hinted", d.PNoopAttackHinted, d.AttackHinted)
	put("hold_hinted", d.HoldHinted, d.Decisions)
	put("p_noop_hold_hinted", d.PNoopHoldHinted, d.HoldHinted)
	put("unhinted", d.Unhinted, d.Decisions)
	put("res_dec", d.ResDec, d.Decisions)
	put("p_res", d.PRes, d.ResDec)
	put("res_taken", d.ResTaken, d.ResDec)
	put("res_rank", d.ResRank, d.ResDec)
	put("res_gap", d.Gap, d.GapN)
	put("pkg_dec", d.PkgDec, d.Decisions)
	put("p_pkg", d.PPkg, d.PkgDec)
	put("pkg_taken", d.PkgTaken, d.PkgDec)
	for i, ph := range []string{"early", "mid", "late"} {
		put("p_res_"+ph, d.PhasePRes[i], d.PhaseResDec[i])
	}
}
