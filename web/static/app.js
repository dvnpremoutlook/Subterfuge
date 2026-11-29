"use strict";
// Tidebound browser UI. Talks to cmd/tideserver's /api endpoints.

const COLORS = ["#e8b04a", "#4fb3d9", "#e2645a", "#5fc48a", "#b48ce0", "#e88fb8", "#9fd356", "#f2f2f2", "#d98b4f", "#6aa3ff"];
const DORMANT = "#5b7380";
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

const ui = {
  mode: "play",
  meta: { specialists: [], bots: [] },
  specs: {},              // id -> def
  state: null,            // last /api/state response
  next: 0,                // event cursor
  log: [],                // visible events (play mode)
  sel: null,              // {type: "port"|"ship", id}
  aim: null,              // {src, crew, specs, gift} while choosing a target
  draft: { crew: null, specs: new Set(), gift: false, port: -1 },
  replay: null,           // {snapshots, events, meta, result}
  rIdx: 0, rPlay: false,
  view: { s: 1, ox: 0, oy: 0 },
};

// ---------------------------------------------------------------- api
async function api(path, body) {
  const opt = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  const r = await fetch(path, opt);
  if (!r.ok) throw new Error(await r.text());
  const ct = r.headers.get("Content-Type") || "";
  return ct.includes("json") ? r.json() : r.text();
}
async function order(o) {
  const r = await api("/api/order", o);
  if (!r.ok) flash("Order refused");
  await poll();
  return r.ok;
}

