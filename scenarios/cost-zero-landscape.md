# A card reduced to cost 0 still needs one Landscape of its type

**Issue:** [#126](https://github.com/Lukas-Simonson/CardWarsArena/issues/126) (fixed).
**Rule** (RULES.md, "Cost 0 Cards", from the rule book; the project's further rulings are under "Further Clarification" there): "Cards that cost 0 and cards that have their cost reduced to 0 by other effects that have a Landscape type still require you to control at least 1 Landscape of that type in order to play them." Rainbow cards need no particular Landscape.
**Cards:** Unempty Coffin ("Reduce the cost of the next Creature you play this turn by 2 actions"), Earth Mover (Cornfield, cost 2), Lost Golem (Sandy Lands, cost 3, "costs 1 less for each other Creature you have played this turn"), Fire Dog (Lava Flats, cost 0). Cardboard Mansion works like Lost Golem.

## What it tests

How the cost of a card, in Actions and in Landscapes, follows the rule: the Landscapes needed are the cost, but never fewer than **one** of the card's type (Rainbow aside). The report is that Earth Mover, reduced to 0 by Unempty Coffin,
could not be played with one face-up Cornfield. Looking at the engine, the three kinds of card are handled differently, and none matches the rule:

- **Unempty Coffin** lowers the **Actions** only, so Earth Mover still needs 2 Cornfields (the report).
- **Lost Golem and Cardboard Mansion** lower both, and when the cost reaches 0 they need **no** Landscape at all (the rule says 1).
- **Cards printed with cost 0 and a Landscape type** (Fire Dog, Hot Shot, Ragepop Totem...) also need no Landscape today.

## The position

Turn 3, the first seat (BMO) has 3 Actions, and has already played 3 Creatures this turn (three Ponies on the board). Its four Landscapes are, as in the report: **Cornfield** (face up), **Useless Swamp** (face up), and two face down (a Cornfield and a Sandy Lands, which have no type while face down).
So it controls exactly **one** face-up Cornfield, and **no** Sandy Lands and **no** Lava Flats. The hand is Unempty Coffin, Earth Mover, Lost Golem and Fire Dog.

## How to try it

Paste the scenario below on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md)) and press Start. Note which cards in your hand are playable (not dimmed), play **Unempty Coffin**, and look again.

## What to look for

| Card | Before the Coffin | After the Coffin |
|---|---|---|
| Earth Mover (Cornfield, cost 2) | needs 2 Cornfields: **not** playable | cost 0, needs **1** Cornfield: **playable**, and costs no Actions |
| Lost Golem (Sandy Lands, cost 3 - 3 = 0) | needs **1** Sandy Lands: none face up: **not** playable | same |
| Fire Dog (Lava Flats, cost 0) | needs **1** Lava Flats: none: **not** playable | same |

Before the fix (#126) the game differed: Earth Mover stayed unplayable after the Coffin (the report), and Lost Golem and Fire Dog were playable with no Landscape of their type.
A face-down Landscape has no type, so the two face-down ones count for nothing. To see them playable, change the scenario so a face-down Landscape is `sandy_lands` / `lava_flats` face **up**.

The same position runs as automated cases in `server/internal/engine/testdata/scenarios/cost-zero-*.json`, which also check a Rainbow card at cost 0 can be played with every Landscape face down.

## The scenario

```json
{
  "version": 1,
  "seed": 126,
  "actions": 3,
  "turn": {
    "number": 3,
    "entered": [
      [
        1,
        1,
        1,
        0
      ],
      [
        0,
        0,
        0,
        0
      ]
    ],
    "played": [
      {
        "card": "pony"
      },
      {
        "card": "pony"
      },
      {
        "card": "pony"
      }
    ],
    "drawn": [
      1,
      0
    ]
  },
  "players": [
    {
      "hero": "bmo",
      "deck_list": [
        {
          "card": "unempty-coffin"
        },
        {
          "card": "earth-mover"
        },
        {
          "card": "lost-golem"
        },
        {
          "card": "fire-dog"
        },
        {
          "card": "pony",
          "count": 3
        }
      ],
      "hand": [
        "unempty-coffin",
        "earth-mover",
        "lost-golem",
        "fire-dog"
      ],
      "lanes": [
        {
          "landscape": "cornfield",
          "creature": {
            "card": "pony"
          }
        },
        {
          "landscape": "useless_swamp",
          "creature": {
            "card": "pony"
          }
        },
        {
          "landscape": "cornfield",
          "face_down": true,
          "creature": {
            "card": "pony"
          }
        },
        {
          "landscape": "sandy_lands",
          "face_down": true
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
