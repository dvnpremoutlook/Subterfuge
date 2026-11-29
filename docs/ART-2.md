# Art brief 2: event, map and control icons

The second set of icons for the Tidebound viewer, after
[ART.md](ART.md) (specialists, ports, ships, interface, agents). Paste it
into a Claude chat the same way: everything from **Brief for Claude** to
the end.

Every icon here is already wired into the viewer and simply doesn't show
until its file exists, so you can add them in any order:

| Where it shows | Files |
|---|---|
| Events tab on the game page, one icon per line | `events/*` |
| Gold crown on each Commodore's port on the map | `ui/crown` |
| Zoom buttons on the map (text until the icon exists) | `ui/zoom_in`, `ui/zoom_out`, `ui/fit` |
| "See as", "Follow" and the layer switches under the map | `ui/eye`, `ui/follow`, `ui/territory`, `ui/chat`, `ui/effects` |
| Relations tab: the measure buttons and the betrayal note | `ui/trust`, `ui/fear`, `ui/hostility`, `ui/betray` |
| Name chips everywhere (replaces the current emblems) | `agents/agent-1` … `agents/agent-10` |

## How to use it

1. Open a new Claude chat and paste everything from **Brief for Claude**
   down. If the chat that drew the first set is still open, paste it there
   instead so the style carries over.
2. Ask for one batch at a time: "Draw batch A."
3. Save each code block as the file name given, under `ui/static/art/`.
4. Restart `bun run dev` once after adding files (it refreshes the list of
   icons, `static/art/manifest.json`). Then check them at real size at
   `http://localhost:5173/art/preview.html`.

---

## Brief for Claude

You are drawing more icons for **Tidebound**, a naval strategy game viewed
on a dark sea map. Ten players hold ports, sail ships of crew between them,
build rigs that pay ore, make pacts and betray them. The first set
(specialists, ports, ships) already exists; these must look like the same
family.

### Style

- Flat line icons with a nautical, age-of-sail flavour: rope, brass,
  canvas. Not cartoonish, not photorealistic.
- One idea per icon, the object named in its "Motif" column. No scenes,
  backgrounds, frames or circles around the icon.
- Must read at **12–16 px** on a dark background: 3–6 bold strokes, no fine
  detail, no hatching, no text.
- The main shape fills about 18–20 of the 24 units, centred.

### Technical rules (every file)

- One `<svg>` element: `xmlns="http://www.w3.org/2000/svg"`,
  `viewBox="0 0 24 24"`, `width="24"`, `height="24"`.
- Strokes in the current colour: `fill="none"`, `stroke="currentColor"`,
  `stroke-width="2"`, `stroke-linecap="round"`, `stroke-linejoin="round"`
  on the root. A small solid area is allowed with `fill="currentColor"` on
  that one element.
- Only `path`, `circle`, `ellipse`, `rect`, `line`, `polyline`, `polygon`
  and `g`. No text, gradients, filters, masks, `<style>`, `id`s, scripts,
  images or external references. No colours other than `currentColor`.
- Coordinates rounded to at most one decimal. Under 1.5 KB per file.
- Reply with one fenced code block per file, preceded by its file name, and
  nothing else in the code block.

### Batches

| Batch | Files |
|---|---|
| A | events/capture, events/battle, events/sea_battle, events/rig_lost, events/escape |
| B | events/eliminated, events/win, events/withdraw, events/backing, ui/crown |
| C | ui/zoom_in, ui/zoom_out, ui/fit, ui/eye, ui/follow |
| D | ui/territory, ui/chat, ui/effects, ui/trust, ui/fear |
| E | ui/hostility, ui/betray |
| F (optional) | agents/agent-1 … agents/agent-10, redrawn |

### Events

Shown beside each line of the game's event log, in the colour of the player
it concerns.

| File | What happened | Motif |
|---|---|---|
| `events/capture.svg` | A player took a port. | a flag planted on a small mound |
| `events/battle.svg` | A fight at a port (attack or defence). | two crossed cutlasses |
| `events/sea_battle.svg` | Two ships met and fought at sea. | two hull bows meeting, with a small burst between them |
| `events/rig_lost.svg` | A rig was captured; its owner lost 20% of their ore. | an oil derrick with a crack or snapped leg |
| `events/escape.svg` | Specialists escaped a fallen port (thanks to a Warden). | a figure running out of an open door |
| `events/eliminated.svg` | A player was knocked out. | a skull, simple and bold |
| `events/win.svg` | The game was won. | a trophy cup |
| `events/withdraw.svg` | A player gave notice to leave a pact. | an open hand turning away, or a door half closed |
| `events/backing.svg` | A rich player backed a poorer one (an economic boost). | a hand holding up a coin |

### Map

| File | What it is | Motif |
|---|---|---|
| `ui/crown.svg` | Drawn small at the corner of the port where a player's Commodore is: losing the Commodore knocks the player out. | a simple three-point crown |

### Controls

| File | What it does | Motif |
|---|---|---|
| `ui/zoom_in.svg` | Zoom the map in. | a magnifying glass with a plus |
| `ui/zoom_out.svg` | Zoom the map out. | a magnifying glass with a minus |
| `ui/fit.svg` | Show the whole map. | four corner brackets pointing outwards |
| `ui/eye.svg` | "See as": show only what one player can see (their sonar). | an eye |
| `ui/follow.svg` | Keep one player's capital centred. | a crosshair, or a spyglass aimed at a dot |
| `ui/territory.svg` | Shade each player's area of the map. | a map fold with a filled region |
| `ui/chat.svg` | Show pact lines and chat bubbles on the map. | a speech bubble |
| `ui/effects.svg` | Show battles, captures and income on the map. | a small burst or sparkle |

### Relations

Each agent rates every other agent from 0 to 1; these label the three
measures and the betrayal flag.

| File | What it measures | Motif |
|---|---|---|
| `ui/trust.svg` | Will they keep their word. | a handshake |
| `ui/fear.svg` | How likely they strike soon. | an exclamation mark inside a triangle, or a wide-open eye |
| `ui/hostility.svg` | How much they want them hurt. | a clenched fist |
| `ui/betray.svg` | Set to betray a pact partner. | a dagger |

### Agents (optional redraw)

The first set's ten emblems share a flag outline, which makes them hard to
tell apart at 14 px. Redraw them **without** the flag: each is just one
bold device filling the icon, so the shapes alone are distinct.

| File | Device |
|---|---|
| `agents/agent-1.svg` | a wolf's head |
| `agents/agent-2.svg` | a five-point star |
| `agents/agent-3.svg` | a crescent moon |
| `agents/agent-4.svg` | a trident |
| `agents/agent-5.svg` | a skull and crossbones |
| `agents/agent-6.svg` | crossed oars |
| `agents/agent-7.svg` | a sun |
| `agents/agent-8.svg` | a fish |
| `agents/agent-9.svg` | a bell |
| `agents/agent-10.svg` | a crown |
