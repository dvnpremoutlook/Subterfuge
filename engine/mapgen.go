package engine

import (
	"math"
	"math/rand"
)

// generate builds a random map. R-MAP-1, R-MAP-2
// Players sit on a jittered grid so starts are spread out; each gets a small
// cluster of ports. Dormant ports fill the rest with a minimum spacing.
func generate(cfg *Config, n int, rng *rand.Rand) (W, H float64, ports []*Port, homes [][]int) {
	side := math.Sqrt(cfg.AreaPerPlayer * float64(n))
	W, H = side, side
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := int(math.Ceil(float64(n) / float64(cols)))
	cw, ch := W/float64(cols), H/float64(rows)
	type cell struct{ c, r int }
	var cells []cell
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			cells = append(cells, cell{c, r})
		}
	}
	rng.Shuffle(len(cells), func(i, j int) { cells[i], cells[j] = cells[j], cells[i] })

	const minGap = 4.0
	ok := func(x, y float64) bool {
		for _, o := range ports {
			dx, dy := math.Abs(o.X-x), math.Abs(o.Y-y)
			if cfg.Wrap {
				dx, dy = math.Min(dx, W-dx), math.Min(dy, H-dy)
			}
			if dx*dx+dy*dy < minGap*minGap {
				return false
			}
		}
		return true
	}
	uni := func(a, b float64) float64 { return a + rng.Float64()*(b-a) }
	mod := func(v, m float64) float64 {
		v = math.Mod(v, m)
		if v < 0 {
			v += m
		}
		return v
	}

	for p := 0; p < n; p++ {
		c := cells[p]
		cx := (float64(c.c)+0.5)*cw + uni(-0.1, 0.1)*cw
		cy := (float64(c.r)+0.5)*ch + uni(-0.1, 0.1)*ch
		var ids []int
		kinds := cfg.StartKinds
		if len(kinds) > cfg.StartPorts {
			kinds = kinds[:cfg.StartPorts]
		}
		for k, kind := range kinds {
			var x, y float64
			for try := 0; try < 200; try++ {
				if k == 0 {
					x, y = cx, cy
				} else {
					a := uni(0, 2*math.Pi)
					d := uni(6, 11)
					x, y = mod(cx+d*math.Cos(a), W), mod(cy+d*math.Sin(a), H)
				}
				if ok(x, y) {
					break
				}
			}
			o := &Port{ID: len(ports), X: x, Y: y, Kind: kind, Owner: p, ShieldOn: true}
			ports = append(ports, o)
			ids = append(ids, o.ID)
		}
		homes = append(homes, ids)
	}

	target := cfg.DormantPerPlayer * n
	total := cfg.DormantShipyardW + cfg.DormantReactorW
	for tries := 0; target > 0 && tries < 20000; tries++ {
		x, y := uni(0, W), uni(0, H)
		if !ok(x, y) {
			continue
		}
		kind := Reactor
		if rng.Float64()*total < cfg.DormantShipyardW {
			kind = Shipyard
		}
		ports = append(ports, &Port{ID: len(ports), X: x, Y: y, Kind: kind, Owner: None, ShieldOn: true})
		target--
	}
	return
}
