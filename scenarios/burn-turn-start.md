# Burn at the start of a turn: the numbers change with the animation

**Issue:** [#125](https://github.com/Lukas-Simonson/CardWarsArena/issues/125) (fixed in this folder's PR). General burn testing is [#161](https://github.com/Lukas-Simonson/CardWarsArena/issues/161).
**Rule:** a burning Creature takes 1 damage per burn token at the start of its controller's turn, and so does a burning player (each token costs 1 HP). The tokens stay.

## What it tests

That when a turn starts and burning deals damage, the numbers on the board (a Creature's DEF left, a player's HP in the shield) change **as the burn animation plays**, after the turn banner, and not before it.
The bug was that the result showed as soon as the turn changed, and the animation played afterwards.

## The position

It is turn 3 and the first seat (Finn) is to act. Both seats are burning.

| Seat | What is burning | What the burn does at the start of that seat's turn |
|---|---|---|
| Finn (you) | the player, 3 tokens, HP 20; Wall of Ears (DEF 4, exhausted so that you have no Fight to make) in Lane 1 with 1 token | HP down by 3; Wall of Ears DEF 4 to 3 |
| Jake (opponent) | the player, 2 tokens, HP 20 | HP 20 to 18 |
| Jake | Wall of Ears, Lane 4, 2 tokens | DEF 4 to 2: it survives |
| Jake | The Pig, Lane 2, 3 damage already (DEF 1 left), 2 tokens | it dies |
| Jake | Pony, Lane 3, 1 damage already (DEF 4 left), 1 token | DEF 4 to 3: it survives |

## How to try it

1. Paste the scenario below on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md)) and press Start.
2. End your turn (with your only Creature exhausted there is nothing to Fight with). Watch Jake's side as his turn starts.
3. Then, as Jake (in a sandbox room you play both seats), Fight with his Pony (Lane 3) and his Wall of Ears (Lane 4). The Lanes in front of them are empty, so they hit Finn for 1 and 2, and the turn ends. Watch Finn's side as your turn starts.

## What to look for

- **The bug:** as the turn changes, the HP shields and the DEF numbers already show the lower values, then the burn animation plays and nothing seems to change.
- **Right:** after the turn banner the numbers still show the old values (Jake HP 20, Wall of Ears DEF 4, The Pig DEF 1, Pony DEF 4); then the burn plays and each number drops as its red number floats up
  (Jake 18, Wall of Ears 2, Pony 3), and The Pig is shown dying with it. Draws come after.
- The HP bar and the Creatures that die were already timed with the animation; the numbers are what moved.
- The burn tokens stay, so the next turn start burns again.
- Same for your own side at the start of your turn: HP 3 lower (17 to 14, after the two hits), Wall of Ears DEF 4 to 3.

## The scenario

```json
{
  "version": 1,
  "seed": 125,
  "turn": {
    "number": 3
  },
  "players": [
    {
      "hero": "finn",
      "hp": 20,
      "burn": 3,
      "deck_list": [
        {
          "card": "wall-of-ears",
          "count": 2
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
          "landscape": "cornfield",
          "creature": {
            "card": "wall-of-ears",
            "exhausted": true,
            "effects": [
              {
                "type": "burn_token",
                "count": 1
              }
            ]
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
    },
    {
      "hero": "jake",
      "hp": 20,
      "burn": 2,
      "deck_list": [
        {
          "card": "wall-of-ears",
          "count": 2
        },
        {
          "card": "the-pig"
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
          "landscape": "cornfield"
        },
        {
          "landscape": "cornfield",
          "creature": {
            "card": "the-pig",
            "damage": 3,
            "effects": [
              {
                "type": "burn_token",
                "count": 2
              }
            ]
          }
        },
        {
          "landscape": "cornfield",
          "creature": {
            "card": "pony",
            "damage": 1,
            "effects": [
              {
                "type": "burn_token",
                "count": 1
              }
            ]
          }
        },
        {
          "landscape": "cornfield",
          "creature": {
            "card": "wall-of-ears",
            "effects": [
              {
                "type": "burn_token",
                "count": 2
              }
            ]
          }
        }
      ]
    }
  ]
}
```