// ---------------------------------------------------------------- helpers
const color = (p) => (p < 0 ? DORMANT : COLORS[p % COLORS.length]);
const specName = (k) => (ui.specs[k] ? ui.specs[k].name : k);
function clock(t) {
  const d = Math.floor(t / 24), h = Math.floor(t % 24), m = Math.floor((t * 60) % 60);
  return `Day ${d} · ${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;
}
function fmtH(h) {
  if (h < 0) return "–";
  const hh = Math.floor(h), mm = Math.round((h - hh) * 60);
  return hh ? `${hh}h ${mm}m` : `${mm}m`;
}
function obsNow() {
  if (ui.mode === "replay") return ui.replay ? ui.replay.snapshots[ui.rIdx] : null;
  return ui.state ? ui.state.obs : null;
}
function me() { return ui.mode === "play" && ui.state ? ui.state.human : -1; }
function pname(obs, p) { return p < 0 ? "nobody" : (obs.players[p] ? obs.players[p].name : `P${p}`); }
function wrapD(d, m, wrap) { if (!wrap) return d; d = ((d + m / 2) % m + m) % m; return d - m / 2; }
let flashTimer;
function flash(msg) {
  const h = $("hint");
  h.textContent = msg; h.classList.remove("hidden");
  clearTimeout(flashTimer); flashTimer = setTimeout(() => { if (!ui.aim) h.classList.add("hidden"); }, 1800);
}

// ---------------------------------------------------------------- drawing
const cv = $("map"), cx = cv.getContext("2d");
function resize() {
  const r = cv.getBoundingClientRect(), dpr = window.devicePixelRatio || 1;
  cv.width = Math.round(r.width * dpr); cv.height = Math.round(r.height * dpr);
  cx.setTransform(dpr, 0, 0, dpr, 0, 0);
  draw();
}
window.addEventListener("resize", resize);

function layout(obs) {
  const r = cv.getBoundingClientRect(), pad = 28;
  const s = Math.min((r.width - 2 * pad) / obs.w, (r.height - 2 * pad) / obs.h);
  ui.view = { s, ox: (r.width - obs.w * s) / 2, oy: (r.height - obs.h * s) / 2 };
}
const X = (x) => ui.view.ox + x * ui.view.s;
const Y = (y) => ui.view.oy + y * ui.view.s;
const portR = () => Math.max(7, Math.min(16, ui.view.s * 1.3));

function draw() {
  const obs = obsNow();
  const r = cv.getBoundingClientRect();
  cx.clearRect(0, 0, r.width, r.height);
  if (!obs) return;
  layout(obs);
  const { s } = ui.view, W = obs.w * s, H = obs.h * s, mine = me();

  // sea (fog outside sonar when playing)
  cx.fillStyle = mine >= 0 ? "#081620" : "#0f2a38";
  cx.fillRect(X(0), Y(0), W, H);
  if (mine >= 0) {
    cx.save(); cx.beginPath(); cx.rect(X(0), Y(0), W, H); cx.clip();
    cx.fillStyle = "#103042";
    for (const p of obs.ports) if (p.owner === mine && p.sonar) {
      for (const [dx, dy] of wrapCopies(obs, p.x, p.y, p.sonar)) {
        cx.beginPath(); cx.arc(X(p.x + dx), Y(p.y + dy), p.sonar * s, 0, Math.PI * 2); cx.fill();
      }
    }
    cx.restore();
  }
  // chart grid
  cx.strokeStyle = "rgba(134,161,173,.08)"; cx.lineWidth = 1;
  for (let g = 0; g <= obs.w; g += 10) { cx.beginPath(); cx.moveTo(X(g), Y(0)); cx.lineTo(X(g), Y(obs.h)); cx.stroke(); }
  for (let g = 0; g <= obs.h; g += 10) { cx.beginPath(); cx.moveTo(X(0), Y(g)); cx.lineTo(X(obs.w), Y(g)); cx.stroke(); }
  cx.strokeStyle = "#22404f"; cx.strokeRect(X(0), Y(0), W, H);

  const shipsById = {};
  for (const sh of obs.ships) shipsById[sh.id] = sh;
  cx.save(); cx.beginPath(); cx.rect(X(0) - 30, Y(0) - 30, W + 60, H + 60); cx.clip();

  // routes
  cx.setLineDash([4, 5]); cx.lineWidth = 1.2;
  for (const sh of obs.ships) {
    if (mine >= 0 && sh.owner !== mine) continue;
    let tx, ty;
    if (sh.target_port >= 0) { tx = obs.ports[sh.target_port].x; ty = obs.ports[sh.target_port].y; }
    else if (shipsById[sh.target_ship]) { tx = shipsById[sh.target_ship].x; ty = shipsById[sh.target_ship].y; }
    else continue;
    const dx = wrapD(tx - sh.x, obs.w, obs.wrap), dy = wrapD(ty - sh.y, obs.h, obs.wrap);
    cx.strokeStyle = color(sh.owner) + "99";
    cx.beginPath(); cx.moveTo(X(sh.x), Y(sh.y)); cx.lineTo(X(sh.x + dx), Y(sh.y + dy)); cx.stroke();
  }
  cx.setLineDash([]);

  // ports
  const R = portR();
  for (const p of obs.ports) drawPort(p, R, mine);

  // ships
  for (const sh of obs.ships) drawShip(obs, sh, shipsById);

  cx.restore();

  // selection
  if (ui.sel) {
    const t = ui.sel.type === "port" ? obs.ports[ui.sel.id] : shipsById[ui.sel.id];
    if (t) {
      cx.strokeStyle = "#ffffff"; cx.lineWidth = 2;
      cx.beginPath(); cx.arc(X(t.x), Y(t.y), (ui.sel.type === "port" ? R : 8) + 6, 0, Math.PI * 2); cx.stroke();
    }
  }
  if (ui.aim) {
    const p = obs.ports[ui.aim.src];
    cx.strokeStyle = "#e8b04a"; cx.lineWidth = 2; cx.setLineDash([6, 4]);
    cx.beginPath(); cx.arc(X(p.x), Y(p.y), R + 10, 0, Math.PI * 2); cx.stroke(); cx.setLineDash([]);
  }
}

function wrapCopies(obs, x, y, r) {
  const out = [[0, 0]];
  if (!obs.wrap) return out;
  const xs = [0], ys = [0];
  if (x - r < 0) xs.push(obs.w); if (x + r > obs.w) xs.push(-obs.w);
  if (y - r < 0) ys.push(obs.h); if (y + r > obs.h) ys.push(-obs.h);
  for (const a of xs) for (const b of ys) if (a || b) out.push([a, b]);
  return out;
}

function shapePath(kind, x, y, r) {
  cx.beginPath();
  if (kind === "shipyard") {
    const k = r * 0.9; cx.roundRect(x - k, y - k, 2 * k, 2 * k, 3);
  } else if (kind === "reactor") {
    cx.arc(x, y, r, 0, Math.PI * 2);
  } else { // rig: hexagon
    for (let i = 0; i < 6; i++) {
      const a = Math.PI / 6 + (i * Math.PI) / 3;
      const px = x + r * 1.05 * Math.cos(a), py = y + r * 1.05 * Math.sin(a);
      i ? cx.lineTo(px, py) : cx.moveTo(px, py);
    }
    cx.closePath();
  }
}

function drawPort(p, R, mine) {
  const x = X(p.x), y = Y(p.y), col = color(p.owner);
  cx.globalAlpha = p.visible ? 1 : 0.55;
  shapePath(p.kind, x, y, R);
  cx.fillStyle = p.owner < 0 ? "#1c3644" : col + "33";
  cx.fill();
  cx.lineWidth = 2; cx.strokeStyle = col; cx.stroke();
  // kind glyph
  cx.fillStyle = col; cx.font = `600 ${Math.round(R * 0.9)}px system-ui`; cx.textAlign = "center"; cx.textBaseline = "middle";
  cx.fillText(p.kind === "shipyard" ? "⚓" : p.kind === "reactor" ? "ϟ" : "◆", x, y + 1);
  // shield arc
  if (p.visible && p.max_shield > 0 && p.owner >= 0) {
    cx.strokeStyle = p.shield_on ? "#7fd3ff" : "#7fd3ff55"; cx.lineWidth = 2.5;
    cx.beginPath(); cx.arc(x, y, R + 4, -Math.PI / 2, -Math.PI / 2 + (Math.PI * 2 * p.shield) / p.max_shield); cx.stroke();
  }
  // crew label
  cx.font = `600 12px system-ui`; cx.fillStyle = "#dfe9ee"; cx.textBaseline = "top";
  cx.fillText(p.visible ? String(p.crew) : "?", x, y + R + 6);
  // specialist pips
  const sp = (p.specs || []).filter((s) => !s.captive);
  if (sp.length) {
    const hasLeader = sp.some((s) => s.kind === "commodore");
    cx.fillStyle = hasLeader ? "#ffd37a" : "#dfe9ee";
    const n = Math.min(sp.length, 6);
    for (let i = 0; i < n; i++) { cx.beginPath(); cx.arc(x - (n - 1) * 3.5 + i * 7, y - R - 8, 2.6, 0, Math.PI * 2); cx.fill(); }
    if (hasLeader) { cx.font = "11px system-ui"; cx.textBaseline = "bottom"; cx.fillText("★", x, y - R - 11); }
  }
  cx.globalAlpha = 1;
}

function drawShip(obs, sh, byId) {
  let tx, ty;
  if (sh.target_port >= 0) { tx = obs.ports[sh.target_port].x; ty = obs.ports[sh.target_port].y; }
  else if (byId[sh.target_ship]) { tx = byId[sh.target_ship].x; ty = byId[sh.target_ship].y; }
  else { tx = sh.x + 1; ty = sh.y; }
  const a = Math.atan2(wrapD(ty - sh.y, obs.h, obs.wrap), wrapD(tx - sh.x, obs.w, obs.wrap));
  const x = X(sh.x), y = Y(sh.y), col = color(sh.owner);
  cx.save(); cx.translate(x, y); cx.rotate(a);
  cx.beginPath(); cx.moveTo(9, 0); cx.lineTo(-6, -5.5); cx.lineTo(-3, 0); cx.lineTo(-6, 5.5); cx.closePath();
  if (sh.gift) { cx.strokeStyle = col; cx.lineWidth = 1.6; cx.stroke(); } else { cx.fillStyle = col; cx.fill(); }
  cx.restore();
  cx.font = "600 11px system-ui"; cx.fillStyle = col; cx.textAlign = "left"; cx.textBaseline = "middle";
  cx.fillText(String(sh.crew) + (sh.specs && sh.specs.length ? ` +${sh.specs.length}` : ""), x + 10, y - 8);
}

// ---------------------------------------------------------------- picking
cv.addEventListener("click", (ev) => {
  const obs = obsNow(); if (!obs) return;
  const r = cv.getBoundingClientRect(), mx = ev.clientX - r.left, my = ev.clientY - r.top;
  let hit = null, best = 1e9;
  for (const sh of obs.ships) {
    const d = Math.hypot(X(sh.x) - mx, Y(sh.y) - my);
    if (d < 12 && d < best) { hit = { type: "ship", id: sh.id }; best = d; }
  }
  if (!hit) for (const p of obs.ports) {
    const d = Math.hypot(X(p.x) - mx, Y(p.y) - my);
    if (d < portR() + 6 && d < best) { hit = { type: "port", id: p.id }; best = d; }
  }
  if (ui.aim && hit) return fire(obs, hit);
  ui.sel = hit;
  if (!hit || hit.type !== "port" || hit.id !== ui.draft.port) ui.draft = { crew: null, specs: new Set(), gift: false, port: hit && hit.type === "port" ? hit.id : -1 };
  renderSide(); draw();
});
document.addEventListener("keydown", (ev) => {
  if (ev.target.tagName === "INPUT") return;
  if (ev.key === "Escape" && ui.aim) { endAim(); }
  if (ev.key === " " && ui.mode === "play") { ev.preventDefault(); togglePause(); }
});

function startAim() {
  const p = ui.sel && ui.sel.type === "port" ? ui.sel.id : -1;
  if (p < 0) return;
  ui.aim = { src: p, crew: ui.draft.crew ?? 0, specs: [...ui.draft.specs], gift: ui.draft.gift };
  const h = $("hint");
  h.textContent = ui.draft.gift ? "Click a player's port to gift to · Esc to cancel" : "Click a target port, or an enemy ship to intercept · Esc to cancel";
  h.classList.remove("hidden"); draw();
}
function endAim() { ui.aim = null; $("hint").classList.add("hidden"); draw(); }
async function fire(obs, hit) {
  const a = ui.aim; endAim();
  if (hit.type === "port") {
    if (hit.id === a.src) return;
    await order({ type: "launch", src: a.src, target: hit.id, crew: a.crew, specs: a.specs, gift: a.gift });
  } else {
    await order({ type: "intercept", src: a.src, ship: hit.id, crew: a.crew, specs: a.specs });
  }
  ui.draft.specs = new Set(); ui.draft.crew = null; renderSide();
}

// ---------------------------------------------------------------- side panels
function specRow(s, selectable) {
  const d = ui.specs[s.kind] || { name: s.kind, role: "", summary: "" };
  const chk = selectable ? `<input type="checkbox" data-spec="${s.id}" ${ui.draft.specs.has(s.id) ? "checked" : ""}>` : "";
  return `<label class="spec ${s.captive ? "captive" : ""}" title="${esc(d.summary)}">${chk}<div><span class="name">${esc(d.name)}</span> <span class="role">${esc(d.role)}</span><div class="small muted">${esc(d.summary)}</div></div></label>`;
}

function renderSide() {
  const obs = obsNow(), mine = me();
  if (!obs) return;
  $("clock").textContent = clock(obs.t);

  // me card
  const mc = $("me-card");
  if (mine >= 0) {
    const p = obs.players[mine];
    const pend = (obs.pending || []).map((x) => `<div class="row small"><span>→ ${x.target_port >= 0 ? "port " + x.target_port : "ship " + x.target_ship} · ${x.crew} crew${x.gift ? " (gift)" : ""}</span><button data-cancel="${x.order_id}">Cancel</button></div>`).join("");
    mc.innerHTML = `<h3><span class="swatch" style="background:${color(mine)}"></span>${esc(p.name)}</h3>
      <div class="stats"><div class="stat"><b>${p.ore.toFixed(1)}</b><span>ore / 200</span></div>
      <div class="stat"><b>${obs.total_crew}</b><span>crew / ${obs.cap}</span></div>
      <div class="stat"><b>+${p.ore_rate}</b><span>ore / day</span></div></div>
      <div class="bar"><div style="width:${Math.min(100, p.ore / 2)}%"></div></div>
      <div class="small muted" style="margin-top:6px">Next hire ${obs.next_hire > obs.t ? "in " + fmtH(obs.next_hire - obs.t) : "waiting for the Commodore"} · next rig costs ${obs.rig_cost} crew</div>${pend}`;
    mc.hidden = false;
  } else {
    const res = ui.mode === "replay" && ui.replay ? ui.replay.result : obs.result;
    mc.innerHTML = `<h3>Spectating</h3><div class="small muted">${ui.mode === "replay" && ui.replay ? `Seed ${ui.replay.meta.seed} · snapshot ${ui.rIdx + 1}/${ui.replay.snapshots.length}` : "Full map view"}</div>${res ? `<div class="small" style="margin-top:6px">Result: ${esc(pname(obs, res.winner))} wins (${esc(res.reason)}) at ${clock(res.hours)}</div>` : ""}`;
  }

  // hire offers
  const oc = $("offers-card");
  if (mine >= 0 && obs.offers && obs.offers.length) {
    oc.hidden = false;
    oc.innerHTML = `<h3>Hire a specialist</h3>` + obs.offers.map((k) => {
      const d = ui.specs[k] || { name: k, summary: "", role: "" };
      return `<div class="offer" data-hire="${esc(k)}"><span class="name"><b>${esc(d.name)}</b></span> <span class="role">${esc(d.role)}</span><div class="small muted">${esc(d.summary)}</div></div>`;
    }).join("") + `<div class="actions"><button data-hire="">Decline</button></div>`;
  } else oc.hidden = true;

  // selection
  const sc = $("sel-card");
  sc.innerHTML = selectionHTML(obs, mine);

  // players
  const myOre = mine >= 0 ? obs.players[mine].ore : 0;
  $("players").innerHTML = obs.players.map((p) => {
    const canBack = mine >= 0 && p.id !== mine && p.alive && obs.players[mine].alive && myOre - p.ore >= 20 && !p.backed_by.includes(mine);
    const backers = p.backed_by.length ? ` <span class="small muted">backed by ${p.backed_by.map((b) => esc(pname(obs, b))).join(", ")}</span>` : "";
    return `<div class="row ${p.alive ? "" : "dead"}"><span><span class="swatch" style="background:${color(p.id)}"></span>${esc(p.name)}${backers}</span>
      <span class="small">${p.ore.toFixed(0)} ore · +${p.ore_rate}/d · ${p.ports} ports ${canBack ? `<button data-back="${p.id}" class="small">Back</button>` : ""}</span></div>`;
  }).join("");

  renderDiplomacy(obs, mine);
  renderLog(obs);
}

function renderDiplomacy(obs, mine) {
  const card = $("dip-card");
  const msgs = obs.messages || [], pacts = obs.pacts || [];
  const others = obs.players.filter((p) => p.id !== mine && p.alive);
  card.hidden = mine < 0 && !msgs.length && !pacts.length;
  if (card.hidden) return;
  const live = pacts.filter((k) => k.status === "proposed" || k.status === "active");
  $("pacts").innerHTML = live.map((k) => {
    const who = `${esc(pname(obs, k.a))} & ${esc(pname(obs, k.b))}`;
    let btn = "";
    if (mine >= 0 && k.status === "proposed" && k.b === mine) btn = `<span><button data-accept="${k.id}">Accept</button> <button data-reject="${k.id}">Reject</button></span>`;
    if (mine >= 0 && k.status === "active" && (k.a === mine || k.b === mine) && k.withdrawn_by < 0) btn = `<button data-withdraw="${k.id}">Withdraw</button>`;
    const when = k.status === "active" ? `until ${clock(k.ends_at)}` : `${k.hours} h offered`;
    return `<div class="pact"><span>${k.status === "active" ? "🤝" : "✉️"} ${who} · ${when}</span>${btn}</div>`;
  }).join("") || `<p class="small muted">No pacts.</p>`;
  const chat = $("chat"), atBottom = chat.scrollTop + chat.clientHeight >= chat.scrollHeight - 4;
  chat.innerHTML = msgs.slice(-60).map((m) => `<li class="${m.from === mine ? "mine" : ""}"><time>${clock(m.t).replace("Day ", "D")}</time> <b>${esc(pname(obs, m.from))}</b> → ${m.to < 0 ? "all" : esc(pname(obs, m.to))}: ${m.kind !== "text" ? "<i>" + esc(m.kind) + "</i> " : ""}${esc(m.text || "")}</li>`).join("");
  if (atBottom) chat.scrollTop = chat.scrollHeight;
  $("chat-form").hidden = mine < 0 || !obs.players[mine].alive;
  const sel = $("chat-to"), keep = sel.value;
  const opts = `<option value="-1">Everyone</option>` + others.map((p) => `<option value="${p.id}">${esc(p.name)}</option>`).join("");
  if (sel.dataset.opts !== opts) { sel.innerHTML = opts; sel.dataset.opts = opts; if ([...sel.options].some((o) => o.value === keep)) sel.value = keep; }
}

function selectionHTML(obs, mine) {
  if (!ui.sel) return `<p class="muted">Click a port or a ship.</p>`;
  if (ui.sel.type === "ship") {
    const sh = obs.ships.find((s) => s.id === ui.sel.id);
    if (!sh) return `<p class="muted">That ship is gone or out of sight.</p>`;
    const tgt = sh.target_port >= 0 ? `port ${sh.target_port} (${esc(pname(obs, obs.ports[sh.target_port].owner))})` : `ship ${sh.target_ship}`;
    return `<h4><span class="swatch" style="background:${color(sh.owner)}"></span>Ship ${sh.id}${sh.gift ? " · gift" : ""}</h4>
      <div class="row"><span class="muted">Owner</span><span>${esc(pname(obs, sh.owner))}</span></div>
      <div class="row"><span class="muted">Crew</span><span>${sh.crew}</span></div>
      <div class="row"><span class="muted">Heading</span><span>${tgt}</span></div>
      <div class="row"><span class="muted">Arrives in</span><span>${fmtH(sh.eta)}</span></div>
      <div class="row"><span class="muted">Speed</span><span>${sh.speed.toFixed(2)} /h</span></div>
      ${(sh.specs || []).map((s) => specRow(s, false)).join("")}
      ${mine >= 0 && sh.owner !== mine ? `<p class="small muted">To intercept: select one of your ports, choose crew, press Send, then click this ship.</p>` : ""}`;
  }
  const p = obs.ports[ui.sel.id];
  const own = mine >= 0 && p.owner === mine;
  const kind = { shipyard: "Shipyard", reactor: "Reactor", rig: "Rig" }[p.kind];
  let h = `<h4><span class="swatch" style="background:${color(p.owner)}"></span>${kind} ${p.id}</h4>
    <div class="row"><span class="muted">Owner</span><span>${esc(pname(obs, p.owner))}</span></div>`;
  if (p.visible) {
    h += `<div class="row"><span class="muted">Crew</span><span>${p.crew}</span></div>
      <div class="row"><span class="muted">Shield</span><span>${p.shield.toFixed(1)} / ${p.max_shield}${p.shield_on ? "" : " (off)"}</span></div>`;
  } else h += `<p class="small muted">Out of sonar range: crew and shield unknown.</p>`;
  const specs = p.specs || [];
  if (specs.length) h += `<h3 style="margin-top:8px">Specialists</h3>` + specs.map((s) => specRow(s, own && !s.captive && s.owner === mine)).join("");
  if (own) {
    const crew = ui.draft.crew ?? Math.min(p.crew, Math.max(0, p.crew));
    if (ui.draft.crew === null) ui.draft.crew = crew;
    h += `<div class="crewrow"><span class="muted small">Send</span><input type="range" id="crew-range" min="0" max="${p.crew}" value="${Math.min(crew, p.crew)}"><input type="number" id="crew-num" min="0" max="${p.crew}" value="${Math.min(crew, p.crew)}"></div>
      <label class="small"><input type="checkbox" id="gift" ${ui.draft.gift ? "checked" : ""}> Send as a gift</label>
      <div class="actions"><button class="primary" id="btn-send">Send…</button>
      <button id="btn-rig" ${p.kind === "rig" || p.crew < obs.rig_cost ? "disabled" : ""}>Build rig (${obs.rig_cost})</button>
      <button id="btn-shield">${p.shield_on ? "Shield off" : "Shield on"}</button></div>`;
  }
  return h;
}

function evText(obs, e) {
  const n = (p) => esc(pname(obs, p));
  switch (e.type) {
    case "launch": return e.intercept >= 0 ? `${n(e.player)} launched ${e.crew} to intercept ship ${e.intercept}` : `${n(e.player)} launched ${e.crew} crew from port ${e.src} to port ${e.to}${e.gift ? " (gift)" : ""}`;
    case "arrive": return `${n(e.player)}'s ship reached port ${e.port} (+${e.crew})`;
    case "combat": return `Battle at port ${e.port}: ${n(e.attacker)} (${e.att}) vs ${n(e.defender)} (${e.dfn}) — ${n(e.winner)} wins`;
    case "ship_combat": return `Ships clashed: ${n(e.a)} (${e.a_crew}) vs ${n(e.b)} (${e.b_crew}) — ${e.winner < 0 ? "both sank" : n(e.winner) + " wins"}`;
    case "capture": return `${n(e.to)} took ${e.kind} ${e.port}${e.from >= 0 ? " from " + n(e.from) : ""}`;
    case "gift": return `${n(e.from)} gifted ${e.crew} crew to ${n(e.to)}`;
    case "gift_taken": return `A gift ship was seized by ${n(e.to)}`;
    case "build_rig": return `${n(e.player)} built a rig at port ${e.port}`;
    case "rig_lost": return `${n(e.player)} lost a rig and ${e.ore_lost} ore`;
    case "hire": return `${n(e.player)} hired a ${esc(specName(e.kind))}`;
    case "offer": return `New specialists are available to hire`;
    case "escape": return `${e.count} of ${n(e.player)}'s specialists escaped port ${e.port}`;
    case "back": return `${n(e.player)} is now backing ${n(e.target)}`;
    case "eliminated": return `${n(e.player)} was eliminated (${esc(e.why)})`;
    case "message": return `${n(e.from)} → ${e.to < 0 ? "everyone" : n(e.to)}: ${e.kind === "text" ? "" : "<i>" + esc(e.kind) + "</i> "}${esc(e.text || "")}`;
    case "pact": return `Pact ${e.pact} between ${n(e.a)} and ${n(e.b)}: ${esc(e.status)}`;
    case "pact_broken": return `<b>${n(e.by)} broke pact ${e.pact} with ${n(e.against)}</b>`;
    case "pact_withdraw": return `${n(e.by)} gave notice on pact ${e.pact}`;
    case "pact_bounce": return `${n(e.player)}'s ship turned back: a binding pact`;
    case "game_over": return `<b>Game over: ${e.winner >= 0 ? n(e.winner) + " wins" : "no winner"} (${esc(e.reason)})</b>`;
  }
  return esc(e.type);
}

