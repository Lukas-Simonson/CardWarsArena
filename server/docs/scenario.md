# Scenarios

A **scenario** is a position to start a game from, written as JSON: both seats' decks, hands, Lanes and Creatures, and
whose turn it is. `engine.NewFromScenario` (`server/internal/engine/scenario.go`) turns one into a game with the real rules,
or refuses it whole and says where it is wrong. It is for testing a card or the UI, reproducing a bug, and (later) trying a
deck. The sandbox room and the `/scenario` page that use it are tracked in [#40](https://github.com/Lukas-Simonson/CardWarsArena/issues/40);
this document is the format. Scenarios worth keeping, with what each tests and what to look for, are in [`scenarios/`](../../scenarios/).

```go
s, err := engine.DecodeScenario(data)        // strict JSON: unknown fields, trailing data and over 256 KiB are refused
g, err := engine.NewFromScenario(cat, engine.Config{}, s)   // *ScenarioError lists every problem, each with a path
```

## The document

```jsonc
{
  "version": 1,
  "seed": 7,                    // shuffles and anything random: the same scenario gives the same game
  "active": 0,                  // the seat whose turn it is (0 or 1); omitted: 0
  "actions": 2,                 // Actions that seat has left; omitted: 2
  "players": [ SEAT, SEAT ],    // exactly two
  "turn": { ... },              // which turn it is and what has happened in it (below); omitted: the first turn, at its start
  "goal": null                  // reserved for puzzles; ignored
}
```

A **seat**:

```jsonc
{
  "hero": "finn",               // a Hero card; omitted: no Hero
  "hp": 20,                     // 1 to 999; omitted: 25
  "burn": 0,                    // burn tokens on the player; omitted: none
  "deck_list": [ { "card": "corn-dog", "count": 3 }, { "card": "the-pig" } ],   // the whole deck; count omitted: 1
  "hand": ["corn-dog"],         // cards, one entry per copy
  "deck": ["the-pig"],          // the draw pile, top first; omitted: filled (see below)
  "discard": [],                // omitted: empty
  "lanes": [ LANE, LANE, LANE, LANE ]    // exactly four
}
```

A **lane**:

```jsonc
{ "landscape": "cornfield", "face_down": false, "frozen": false,
  "creature": { "card": "the-pig", "damage": 1, "exhausted": false, "effects": [ { "type": "burn_token", "count": 2 } ] },
  "building": { "card": "blood-fortress", "exhausted": false } }
```

- A card is its **id** (`corn-dog`). If there is no such id, the loader tries the **name** (`"Corn Dog"`, any case) when exactly
  one card has it. There is no alias table yet; it is added when a card is first renamed.
- **`exhausted`** is true for a Creature or Building that is not Ready, for whatever reason. A Creature is then Flooped; add
  `"exhausted_by": "fight"` for one that Fought, or `"exhaust"` for one an effect exhausted without a FLOOP, as Deforestation does (a few cards care which; a Building can only be Flooped). Omitted, it is Ready.
- A Creature's **ATK and DEF are never stored**: they are worked out from the card, its tokens and the effects around it, so a
  card fix applies to old scenarios. To change them on purpose, use a `stat_mod` effect.
- Landscape types are those of the card data (`cornfield`, `blue_plains`, ...). A Creature on a Landscape that does not match is
  allowed (Landscapes get flipped in real games).

## The position

*Which turn it is, and what has happened in it* is `turn`. **`number`** is the turn of the game (omitted: **1**, the first turn, when the first player may not Floop or Fight: a position
where a Floop or a Fight is to be tried needs `"turn": { "number": 2 }` or more; who took the first turn follows from it). The rest is for a position written mid-turn (some cards care:
+3 ATK if you played a Rainbow card this turn). Its other fields are
`spells`, `played` (`[{ "card": "pony", "rainbow": false }]`, in order), `drawn` and `returned` (one number per seat), `entered` (per seat and Lane),
`creature_discount`, `free_cost`, `no_combat_damage` and `lifesteal` (per seat) and `left_burn`. Omit it and the turn has begun with none of that.

The game starts in the **main phase at the start of the active seat's turn**, with nothing run: no draw, no burn tick, no
upkeep and no start-of-turn trigger. What the scenario says is what is on the table; those things happen on the next turn.
There is no mulligan. A scenario cannot start with a question open, mid-attack or mid-effect.

## The deck list is the source of truth

Every card of a seat, in every zone (hand, deck, discard pile, Creatures and Buildings in Lanes, and Gobbled cards), must come
from that seat's `deck_list`:

- a card that is not in the list is refused, and so is one in more places than the list has copies;
- if `deck` is **omitted**, it is filled with exactly what is left of the list, shuffled by the seed, so the totals match;
- if `deck` is **given**, the total of all zones must equal the list (the error says which cards are over or missing);
- a Hero is set with `hero`, never in the list or a zone;
- the copy limit (3) applies to the list; there is no minimum size. `Config.SkipDeckRules` lifts the limit for tests.

To try a card that is not in a deck, add it to the deck list.

## Effects on a Creature

`effects` is a list of objects, each with a `type` and that type's fields (unknown fields are refused, and a type may be given
once). The types are in `creatureEffects`:

