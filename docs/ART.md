# Art brief: icons for the Tidebound viewer

This is a brief you can paste into a Claude chat (claude.ai) to have Claude
draw the game's icons as SVG. It holds everything the chat needs: the style,
the technical rules, and the full list of files with what each one shows.

## How to use it

1. Open a new Claude chat and paste everything from **Brief for Claude**
   down to the end of this file.
2. Ask for one batch at a time, for example: "Draw batch 1." Five icons per
   message keeps the style consistent and each one easy to review.
3. Claude replies with one SVG code block per file. Save each as the file
   name given, under `ui/static/art/` in this repository.
4. Open `ui/static/art/preview.html` in a browser (or
   `http://localhost:5173/art/preview.html` with `bun run dev` running).
   It shows every icon at map size, in all ten seat colours, on the map's
   dark background, and marks the missing ones.
5. Ask for fixes by name ("make `mason` read better at 12 px"), then save
   again. When the specialists exist, the viewer can start using them.

---

## Brief for Claude

You are drawing icons for **Tidebound**, a naval strategy game viewed on a
dark sea map. Ten players own ports, sail ships of crew between them, build
oil-rig-like "rigs" for ore, and hire **specialists** (crew members with one
special ability each). The icons are drawn on a canvas at small sizes and
tinted with each player's colour, so they must be simple, bold silhouettes.

### Style

- Flat line icons with a nautical, slightly old-world flavour (age of sail,
  brass and rope), not cartoonish and not photorealistic.
- One idea per icon: the single object named in its "Motif" column. No
  scenes, no backgrounds, no frames or circles around the icon.
- Must read at **12–16 px** on a dark background. Prefer 3–6 strokes; no
  fine detail, no hatching, no small text.
- Icons in a set share proportions: the main shape fills about 18–20 of the
  24 units, centred.

### Technical rules (every file)

- One `<svg>` element: `xmlns="http://www.w3.org/2000/svg"`,
  `viewBox="0 0 24 24"`, `width="24"`, `height="24"`.
- Strokes only, in the current colour: `fill="none"`,
  `stroke="currentColor"`, `stroke-width="2"`, `stroke-linecap="round"`,
  `stroke-linejoin="round"` on the root. A small solid area is allowed with
  `fill="currentColor"` on that one element (for example a cannonball).
- Only `path`, `circle`, `ellipse`, `rect`, `line`, `polyline`, `polygon`
  and `g`. No text, gradients, filters, masks, `<style>`, `id`s, scripts,
  images or external references. No colours other than `currentColor`.
- Coordinates rounded to at most one decimal. Under 1.5 KB per file.
- Reply with one fenced code block per file, preceded by its file name, and
  nothing else in the code block.

### Batches

| Batch | Files |
|---|---|
| 1 | commodore, gunner, boarding_master, bosun, breacher |
| 2 | fireship, marine, warden, windcaller, cartographer |
| 3 | courier, tidewright, shipwright, quartermaster, prospector |
| 4 | assayer, recruiter, ransomer, mason, lamplighter |
| 5 | boom_keeper, lookout, signalman, smoke_runner, agitator |
| 6 | specialists/captive, ports/shipyard, ports/reactor, ports/rig, ports/shield |
| 7 | ships/ship, ships/gift, ships/chase, ui/ore, ui/crew |
| 8 | ui/shield, ui/pact, ui/pact_broken, ui/propose, ui/reject |
| 9 (optional) | agents/agent-1 … agents/agent-10 |

### Specialists

Roles group the specialists; icons in the same role may share a small
detail (for example every movement icon has a hint of wind or a wake).

