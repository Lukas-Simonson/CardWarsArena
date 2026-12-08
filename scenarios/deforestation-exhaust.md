# Deforestation exhausts a Creature, it does not Floop it

**Issue:** [#129](https://github.com/Lukas-Simonson/CardWarsArena/issues/129) (fixed in [#155](https://github.com/Lukas-Simonson/CardWarsArena/pull/155)).
**Card:** Deforestation (Fionna Vs Cake). "To play this card, you must exhaust one of your Creatures. Search your deck for a Building and put it into play. Then shuffle your deck."

## What it tests

That paying Deforestation's cost leaves the Creature **exhausted** and not **Flooped**. A Flooped Creature is one that used a FLOOP ability, and some cards
count only those, so the two states must be told apart (see "Flooped, Fought and exhausted" in [server/docs/effects.md](../server/docs/effects.md)).

## The position

The first seat is Cake, with 3 Actions, four Cornfield Landscapes, Deforestation and a Pony in hand, and the Buildings Farmhouse and Blood Castle left in the deck to search for.

| Lane | Creature | ATK at the start | Why it is here |
|---|---|---|---|
| 1 | Druid of the Cob | 1 | "Flooped Creatures you control have +1 ATK" |
| 2 | Kernel Queen | 1 | "+1 ATK for each Flooped Creature you control" |
| 3 | Husker Champion | 1 | the Creature to exhaust |

Druid of the Cob and Kernel Queen are there because they count Flooped Creatures: if the exhausted Creature is wrongly Flooped, their ATK changes, which is easy to see.

## How to try it

Paste the scenario below on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md)) and press Start. Then play Deforestation, choose **Husker Champion** for
"Exhaust", choose a Building, and choose its Lane.

## What to look for

- **Right after paying:** Husker Champion is turned to the top and labelled **Exhausted** (not "Flooped"), and the log says "Husker Champion is exhausted".
- **ATK:** Druid of the Cob, Kernel Queen and Husker Champion all stay at **1**. (The bug made them 1, 2, 2: the Champion counted as Flooped.)
- **It cannot Fight** this turn, and **Readies at the start of the next one**.
- For comparison, put The Pig (a real FLOOP ability) in a lane and Floop it: that one *is* Flooped, so Druid of the Cob and Kernel Queen do count it.

The same position runs as an automated test in `server/internal/engine/testdata/scenarios/deforestation-exhausts-and-does-not-floop.json`.

## The scenario

```json
{
  "version": 1,
  "seed": 129,
  "actions": 3,
  "players": [
    {
      "hero": "cake",
      "deck_list": [
        { "card": "deforestation" },
        { "card": "druid-of-the-cob" },
        { "card": "kernel-queen" },
        { "card": "husker-champion", "count": 2 },
        { "card": "farmhouse" },
        { "card": "blood-castle" },
        { "card": "pony" }
      ],
      "hand": ["deforestation", "pony"],
      "lanes": [
        { "landscape": "cornfield", "creature": { "card": "druid-of-the-cob" } },
        { "landscape": "cornfield", "creature": { "card": "kernel-queen" } },
        { "landscape": "cornfield", "creature": { "card": "husker-champion" } },
        { "landscape": "cornfield" }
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
