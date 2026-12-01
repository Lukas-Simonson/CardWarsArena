# Scenario cases

A **scenario case** tests one card interaction without a Go test: a JSON file with a starting position (a
[scenario](scenario.md)), the actions to take and what should be true afterwards. `go test ./internal/engine` runs every file in
`server/internal/engine/testdata/scenarios/` with the real rules and the real card data
(`scenario_cases_test.go`). A failure names the file and the step and shows each difference:

```
--- FAIL: TestScenarioCases/gobble-goes-underneath
    gobble-goes-underneath.json: step 1 (seat 0 play_card darling-cobnoblin): after it:
      players[0].lanes[0].creature.atk: got 5, want 6
```

To add one, copy a file next to it. Name the file for what it shows (`hot-shot-burns.json`). Behaviour that has not been decided
(a possible bug) does not belong here until it has: a case records what is right.

## A file

```jsonc
{
  "name": "A replaced Gobble Creature goes under the one that replaced it",
  "note": "From fern_test.go ...",        // optional: where it comes from, or why
  "scenario": { ... },                      // the starting position; the same format as scenario.md
  "steps": [ STEP, ... ],                   // the actions, in order
  "expect": { ... }                         // what must be true after the last step (optional)
}
```

Unknown fields are refused, so a misspelt one cannot make a case pass by checking nothing.

### Steps

```jsonc
{ "seat": 0, "do": "play_card", "card": "darling-cobnoblin", "lane": 0 }
{ "seat": 0, "do": "play_card", "card": "hot-shot", "lane": 0, "targets": [[ { "kind": "creature", "player": 1, "lane": 1 } ]] }
{ "seat": 1, "do": "choose", "option": 0 }                     // answer an open question by the id of an option
{ "seat": 0, "do": "play_card", "card": "pony", "lane": 2, "fails": "frozen" }   // must be refused with this code, changing nothing
```

- `do` is an engine action: `play_card`, `draw`, `end_main`, `attack`, `floop`, `activate`, `choose`, `thaw`, `play_pending`
  (see `action.go`); `seat` is who takes it (omitted: 0). The other fields are the action's: `lane`, `source`, `index`, `via`,
  `offer`, `targets`, `cost_targets`.
- `card` is an id (or a name) of a card in that seat's hand: the first copy is used. A target that is a card in a pile
  (`hand_card`, `discard_card`) names it the same way, with `card`.
- A step may carry its own `expect`, checked straight after it, and a `note`.

### What is checked

Only what is written is checked.

```jsonc
{ "phase": "main", "active": 0, "actions_left": 1, "winner": 0,
  "question": "question.ransom",            // the text key of the open question; "" for none
  "players": [                              // by seat; {} checks nothing of a seat
    { "hp": 25, "hand": ["pony"], "discard": ["drooling-dude"], "deck_count": 4,      // card ids, in any order
      "lanes": [                            // by lane; {} checks nothing of a lane
        { "landscape": "cornfield", "frozen": false, "face_down": false,
          "creature": { "card": "darling-cobnoblin", "atk": 5, "def": 7, "damage": 1, "tokens": 2, "burn": 0,
                        "exhausted": false, "gobbled": ["adored-cobnoblin"] },
          "building": null } ] },            // null: nothing is there
    {} ] }
```

`atk` and `def` are the current values as the game works them out, not the printed ones.

## Order and speed

A case starts at the main phase at the start of the chosen seat's turn, so it needs no draws or set-up turns. Steps run in
order; a case that needs the turn to pass uses `end_main` (and `attack` for the Fight phase) like a player would.