| File | Name | Role | What it does in the game | Motif |
|---|---|---|---|---|
| `specialists/commodore.svg` | Commodore | leader | Your leader. Hires a new specialist at 4 h and then every 18 h. If captured, you are eliminated. | a bicorne hat or a captain's wheel |
| `specialists/gunner.svg` | Gunner | combat | In combat, destroys 8 enemy crew. | a cannon |
| `specialists/boarding_master.svg` | Boarding Master | combat | After winning a fight, recruits 25% of the enemy crew lost (max 10). | a grappling hook |
| `specialists/bosun.svg` | Bosun | combat | In combat, rallies 25% extra crew (max 15). | a whistle (boatswain's call) |
| `specialists/breacher.svg` | Breacher | combat | When attacking a port, each crew destroys 2 shield points. | a battering ram or a cracked wall |
| `specialists/fireship.svg` | Fireship | combat | In combat, destroys 50% of enemy crew (max 30), then burns away. | a small boat in flames |
| `specialists/marine.svg` | Marine | combat | Your crew in this fight can't be destroyed by enemy specialists. | a helmet or a round shield |
| `specialists/warden.svg` | Warden | combat | If this port falls, your specialists here escape instead of being captured. | a key or an open door |
| `specialists/windcaller.svg` | Windcaller | movement | Its ship sails 40% faster. | a gust of wind (curved lines) |
| `specialists/cartographer.svg` | Cartographer | movement | All your ships sail 15% faster. | a compass rose or a rolled map |
| `specialists/courier.svg` | Courier | movement | Its ship sails twice as fast when heading to one of your own ports. | a sealed letter with motion lines |
| `specialists/tidewright.svg` | Tidewright | movement | Its ship can't be met, intercepted or taken by other ships. | a wave curling over a hull |
| `specialists/shipwright.svg` | Shipwright | economy | At a shipyard: +3 crew per batch. | a hammer and a plank |
| `specialists/quartermaster.svg` | Quartermaster | economy | +40 crew cap. | a crate or a stack of barrels |
| `specialists/prospector.svg` | Prospector | economy | Rigs cost 25% less crew to build. | a pickaxe |
| `specialists/assayer.svg` | Assayer | economy | At a rig: +3 ore per payout. | a balance scale or an ore nugget on a scale |
| `specialists/recruiter.svg` | Recruiter | economy | At a reactor or rig: produces 3 crew every 8 h. | a figure with a plus sign |
| `specialists/ransomer.svg` | Ransomer | economy | +10 ore for each enemy specialist you capture. | a coin pouch |
| `specialists/mason.svg` | Mason | defense | +10 maximum shield at its port. | a trowel or a brick wall |
| `specialists/lamplighter.svg` | Lamplighter | defense | Your shields recharge twice as fast. | a lantern |
| `specialists/boom_keeper.svg` | Boom Keeper | defense | Enemy ships within 12 units of its port sail at half speed. | a chain across water |
| `specialists/lookout.svg` | Lookout | intel | +15 sonar radius at its port. | a spyglass |
| `specialists/signalman.svg` | Signalman | intel | +5 sonar at all your ports; reveals enemy specialists within sonar. | a signal flag |
| `specialists/smoke_runner.svg` | Smoke Runner | intel | Its ship is hidden from enemies unless within 8 units of their ports. | a hull fading into smoke puffs |
| `specialists/agitator.svg` | Agitator | subversion | Attacking a port: halves its shield and 10% of defenders (max 10) desert. | a megaphone or a raised fist |
| `specialists/captive.svg` | Captive overlay | – | Drawn on top of a specialist icon when it is held prisoner by another player. | shackles or a chain link, drawn only in the lower-right quarter so the icon beneath stays visible |

### Ports

The map already distinguishes port kinds by outline (shipyard = rounded
square, reactor = hexagon, rig = diamond). These icons go inside or beside
those outlines and in legends, so draw only the inner symbol.

| File | What it is | Motif |
|---|---|---|
| `ports/shipyard.svg` | Produces crew every 8 hours. | a slipway crane or an anchor |
| `ports/reactor.svg` | Raises the player's crew cap. | a glowing core: a circle with radiating lines |
| `ports/rig.svg` | Pays ore every day; losing it costs 20% of your ore. | an oil derrick |
| `ports/shield.svg` | A port's shield, shown on or off. | a ring or a rounded shield outline that fits around the others |

### Ships

Top-down, pointing **right** (the viewer rotates them to their heading).

| File | What it is | Motif |
|---|---|---|
| `ships/ship.svg` | A ship of crew sailing to attack or reinforce. | a slim hull with a mast |
| `ships/gift.svg` | A ship carrying crew as a gift to another player. | the same hull with a small ribbon or a plus |
| `ships/chase.svg` | A ship sent to intercept another ship. | the same hull with speed lines behind it |

### Interface

| File | What it is | Motif |
|---|---|---|
| `ui/ore.svg` | Ore, the victory resource (200 wins). | a faceted nugget |
| `ui/crew.svg` | Crew, the unit that garrisons ports and sails. | a sailor's head and shoulders |
| `ui/shield.svg` | Shield points of a port. | a heater shield |
| `ui/pact.svg` | A peace pact between two players. | two hands clasped, or two linked rings |
| `ui/pact_broken.svg` | A pact broken by betrayal. | the linked rings snapped apart |
| `ui/propose.svg` | A pact offer. | an open hand |
| `ui/reject.svg` | A refused offer. | a raised palm or a cross |

### Agents (optional)

Ten emblems, one per agent, used beside their names. Each is a simple flag
or pennant with one distinct device (an animal, a star, a crescent, a
trident, a skull, crossed oars, a sun, a fish, a bell, a crown). Use the
same flag outline for all ten so only the device differs: `agents/agent-1.svg`
… `agents/agent-10.svg`.
