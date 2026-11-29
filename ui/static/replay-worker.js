// Runs the Tidebound engine (WebAssembly, cmd/tidewasm) off the main thread
// and streams replayed ticks back as binary frames. See src/lib/replay.ts.
importScripts('/wasm_exec.js');

const go = new Go();
const ready = WebAssembly.instantiateStreaming(fetch('/tidebound.wasm'), go.importObject).then((r) => {
	go.run(r.instance);
});

let until = 0;
let running = false;

self.onmessage = async (e) => {
	try {
		await ready;
	} catch (err) {
		self.postMessage({ type: 'error', error: 'could not load the engine: ' + err });
		return;
	}
	const m = e.data;
	const err = m.type === 'load' ? tideLoad(m.seed, m.config, m.names, m.orders) : tideAppend(m.orders);
	if (err) {
		self.postMessage({ type: 'error', error: err });
		return;
	}
	until = m.until;
	if (!running) {
		running = true;
		step();
	}
};

function step() {
	const r = tideRun(until, 120); // about 12 game-hours per message
	const data = new Uint8Array(r.dataBytes);
	const offs = new Uint8Array(r.offsetBytes);
	tideTake(data, offs);
	self.postMessage(
		{ type: 'ticks', data: data.buffer, offs: offs.buffer, specs: tideTakeSpecs(), t: r.t, done: r.done, result: r.result ?? null },
		[data.buffer, offs.buffer]
	);
	if (!r.done && r.t + 1e-9 < until) setTimeout(step, 0);
	else running = false;
}