function renderLog(obs) {
  let evs;
  if (ui.mode === "replay") evs = ui.replay ? ui.replay.events.filter((e) => e.t <= obs.t && e.type !== "launch" && e.type !== "arrive") : [];
  else evs = ui.log;
  const last = evs.slice(-120).reverse();
  $("log").innerHTML = last.map((e) => `<li><time>${clock(e.t).replace("Day ", "D")}</time>${evText(obs, e)}</li>`).join("");
  const res = ui.mode === "play" ? obs.result : null;
  const b = $("banner");
  if (res) { b.innerHTML = `${res.winner >= 0 ? esc(pname(obs, res.winner)) + " wins" : "No winner"} · ${esc(res.reason)}<div class="small muted">Press “New game” to play again</div>`; b.classList.remove("hidden"); }
  else b.classList.add("hidden");
}

$("side").addEventListener("click", async (ev) => {
  const t = ev.target.closest("[data-cancel],[data-hire],[data-back],[data-accept],[data-reject],[data-withdraw],#btn-say,#btn-propose,#btn-send,#btn-rig,#btn-shield");
  if (!t) return;
  const obs = obsNow();
  if (t.dataset.accept) return order({ type: "accept", pact: +t.dataset.accept });
  if (t.dataset.reject) return order({ type: "reject", pact: +t.dataset.reject });
  if (t.dataset.withdraw) return order({ type: "withdraw", pact: +t.dataset.withdraw });
  if (t.id === "btn-say" || t.id === "btn-propose") {
    const to = +$("chat-to").value, text = $("chat-text").value.trim();
    if (t.id === "btn-propose" && to < 0) return flash("Pick one player to offer peace to");
    if (t.id === "btn-say" && !text) return;
    const ok = await order(t.id === "btn-say" ? { type: "say", target: to, text } : { type: "propose", target: to, hours: 48, text });
    if (ok) $("chat-text").value = "";
    return;
  }
  if (t.dataset.cancel) return order({ type: "cancel", order: +t.dataset.cancel });
  if (t.dataset.hire !== undefined) return order({ type: "hire", kind: t.dataset.hire });
  if (t.dataset.back) return order({ type: "back", target: +t.dataset.back });
  if (t.id === "btn-send") return startAim();
  if (t.id === "btn-rig") return order({ type: "rig", target: ui.sel.id });
  if (t.id === "btn-shield") return order({ type: "shield", target: ui.sel.id, on: !obs.ports[ui.sel.id].shield_on });
});
$("side").addEventListener("input", (ev) => {
  const t = ev.target;
  if (t.id === "crew-range" || t.id === "crew-num") {
    ui.draft.crew = Math.max(0, +t.value || 0);
    const other = $(t.id === "crew-range" ? "crew-num" : "crew-range"); if (other) other.value = ui.draft.crew;
  } else if (t.id === "gift") ui.draft.gift = t.checked;
  else if (t.dataset.spec) { const id = +t.dataset.spec; t.checked ? ui.draft.specs.add(id) : ui.draft.specs.delete(id); }
});

