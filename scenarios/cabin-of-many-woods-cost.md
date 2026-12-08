# Cabin of Many Woods costs 1 less for each Flooped Creature, and the game says so

**Issue:** [#127](https://github.com/Lukas-Simonson/CardWarsArena/issues/127).
**Card:** Cabin of Many Woods (Cornfield Building, printed cost 5). "Cabin of Many Woods costs 1 less to play for each Flooped Creature you control. Your Creature in this Lane has +5 DEF."

## What it tests

That the **reduced cost is shown**, and that the right Creatures reduce it. The engine already charges the reduced cost (checked: with 2 Flooped Creatures it costs 3 Actions), but the card art is a fixed scan that always prints 5 and
nothing else says it is cheaper now, so to a player "the cost is not reduced". This also covers the same display for the other cost-reducing cards (Cardboard Mansion, Lost Golem, Unempty Coffin). Only **Flooped** Creatures
count: one that Fought is exhausted too, but is not Flooped.

## The position

Turn 3, the first seat (Cake) has **3 Actions**, four Cornfield Landscapes, and Cabin of Many Woods in hand.

| Lane | Creature | State | Counts for Cabin? |
|---|---|---|---|
| 1 | Corns Templar | Flooped | yes |
| 2 | Pony | Flooped | yes |
| 3 | Husker Champion | exhausted by Fighting | **no** (not Flooped) |
| 4 | none | | where the Cabin can go |

So Cabin costs **5 - 2 = 3**: just playable with 3 Actions, and it could not be played at its printed cost of 5.

## How to try it

Paste the scenario below on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md)) and press Start. Look at the Cabin in your hand, then play it into Lane 4.

## What to look for

- **It is playable** (not dimmed) with 3 Actions, and playing it **costs 3 Actions** (Actions left goes from 3 to 0). This already works.
- **The bug:** nothing shows the cost is 3. The card still reads 5 in the hand, in "Card up close", and on the Building in its Lane afterwards, so it looks as if it is not reduced.
- **Right:** the card in the hand (and wherever its cost is shown) says its **current cost, 3**, in a way that tells it from the printed 5, and the cost follows the board: ready Corns Templar's Floop to un-Floop it (a new turn) and it reads 4.
- **Which Creatures count:** the Fought Husker Champion does not reduce the cost. To check, change the scenario so the Champion is Flooped (delete `"exhausted_by": "fight"`): the cost becomes 2. Make Corns Templar ready (delete its `"exhausted": true`): the cost is 4, more than the 3 Actions, and the Cabin cannot be played.

## The scenario

```json
{
  "version": 1,
  "seed": 127,
  "actions": 3,
  "turn": {
    "number": 3
  },
  "players": [
    {
      "hero": "cake",
      "deck_list": [
        {
          "card": "cabin-of-many-woods"
        },
        {
          "card": "corns-templar"
        },
        {
          "card": "pony"
        },
        {
          "card": "husker-champion"
        },
        {
          "card": "farmhouse"
        }
      ],
      "hand": [
        "cabin-of-many-woods"
      ],
      "lanes": [
        {
          "landscape": "cornfield",
          "creature": {
            "card": "corns-templar",
            "exhausted": true
          }
        },
        {
          "landscape": "cornfield",
          "creature": {
            "card": "pony",
            "exhausted": true
          }
        },
        {
          "landscape": "cornfield",
          "creature": {
            "card": "husker-champion",
            "exhausted": true,
            "exhausted_by": "fight"
          }
        },
        {
          "landscape": "cornfield"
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
          "landscape": "cornfield"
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
