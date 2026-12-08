# Lumbercaddy can move any Building in a Lane that Burly Lumberjack has extra Buildings in

**Issue:** [#128](https://github.com/Lukas-Simonson/CardWarsArena/issues/128) (fixed in this folder's PR; the same position runs as automated cases in `server/internal/engine/testdata/scenarios/lumbercaddy-*.json`).
**Cards:** Lumbercaddy: "FLOOP >>> Move target Building you control to any Lane without one." Burly Lumberjack: "You may play additional Buildings in this Lane."

## What it tests

That Lumbercaddy's Floop can pick **any** of the Buildings in a Lane with Burly Lumberjack, not only the first one played there. With Burly Lumberjack a Lane holds a main Building and a
list of extra ones; the bug is that only the main Building can be chosen as the target, so the extra ones can never be moved.

## The position

It is turn 3 and the first seat (Cake) has 6 Actions and four Cornfield Landscapes.

| Lane | What is there | Why it is here |
|---|---|---|
| 1 | Lumbercaddy (ready) | the Creature whose Floop moves a Building |
| 2, 3 | nothing | Lanes without a Building, which a Building can be moved to |
| 4 | Burly Lumberjack and a Farmhouse | the Lane that takes extra Buildings; Farmhouse is the first (main) Building |

The hand holds two Blood Castles (the same name, as in the report, and different from the Farmhouse). A scenario can only put one Building in a Lane, so the extra ones are played from the hand.

## How to try it

1. Paste the scenario below on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md)) and press Start.
2. Play both **Blood Castles into Lane 4**. Burly Lumberjack allows it: the Lane now has Farmhouse, Blood Castle and Blood Castle.
3. **Floop Lumbercaddy** (Lane 1) and look at which Buildings it offers to move.

## What to look for

- **The bug:** only the **Farmhouse** (the first Building played in the Lane) can be chosen. The two Blood Castles cannot be selected.
- **Right:** **all three** Buildings in Lane 4 can be chosen, including each of the two Blood Castles, even though they have the same name (so the choice has to name the exact Building, not just the Lane).
- After moving a **Blood Castle** to Lane 2 or 3: Lane 4 keeps Farmhouse and the other Blood Castle, and the moved one is in its new Lane.
- After moving the **Farmhouse**: it is the main Building that leaves, and the next Building in Lane 4 takes its place there (it is still the Lane's Building, and the other is still extra), with nothing lost.
- Lumbercaddy is Flooped afterwards, as for any Floop.

## The scenario

```json
{
  "version": 1,
  "seed": 128,
  "actions": 6,
  "turn": { "number": 3 },
  "players": [
    {
      "hero": "cake",
      "deck_list": [
        { "card": "lumbercaddy" },
        { "card": "burly-lumberjack" },
        { "card": "farmhouse" },
        { "card": "blood-castle", "count": 2 },
        { "card": "pony" }
      ],
      "hand": ["blood-castle", "blood-castle"],
      "lanes": [
        { "landscape": "cornfield", "creature": { "card": "lumbercaddy" } },
        { "landscape": "cornfield" },
        { "landscape": "cornfield" },
        { "landscape": "cornfield", "creature": { "card": "burly-lumberjack" }, "building": { "card": "farmhouse" } }
      ]
    },
    {
      "hero": "finn",
      "deck_list": [{ "card": "wall-of-ears", "count": 3 }],
      "hand": ["wall-of-ears"],
      "lanes": [
        { "landscape": "cornfield" },
        { "landscape": "cornfield" },
        { "landscape": "cornfield" },
        { "landscape": "cornfield" }
      ]
    }
  ]
}
```
