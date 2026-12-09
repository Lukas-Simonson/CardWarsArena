# Grand Mummy's start-of-turn offer survives another trigger's question

**Issue:** [#169](https://github.com/Lukas-Simonson/CardWarsArena/issues/169) (the same position runs as an automated test in `server/internal/engine/offer_choice_test.go`).
**Cards:** Grand Mummy (and Ms. Mummy, Sandmagus): "At the start of your turn, you may return it to its owner's hand. If you do, ..."; Jinxed Parrotrooper: "At the start of your turn, discard a card."

## What it tests

That the "return to hand" offer is still there after you answer a question another start-of-turn card asked first. The bug: answering the question counted as doing something else, so the offer was withdrawn.

## The position

Turn 3, Lemongrab. Grand Mummy is in Lane 2 and Jinxed Parrotrooper in Lane 3, both exhausted. You hold one Pony. It is the opponent's turn first: end it, and your turn starts.

## How to try it

1. Paste the scenario below on the `/scenario` page and press Start.
2. Finish your turn, then the opponent's. At the start of yours you are asked which card to discard: answer.
3. Look at Grand Mummy.

## What to look for

- **The bug:** Grand Mummy offers nothing after the discard.
- **Right:** Grand Mummy still offers to return to hand (draw 2). Playing a card or drawing first makes the offer lapse, as before.

## The scenario

```json
{
  "version": 1,
  "seed": 169,
  "turn": {
    "number": 3
  },
  "players": [
    {
      "hero": "lemongrab",
      "deck_list": [
        {
          "card": "grand-mummy"
        },
        {
          "card": "jinxed-parrotrooper"
        },
        {
          "card": "pony",
          "count": 3
        }
      ],
      "hand": [
        "pony"
      ],
      "lanes": [
        {
          "landscape": "sandy_lands"
        },
        {
          "landscape": "sandy_lands",
          "creature": {
            "card": "grand-mummy",
            "exhausted": true
          }
        },
        {
          "landscape": "sandy_lands",
          "creature": {
            "card": "jinxed-parrotrooper",
            "exhausted": true
          }
        },
        {
          "landscape": "sandy_lands"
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
      "hand": [],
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