// ---------------------------------------------------------------- play mode
let polling = false;
async function poll() {
  if (polling || ui.mode !== "play") return;
  polling = true;
  try {
    const st = await api(`/api/state?since=${ui.next}`);
    if (st) {
      if (ui.state && st.seed !== ui.state.seed) ui.log = [];
      if (st.next < ui.next) ui.log = [];
      ui.state = st; ui.next = st.next;
      ui.log.push(...st.events.filter((e) => e.type !== "arrive"));
      if (ui.log.length > 400) ui.log = ui.log.slice(-400);
      $("btn-pause").textContent = st.paused ? "▶" : "❚❚";
      $("speed").value = String(st.speed);
      const editing = document.activeElement && document.activeElement.closest && document.activeElement.closest("#sel-card");
      if (!editing) renderSide(); else { $("clock").textContent = clock(st.obs.t); renderLog(st.obs); }
      draw();
    }
  } catch (e) { console.warn(e); }
  polling = false;
}
setInterval(poll, 300);

async function togglePause() { await api("/api/control", { paused: !(ui.state && ui.state.paused) }); poll(); }
$("btn-pause").onclick = togglePause;
$("speed").onchange = (e) => api("/api/control", { speed: +e.target.value });
$("btn-step").onclick = async () => { await api("/api/control", { step: 1 }); poll(); };
$("btn-new").onclick = () => { $("nf-botnames").textContent = "Bots: " + ui.meta.bots.join(", "); $("new-dialog").showModal(); };
$("new-form").addEventListener("submit", async (ev) => {
  if (ev.submitter && ev.submitter.value !== "ok") return;
  const seed = $("nf-seed").value.trim();
  const body = { human: $("nf-human").checked, name: $("nf-name").value.trim(), bots: $("nf-bots").value.split(",").map((s) => s.trim()).filter(Boolean), speed: +$("speed").value };
  if (seed) body.seed = +seed;
  try { await api("/api/new", body); } catch (e) { alert(e.message); return; }
  ui.sel = null; ui.aim = null; ui.log = []; ui.next = 0; ui.state = null;
  await poll();
});

