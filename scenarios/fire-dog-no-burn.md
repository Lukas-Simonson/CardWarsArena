# Fire Dog does not ask for a target when no Creature is burning

**Issue:** [#105](https://github.com/Lukas-Simonson/CardWarsArena/issues/105) (fixed in this folder's PR; the same position runs as automated tests in `server/internal/engine/flame_test.go`).
**Card:** Fire Dog (Lava Flats Creature, cost 0): "When Fire Dog enters play, you may deal damage to target Creature equal to the number of burn tokens on all Creatures."

## What it tests

That Fire Dog only asks you to choose a Creature when there is something to deal: at least one burn token on a **Creature** anywhere on the board. With none, the damage is 0, so the choice is pointless
(the bug: it still asked, with a "Don't deal damage" option).

## The position

Turn 3, Flame Princess (first seat). Fire Dog is in the hand, and there is a Lava Flats Landscape free in each Lane. Your Lane 2 has a Wall of Ears and the opponent's Lane 1 has a Wall of Ears. No Creature has a burn token.

## How to try it

1. Paste the scenario below on the `/scenario` page and press Start.
2. Play **Fire Dog** into a free Lane (no Actions are needed). Nothing should be asked.
3. Start again, and before playing Fire Dog, put a burn token on a Creature: add `"effects": [{ "type": "burn_token", "count": 1 }]` to a Wall of Ears (yours, theirs, or one on each side) and Start with that.

## What to look for

- **The bug:** step 2 opens a choice of Creature (and "Don't deal damage").
- **Right:** step 2 plays Fire Dog at once, no choice, no damage.
- **Right:** step 3 asks which Creature to hit and can be declined; the damage is the number of burn tokens on **all** Creatures, yours and theirs added together (2 tokens in all means 2 damage).
- A burn token on a **player** does not count.

## The scenario

```json
{
  "version": 1,
  "seed": 105,
  "turn": {
    "number": 3
  },
  "players": [
    {
      "hero": "flame-princess",
      "deck_list": [
        {
          "card": "fire-dog",
          "count": 2
        },
        {
          "card": "hot-shot"
        },
        {
          "card": "wall-of-ears"
        }
      ],
      "hand": [
        "fire-dog"
      ],
      "lanes": [
        {
          "landscape": "lava_flats"
        },
        {
          "landscape": "lava_flats",
          "creature": {
            "card": "wall-of-ears"
          }
        },
        {
          "landscape": "lava_flats"
        },
        {
          "landscape": "lava_flats"
        }
      ]
    },
    {
      "hero": "finn",
      "deck_list": [
        {
          "card": "wall-of-ears",
          "count": 3
        }
      ],
      "hand": [
        "wall-of-ears"
      ],
      "lanes": [
        {
          "landscape": "cornfield",
          "creature": {
            "card": "wall-of-ears"
          }
        },
        {
          "landscape": "cornfield"
        },
        {
          "landscape": "cornfield"
        },
        {
          "landscape": "cornfield"
        }
      ]
    }
  ]
}
```
