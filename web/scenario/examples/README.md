# Scenario examples

Positions to paste on the `/scenario` page (see [server/docs/scenario.md](../../../server/docs/scenario.md)) for trying something by hand. A test
(`TestTheScenarioExamplesLoad`) keeps every file here loadable.

## `deforestation-exhaust.json`: #129, Deforestation Floops the Creature it should exhaust

Seat 1 (the first seat, Cake) has three Creatures in a row and **Deforestation** in hand, with 3 Actions and four Cornfield Landscapes:

| Lane | Creature | ATK now | Why it is here |
|---|---|---|---|
| 1 | Druid of the Cob | 1 | "Flooped Creatures you control have +1 ATK" |
| 2 | Kernel Queen | 1 | "+1 ATK for each Flooped Creature you control" |
| 3 | Husker Champion | 1 | the Creature to exhaust |

The deck holds the Buildings Farmhouse and Blood Castle to search for.

**To try it:** load the scenario, then play Deforestation, choose **Husker Champion** for "Exhaust", choose a Building, and choose its Lane.

**What to look at after the Creature is exhausted:**

- the **state shown on Husker Champion** and the **log line**;
- the **ATK** of the three Creatures. If the exhausted Creature counts as *Flooped*, Druid of the Cob gives Husker Champion +1 and Kernel Queen gets +1 for it. If it is exhausted without being Flooped, no ATK changes;
- whether it can Fight (an exhausted Creature cannot be Activated), and that it Readies at the start of the next turn.

**What the game should do** (the fix for #129, in its own PR): the Champion becomes **Exhausted** (turned to the top, labelled "Exhausted", the log says "Husker Champion is exhausted"), and the ATKs stay **1, 1, 1**, because it is not Flooped. Without the fix it becomes Flooped and the ATKs go from 1, 1, 1 to Druid 1, Kernel Queen 2, Husker Champion 2.

For comparison, put a Creature with a real FLOOP ability (The Pig) in a lane and Floop it: that one should raise the same ATKs, since it is Flooped.
