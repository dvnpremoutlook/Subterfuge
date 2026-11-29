//go:build js && wasm

// Command tidewasm is the game engine compiled to WebAssembly for the web UI:
// it replays a recorded game from its order log, tick by tick, in a Web
// Worker (ui/static/replay-worker.js). Build it with ui/scripts/build-wasm.sh.
//
// JavaScript API (globals, one game per worker):
//
//	tideLoad(seed: string, config: json, names: json, orders: json) -> error string ("" = ok)
//	tideAppend(orders: json)                      more orders of a live game
//	tideRun(untilH: number, maxTicks: number) -> {t, ticks, done, result}
//	tideTake(data: Uint8Array, offsets: Uint8Array) copies the ticks run since the last take
//	tideTakeSpecs() -> json [[tick, specs], ...]   specialist maps, only when they changed
//
// tideRun reports the byte sizes to allocate for tideTake as dataBytes and
// offsetBytes. Each tick is a frames.Floats record; offsets are uint32 float
// indexes of each tick's start within data.
package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"syscall/js"

	"tidebound/engine"
	"tidebound/frames"
)

var (
	game      *engine.Game
	bots      []engine.Bot
	data      []float32
	offsets   []uint32
	specs     [][2]any
	lastSpecs string
	tick      int
)

func load(_ js.Value, a []js.Value) any {
	seed, err := strconv.ParseInt(a[0].String(), 10, 64)
	if err != nil {
		return "bad seed: " + err.Error()
	}
	cfg := engine.DefaultConfig()
	if err := json.Unmarshal([]byte(a[1].String()), cfg); err != nil {
		return "bad config: " + err.Error()
	}
	var names []string
	if err := json.Unmarshal([]byte(a[2].String()), &names); err != nil {
		return "bad names: " + err.Error()
	}
	var log []engine.OrderRec
	if err := json.Unmarshal([]byte(a[3].String()), &log); err != nil {
		return "bad orders: " + err.Error()
	}
	bots = engine.NewReplayBots(len(names), log)
	game = engine.New(bots, seed, cfg, names)
	data, offsets, specs, lastSpecs, tick = nil, nil, nil, "", 0
	record() // the starting position is tick 0
	return ""
}

func appendOrders(_ js.Value, a []js.Value) any {
	var log []engine.OrderRec
	if err := json.Unmarshal([]byte(a[0].String()), &log); err != nil {
		return "bad orders: " + err.Error()
	}
	for _, r := range log {
		if r.P >= 0 && r.P < len(bots) {
			bots[r.P].(*engine.ReplayBot).Append(r)
		}
	}
	return ""
}

// record stores the current state as the next tick.
func record() {
	obs := game.Observe(engine.None)
	offsets = append(offsets, uint32(len(data)))
	data = frames.Floats(obs, data)
	f := frames.Compact(obs)
	b, _ := json.Marshal(f.Specs)
	if s := string(b); s != lastSpecs {
		lastSpecs = s
		specs = append(specs, [2]any{tick, json.RawMessage(b)})
	}
	tick++
}

func run(_ js.Value, a []js.Value) any {
	until, max := a[0].Float(), a[1].Int()
	for n := 0; n < max && game.Result == nil && game.T+1e-9 < until; n++ {
		game.Step()
		record()
	}
	out := map[string]any{"t": game.T, "ticks": tick, "done": game.Result != nil,
		"dataBytes": 4 * len(data), "offsetBytes": 4 * len(offsets)}
	if game.Result != nil {
		b, _ := json.Marshal(game.Result)
		out["result"] = string(b)
	}
	return js.ValueOf(out)
}

func take(_ js.Value, a []js.Value) any {
	db := make([]byte, 4*len(data))
	for i, v := range data {
		binary.LittleEndian.PutUint32(db[4*i:], math.Float32bits(v))
	}
	ob := make([]byte, 4*len(offsets))
	for i, v := range offsets {
		binary.LittleEndian.PutUint32(ob[4*i:], v)
	}
	js.CopyBytesToJS(a[0], db)
	js.CopyBytesToJS(a[1], ob)
	data, offsets = data[:0], offsets[:0]
	return nil
}

func takeSpecs(js.Value, []js.Value) any {
	b, _ := json.Marshal(specs)
	specs = specs[:0]
	return string(b)
}

func main() {
	js.Global().Set("tideLoad", js.FuncOf(load))
	js.Global().Set("tideAppend", js.FuncOf(appendOrders))
	js.Global().Set("tideRun", js.FuncOf(run))
	js.Global().Set("tideTake", js.FuncOf(take))
	js.Global().Set("tideTakeSpecs", js.FuncOf(takeSpecs))
	js.Global().Set("tideReady", true)
	select {}
}