// ---------------------------------------------------------------- replay mode
function setMode(m) {
  ui.mode = m; ui.sel = null; endAim();
  $("tab-play").classList.toggle("active", m === "play");
  $("tab-replay").classList.toggle("active", m === "replay");
  $("play-controls").classList.toggle("hidden", m !== "play");
  $("replay-controls").classList.toggle("hidden", m !== "replay");
  if (m === "play") poll(); else if (!ui.replay) generateReplay(); else { renderSide(); draw(); }
}
$("tab-play").onclick = () => setMode("play");
$("tab-replay").onclick = () => setMode("replay");
function loadReplay(data) {
  if (!data || !data.snapshots || !data.snapshots.length) { alert("Not a Tidebound replay file"); return; }
  ui.replay = data; ui.rIdx = 0; ui.rPlay = false;
  $("rp-scrub").max = data.snapshots.length - 1; $("rp-scrub").value = 0; $("rp-play").textContent = "▶";
  renderSide(); draw();
}
async function generateReplay() {
  $("clock").textContent = "Simulating…";
  try { loadReplay(await api("/api/replay")); } catch (e) { alert(e.message); }
}
$("rp-gen").onclick = generateReplay;
$("rp-load").onclick = () => $("rp-file").click();
$("rp-file").onchange = async (ev) => {
  const f = ev.target.files[0]; if (!f) return;
  try { loadReplay(JSON.parse(await f.text())); } catch (e) { alert("Could not read replay: " + e.message); }
  ev.target.value = "";
};
$("rp-scrub").oninput = (ev) => { ui.rIdx = +ev.target.value; renderSide(); draw(); };
$("rp-play").onclick = () => { ui.rPlay = !ui.rPlay; $("rp-play").textContent = ui.rPlay ? "❚❚" : "▶"; };
setInterval(() => {
  if (ui.mode !== "replay" || !ui.rPlay || !ui.replay) return;
  if (ui.rIdx >= ui.replay.snapshots.length - 1) { ui.rPlay = false; $("rp-play").textContent = "▶"; return; }
  ui.rIdx++; $("rp-scrub").value = ui.rIdx; renderSide(); draw();
}, 120);