| `type` | Fields | What it does |
|---|---|---|
| `burn_token` | `count` (1 to 99) | burn tokens on the Creature |
| `attack_token` | `count` (1 to 99) | attack tokens, +1 ATK each |
| `gobble` | `cards` (Creatures with Gobble) | those cards are underneath it: it has their ATK and DEF too |
| `stat_mod` | `atk`, `def` (-50 to 50) | a bonus or penalty that lasts while it is in play |
| `under` | `cards` (Creatures) | those cards are underneath it (Carmel Camel): they are discarded when it leaves play |
| `shielded` | | it cannot be targeted by the opponent or attacked until its controller's next turn starts |

**Adding a type** (a new mechanic, for example frozen or Camel cards): add a struct in `scenario.go` with `check` (what is wrong
with it, at its path) and `apply` (put it on the Creature), register it in `creatureEffects`, add a row above and a test.
Nothing else changes, and every older scenario keeps loading. Types are only added; `version` changes only if one is renamed
or removed.

## What is refused

A scenario is refused whole: nothing is partly loaded. A `*ScenarioError` lists every problem found (up to 20), each a
`problem.Problem` with a `code`, English `text` that begins with the path, and `params` including `path`, for example
`players[0].lanes[2].creature.effects[1].cards[0]`.

| Code | When |
|---|---|
| `scenario_bad_json`, `scenario_too_big` | not valid JSON, an unknown field, more than one document; over 256 KiB |
| `scenario_version` | a `version` this server does not read |
| `scenario_players`, `scenario_lanes` | not exactly two players, or not exactly four lanes |
| `scenario_range` | a number out of range (HP, Actions, damage, counts, stat changes, `active`) |
| `scenario_landscape` | an unknown Landscape type, or Rainbow |
| `scenario_unknown_card`, `scenario_wrong_type`, `scenario_hero_in_zone`, `scenario_unmodelled` | a card that does not exist, is the wrong type for its place (a Spell as a Creature), is a Hero in a zone, or has rules text the engine does not run |
| `scenario_effect`, `scenario_empty`, `scenario_not_gobble` | an unknown or repeated effect type, a misspelt field, an effect with nothing in it, a Gobbled card without Gobble |
| `scenario_too_many_copies`, `scenario_not_in_deck`, `scenario_over_deck`, `scenario_under_deck` | the deck list breaks the copy limit, or the zones do not add up to it |
| `scenario_exhausted` | `exhausted_by` without `exhausted`, or a value other than `floop`, `fight` or `exhaust` (a Building has no `exhausted_by`) |
| `scenario_dead_creature` | a Creature whose damage is at or above its DEF (it would be destroyed as the game starts) |

## Trying one: the `/scenario` page

