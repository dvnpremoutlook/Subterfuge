package policy

import "math"

// AttackDiag tallies how a learned attack head spreads its probability over
// the kinds of option it is offered: the hint's choice, attacks that commit
// the reserve, specialist packages and launching nothing. It reads only the
// options and the probabilities the head played with; it changes nothing.
// Counts are of decisions (one pick among options), not of options.
type AttackDiag struct {
	Decisions float64 `json:"decisions"`
	Options   float64 `json:"options"` // summed over decisions, "launch nothing" included

	HintDec, PHint, HintTaken float64 // decisions with a hinted option; probability on it; taken

	ResDec, PRes, ResTaken float64 // decisions offering a reserve attack; summed probability; taken
	ResRank                float64 // rank of the most likely reserve attack among all options (1 = top)
	GapN, Gap              float64 // log-probability of the best reserve attack minus the best ordinary attack

	PkgDec, PPkg, PkgTaken float64 // the same for specialist packages
	PNoop, NoopTaken       float64 // launching nothing

	// by game phase (hour / game length: thirds): decisions offering a
	// reserve attack and the probability on them
	PhaseResDec, PhasePRes [3]float64
}

// Add tallies one decision: the options (attack features), the probability
// of each at the temperature it was played (training: 1) and the choice.
func (d *AttackDiag) Add(opts [][]float64, p []float64, chosen int) {
	if len(opts) < 2 || len(p) != len(opts) || len(opts[0]) <= FeatReserve {
		return // not a decision, or not the learned attack features
	}
	d.Decisions++
	d.Options += float64(len(opts))
	var pRes, pPkg, bestRes, bestOrd float64
	hasRes, hasPkg, hint := false, false, -1
	for i, o := range opts {
		switch {
		case o[FeatNoop] > 0:
			d.PNoop += p[i]
			if i == chosen {
				d.NoopTaken++
			}
			continue
		case o[FeatReserve] > 0:
			hasRes = true
			pRes += p[i]
			bestRes = math.Max(bestRes, p[i])
		default:
			bestOrd = math.Max(bestOrd, p[i])
		}
		if o[FeatPackage] > 0 {
			hasPkg = true
			pPkg += p[i]
		}
		if o[FeatHint] > 0 && hint < 0 {
			hint = i
		}
	}
	if hint >= 0 {
		d.HintDec++
		d.PHint += p[hint]
		if chosen == hint {
			d.HintTaken++
		}
	}
	if hasRes {
		d.ResDec++
		d.PRes += pRes
		ch := opts[chosen]
		if ch[FeatNoop] == 0 && ch[FeatReserve] > 0 {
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
	d.Decisions += o.Decisions
	d.Options += o.Options
	d.HintDec += o.HintDec
	d.PHint += o.PHint
	d.HintTaken += o.HintTaken
	d.ResDec += o.ResDec
	d.PRes += o.PRes
	d.ResTaken += o.ResTaken
	d.ResRank += o.ResRank
	d.GapN += o.GapN
	d.Gap += o.Gap
	d.PkgDec += o.PkgDec
	d.PPkg += o.PPkg
	d.PkgTaken += o.PkgTaken
	d.PNoop += o.PNoop
	d.NoopTaken += o.NoopTaken
	for i := range d.PhaseResDec {
		d.PhaseResDec[i] += o.PhaseResDec[i]
		d.PhasePRes[i] += o.PhasePRes[i]
	}
}

// Metrics writes the tally as rates under prefix (e.g. "att_"); seatGames,
// when positive, gives decisions per seat and game. Rates whose
// denominator is zero are left out.
func (d AttackDiag) Metrics(out map[string]float64, prefix string, seatGames float64) {
	put := func(k string, a, b float64) {
		if b > 0 {
			out[prefix+k] = a / b
		}
	}
	put("decisions", d.Decisions, seatGames)
	put("options", d.Options, d.Decisions)
	put("hint_dec", d.HintDec, d.Decisions)
	put("p_hint", d.PHint, d.HintDec)
	put("hint_taken", d.HintTaken, d.HintDec)
	put("res_dec", d.ResDec, d.Decisions)
	put("p_res", d.PRes, d.ResDec)
	put("res_taken", d.ResTaken, d.ResDec)
	put("res_rank", d.ResRank, d.ResDec)
	put("res_gap", d.Gap, d.GapN)
	put("pkg_dec", d.PkgDec, d.Decisions)
	put("p_pkg", d.PPkg, d.PkgDec)
	put("pkg_taken", d.PkgTaken, d.PkgDec)
	put("p_noop", d.PNoop, d.Decisions)
	put("noop_taken", d.NoopTaken, d.Decisions)
	for i, ph := range []string{"early", "mid", "late"} {
		put("p_res_"+ph, d.PhasePRes[i], d.PhaseResDec[i])
	}
}