// ---------------------------------------------------------------- rules
function md(src) {
  const inline = (s) => esc(s).replace(/\*\*(.+?)\*\*/g, "<b>$1</b>").replace(/`(.+?)`/g, "<code>$1</code>");
  const out = []; let list = false, table = false;
  for (const raw of src.split("\n")) {
    const line = raw.replace(/\s+$/, "");
    if (/^\s*-\s+/.test(line)) { if (!list) { out.push("<ul>"); list = true; } out.push("<li>" + inline(line.replace(/^\s*-\s+/, ""))); continue; }
    if (list && /^\s{2,}\S/.test(line)) { out.push(" " + inline(line.trim())); continue; }
    if (list) { out.push("</ul>"); list = false; }
    if (/^\|/.test(line)) {
      if (/^\|[\s|:-]+\|$/.test(line)) continue;
      if (!table) { out.push("<table>"); table = true; }
      out.push("<tr>" + line.slice(1, -1).split("|").map((c) => "<td>" + inline(c.trim()) + "</td>").join("") + "</tr>"); continue;
    }
    if (table) { out.push("</table>"); table = false; }
    const h = line.match(/^(#{1,4})\s+(.*)/);
    if (h) { out.push(`<h${h[1].length}>${inline(h[2])}</h${h[1].length}>`); continue; }
    if (line.trim()) out.push("<p>" + inline(line) + "</p>");
  }
  if (list) out.push("</ul>"); if (table) out.push("</table>");
  return out.join("\n");
}
$("tab-rules").onclick = async () => {
  $("rules-body").innerHTML = md(await api("/api/rules"));
  $("rules").classList.remove("hidden");
};
$("rules").addEventListener("click", (ev) => { if (ev.target.id === "rules" || ev.target.dataset.close !== undefined) $("rules").classList.add("hidden"); });

// ---------------------------------------------------------------- boot
(async function boot() {
  ui.meta = await api("/api/meta");
  for (const d of ui.meta.specialists) ui.specs[d.id] = d;
  resize();
  poll();
})();
