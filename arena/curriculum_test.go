package arena

import (
	"context"
	"testing"

	"tidebound/learner"
)

// With PairedFixed, fixed lineups only replace recent snapshots: current
// networks sit in the same seats as without them, the share is as set, and
// without fixed lineups the schedule is production's.
func TestPairedFixedSchedule(t *testing.T) {
	prod := &SelfPlay{}
	prod.defaults()
	ctrl := &SelfPlay{PairedFixed: true}
	ctrl.defaults()
	treat := &SelfPlay{PairedFixed: true, Fixed: []Lineup{FreshLineup(), FreshLineup()}}
	treat.defaults()
	count := map[int]int{}
	n := 0
	for seed := int64(0); seed < 4000; seed++ {
		p, c, tr := prod.seatKinds(seed, 3), ctrl.seatKinds(seed, 3), treat.seatKinds(seed, 3)
		for s := range c {
			if p[s] != c[s] {
				t.Fatal("control schedule differs from production")
			}
			if (c[s] == seatCurrent) != (tr[s] == seatCurrent) {
				t.Fatal("current seats differ between arms")
			}
			if c[s] != seatCurrent && c[s] != seatLeague {
				t.Fatal("control got a fixed seat")
			}
			count[tr[s]]++
			n++
		}
		// before the league has a snapshot: no past seats in either arm
		for _, k := range treat.seatKinds(seed, 0) {
			if k != seatCurrent {
				t.Fatal("a fixed seat before the league had a snapshot")
			}
		}
	}
	share := func(k int) float64 { return float64(count[k]) / float64(n) }
	if c := share(seatCurrent); c < 0.78 || c > 0.82 {
		t.Fatalf("current share %.3f", c)
	}
	for _, k := range []int{seatLeague, seatFixed, seatFixed + 1} {
		want := map[int]float64{seatLeague: 0.10, seatFixed: 0.05, seatFixed + 1: 0.05}[k]
		if g := share(k); g < want-0.01 || g > want+0.01 {
			t.Fatalf("kind %d share %.3f, want about %.2f", k, g, want)
		}
	}
	// the unpaired (production) rule still gives fixed seats before the league exists
	old := &SelfPlay{Fixed: []Lineup{FreshLineup()}}
	old.defaults()
	any := false
	for seed := int64(0); seed < 200 && !any; seed++ {
		for _, k := range old.seatKinds(seed, 0) {
			any = any || k >= seatFixed
		}
	}
	if !any {
		t.Fatal("production fixed-league behaviour changed")
	}
}

// A paired curriculum run counts exposure, leaves the fixed lineups' weights
// alone and records training health.
func TestCurriculumRun(t *testing.T) {
	fixed := FreshLineup()
	before := fixed.WeightsHash()
	brains := NewAgentBrains(learner.Config{})
	st := &TrainStats{}
	sp := &SelfPlay{Games: 12, Batch: 4, Parallel: 4, EvalEvery: -1, LeagueEvery: 1, Fixed: []Lineup{fixed}, PairedFixed: true,
		Stats: st, Cfg: cvCfg(), Seed: 9}
	if err := sp.Run(context.Background(), brains); err != nil {
		t.Fatal(err)
	}
	if fixed.WeightsHash() != before {
		t.Fatal("a fixed lineup's weights changed")
	}
	if st.Seats["current"] == 0 || st.Seats["fixed 0"] == 0 || st.Seats["current"]+st.Seats["recent"]+st.Seats["fixed 0"] != 10*st.Games {
		t.Fatalf("seats %v", st.Seats)
	}
	total := 0
	for _, n := range st.CurrentByAgent {
		total += n
	}
	if total != st.Seats["current"] || len(st.CurrentByAgent) != Agents {
		t.Fatalf("current by agent %v", st.CurrentByAgent)
	}
	if _, ok := st.Health["tactics/explained_var"]; !ok || len(st.Late) == 0 {
		t.Fatalf("health %v", st.Health)
	}
	if LineupFrom(brains).WeightsHash() == before {
		t.Fatal("current networks didn't train")
	}
}