Open `/scenario` on the web client (not linked from the game; `node serve.mjs` in `web/` serves it for development, with the
game server on :8080). Paste a scenario, press **Start** (or **Load an example**), and the first seat is yours. The page
shows a link with `?sandbox=CODE`: open it in a **second tab** to play the other seat. **Play the first seat here** carries
this tab on to the game, where a "Sandbox CODE" chip marks the room, with a **Sandbox tools** drawer under the top bar (below). The box takes a scenario, or a **game exported from a sandbox** (a recording: the scenario and its steps), which is replayed to where it ended; notes
about it (a renamed card, other card data, a replay that ends elsewhere) are shown above the link. A refused scenario is listed under the box, one line per
problem with its path. The messages behind it are in [protocol.md](protocol.md#sandbox); the page's code is in `web/scenario/`,
and `web/scenario/example.json` is checked by a test to stay loadable.

## The log

A sandbox game records what happens after the scenario: an `engine.LogEntry` is an action by a seat, or an edit, and only ones that succeeded
are kept. `engine.Replay(cat, cfg, scenario, log)` builds the game and applies the log, and returns a `*ReplayError` naming the first entry
that fails. Because the engine is deterministic for a seed, the same scenario and log always give the same game; this is what `undo` uses
(see [protocol.md](protocol.md#sandbox)), and what export, replay and fork build on. A log is tied to the rules it was made with: after a rule
change a replay may diverge, and says which entry failed instead of showing another game.

## Recordings

A **recording** is a scenario and its log together, `{ "version": 1, "scenario": {...}, "log": [...] }` (`engine.Recording`): what an export hands out,
what an import takes, and what a bug report can attach. `Recording.Play` builds the game, `Upto(n)` cuts it after the first n entries (a fork point), and
`DecodeRecording` reads one strictly. The scenario is kept as the JSON it came as. The messages are in [protocol.md](protocol.md#sandbox).

## Versions, stamps and renamed cards

A card is its id, and the id is the slug of its name, so correcting a name changes it. Two things keep old scenarios working.

- **Aliases.** `server/data/aliases.json` (`{ "old-id": "new-id" }`, starting empty) lists the ids cards used to have. When a card's id changes, add
  the old one there. The loader tries an id, then an alias (saying so in a warning, once), then a unique name. An alias must point at a card that exists,
  must not be the id of one that does, and must not point at another alias (a test checks the file).
- **Stamps.** `card.Version` is a 12-character fingerprint of the card data (every card and its modelled rules, not the formatting of the files); the server
  sends it in `hello` as `data_version`. A scenario may carry `data_version`, a position written by `Snapshot` does, and a recording carries `data_version` and
  `end`, the `Game.Fingerprint()` of where its log ends (the cards in every zone, deck order, Landscapes, Creatures, HP and the turn, but no uids).

A mismatch is **never an error**: the game is built and `Game.Warnings()` says what is off, each a problem with a code and params:
`scenario_alias` (an old id), `scenario_data_version` (the scenario was made with other data), `recording_data_version` (the same, for a recording) and
`recording_diverged` (the log applied but ends somewhere other than where it was recorded: the rules or data changed, so this is not the game that was played).
A log entry that no longer applies is still an error naming the entry, now with `data_changed` when the data differs, which is the likely reason.
The rules of a card can change behaviour without any error, which is why the fingerprint of where a recording ends is kept; and the scenario cases
(`go test`) are what catch a card whose behaviour changed.

## Writing a position: the snapshot

`Game.Snapshot()` is the inverse of loading: it writes the game as it is now as a scenario, for a regression case or a bug report. It works at a **clean
point** (the main phase, no question open, no card waiting to be played, no Fight being settled; `snapshot_not_now` otherwise). It writes the cards of every zone
(every seat's hand and **the deck order**, so it is for a sandbox where both seats are one person), the deck list rebuilt from them, the Landscapes, each
Creature's damage, exhaustion and effects, the Actions left, whose turn it is, and this turn's tallies.

It is not exact, and says so: what a scenario has no place for is **left out and listed**, each as a problem with code `snapshot_dropped` and `params.path`.
That is: a Creature's per-turn state (ATK and DEF bonuses for the turn, having changed Lanes, lost abilities, borrowed, offers, triggers already used, Landscapes it
flipped), Buildings beyond the first in a Lane, a Landscape that goes back at the start of a turn, a Hero ability already used (this turn, or once a game), which
cards in a hand are Rainbow this turn, a discount on replacing a Creature, and a card that belongs to the other seat's deck (a stolen Creature), which is written
as the seat that has it. The seed is the game's, so the shuffles after it are not the ones the original game would have had: the position is kept, not the future.

A property test (`snapshot_property_test.go`) plays random games of every playable deck and, at random clean points, writes a snapshot, loads it, and compares what a
player can see: more than a thousand snapshots, every one loading to the same position (ATK and DEF included, except where the turn's tallies could not be kept), a
little over half with nothing left out.

### The sandbox tools on the game screen

In a sandbox room a drawer under the top bar (`web/js/sandboxui.js`) holds:

- **Undo** takes back the last action or edit (and says how many steps there are since the scenario).
- **Fork** (with an optional "at step n") makes a copy of the game as it was at that step. A dialog gives a link that opens it in a **new tab** (it is
  handed over through the browser's storage and started on the scenario page), so this room, and the other seat's tab, are not disturbed.
- **Export game** shows the recording (scenario and log, stamped with the card data version and where it ends) to copy or download; **Export position**
  shows the board as it is now as a new scenario, with a list of what it could not write exactly.
- **Change the game**: add a card to a hand, put a Creature or Building in a lane, set Hit Points, set Actions left, or set a Landscape. These ignore the rules (no
  cost, no triggers) and can be undone. A Creature's effects (burn tokens and the rest) are not in the form: set those in a scenario.
- Notes from loading the game (see "Versions, stamps and renamed cards") are listed there too.

## Not here yet

The sandbox room that plays a scenario is in [protocol.md](protocol.md#sandbox), and the page for it is above. Showing the other seat's hand, a bot as an opponent, saved scenarios on accounts and sharing, and puzzles are later
steps of #40. A bot can be one of the players later without changing this format.
