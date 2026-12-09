# Scenarios

Positions to start a game from, for trying a card or a bug by hand. Each file here says **what it is used to test**, how to try it, what to look for, and has the
**scenario itself** in a code block to paste on the `/scenario` page (see [server/docs/scenario.md](../server/docs/scenario.md) for the format and the page).

| Scenario | Tests |
|---|---|
| [deforestation-exhaust.md](deforestation-exhaust.md) | [#129](https://github.com/Lukas-Simonson/CardWarsArena/issues/129): Deforestation's cost exhausts a Creature, it does not Floop it |
| [lumbercaddy-extra-buildings.md](lumbercaddy-extra-buildings.md) | [#128](https://github.com/Lukas-Simonson/CardWarsArena/issues/128): Lumbercaddy can move any Building in a Lane Burly Lumberjack gives extra Buildings |
| [cabin-of-many-woods-cost.md](cabin-of-many-woods-cost.md) | [#127](https://github.com/Lukas-Simonson/CardWarsArena/issues/127): the reduced cost of Cabin of Many Woods (and other cost reducers) is shown, and only Flooped Creatures reduce it |
| [cost-zero-landscape.md](cost-zero-landscape.md) | [#126](https://github.com/Lukas-Simonson/CardWarsArena/issues/126): a card reduced to cost 0 (or printed 0) still needs one Landscape of its type |
| [fire-dog-no-burn.md](fire-dog-no-burn.md) | [#105](https://github.com/Lukas-Simonson/CardWarsArena/issues/105): Fire Dog asks for a target only when a Creature has a burn token |
| [burn-turn-start.md](burn-turn-start.md) | [#125](https://github.com/Lukas-Simonson/CardWarsArena/issues/125): burn damage and the numbers it changes show together, at the start of a turn (see also [#161](https://github.com/Lukas-Simonson/CardWarsArena/issues/161)) |
| [mummy-offer-after-choice.md](mummy-offer-after-choice.md) | [#169](https://github.com/Lukas-Simonson/CardWarsArena/issues/169): a start-of-turn "return to hand" offer is kept after another trigger's question is answered |

## Adding one

1. Make the position (the sandbox's **Export position** on the game screen writes the board as it is now, or write it by hand) and try it.
2. Add `scenarios/<what-it-tests>.md` with: a title; the issue or card it is about; **What it tests**; **The position** (what is where, and why each piece is there);
   **How to try it**; **What to look for** (what is right, and what the bug looked like); and the scenario in a ```` ```json ```` block at the end. Add a row above.
3. `TestScenarioDocsLoad` loads the first `json` block of every file here against the real card data, so a scenario that stops loading (a card renamed or removed) fails
   `go test`. If the same position should also be checked automatically, add a case in `server/internal/engine/testdata/scenarios/` (see
   [server/docs/scenario-tests.md](../server/docs/scenario-tests.md)).

These are for people. The cases in `testdata/scenarios/` are what `go test` runs for behaviour; this folder is the readable record of positions worth coming back to.
