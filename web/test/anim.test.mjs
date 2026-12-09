import { test } from "node:test";
import assert from "node:assert/strict";
import { plan, paceFor, castCaption, HIT_DELAY, DIE_DELAY, LUNGE_MS, CAST_MS, TURN_PAUSE_MS, BANNER_MS, NUMBER_STAGGER, spreadNumbers } from "../js/anim.js";
import { view, cards } from "./fixtures.mjs";

const next = (mutate) => { const v = structuredClone(view()); mutate(v); return v; };
const ctx = { cards };
const kinds = (fx) => fx.map((f) => f.t);

test("a status transform is read as a rotation and a scale", async () => {
  const { turnOf } = await import("../js/anim.js");
  assert.deepEqual(turnOf("rotate(0deg) scale(1)"), { rot: 0, scale: 1 });
  assert.deepEqual(turnOf("rotate(-90deg) scale(0.7)"), { rot: -90, scale: 0.7 });
  assert.deepEqual(turnOf("rotate(90deg) scale(0.7)"), { rot: 90, scale: 0.7 });
  assert.deepEqual(turnOf(undefined), { rot: 0, scale: 1 });
});

test("nothing is animated for the first view or an unchanged one", () => {
  assert.deepEqual(plan(null, view(), [], ctx), []);
  assert.deepEqual(plan(view(), view(), [], ctx), []);
});

test("a Creature that appears drops in on its side; one that leaves leaves a ghost", () => {
  const entered = next((v) => { v.players[0].lanes[3].creature = { uid: 90, card: "cool-dog", owner: 0, damage: 0, status: "ready", attack: 2, defense: 7 }; });
  assert.deepEqual(plan(view(), entered, [], ctx), [{ t: "drop", seat: 0, lane: 3 }]);

  const gone = next((v) => { v.players[1].lanes[0].creature = null; });
  const fx = plan(view(), gone, [{ kind: "die", player: 1, card: 30 }], ctx);
  assert.deepEqual(fx, [{ t: "ghost", seat: 1, lane: 0, card: "cool-dog", status: "ready", thing: fx[0].thing, delay: DIE_DELAY }]);
  assert.equal(fx[0].thing.card, "cool-dog", "the ghost keeps what the Creature showed (ATK, DEF, tokens) until it goes");
  assert.equal(plan(view(), gone, [{ kind: "bounce", player: 1, card: 30 }], ctx)[0].delay, 0, "bounced, not destroyed: no lingering");
});

test("a Creature that moves lanes drops into the new one and leaves no ghost", () => {
  const moved = next((v) => { const c = v.players[1].lanes[0].creature; v.players[1].lanes[0].creature = null; v.players[1].lanes[2].creature = c; });
  assert.deepEqual(plan(view(), moved, [{ kind: "move", player: 1, card: 30, lane: 2 }], ctx), [{ t: "drop", seat: 1, lane: 2 }]);
});

test("a Fight: lunge first, then the blow lands", () => {
  const after = next((v) => { v.players[1].hp = 21; v.players[0].lanes[0].creature.status = "fought"; });
  const events = [{ kind: "attack", player: 0, card: 20 }, { kind: "hp_loss", player: 1, amount: 4 }];
  const fx = plan(view(), after, events, ctx);
  assert.deepEqual(fx.find((f) => f.t === "lunge"), { t: "lunge", seat: 0, lane: 0, up: true });
  assert.deepEqual(fx.find((f) => f.t === "hp"), { t: "hp", seat: 1, amount: 4, delay: HIT_DELAY, dx: 0, dy: 0, rot: 0 }, "a number alone on its target is where it always was");
  assert.equal(fx.find((f) => f.t === "hpbar").from, 88, "the bar slides down from where it was");
  assert.deepEqual(fx.find((f) => f.t === "settle"), { t: "settle", seat: 0, lane: 0, from: "rotate(0deg) scale(1)", to: "rotate(90deg) scale(0.7)", delay: LUNGE_MS }, "turns sideways only after its lunge");

  const dmg = plan(view(), view(), [{ kind: "attack", player: 1, card: 30, lane: 2 }, { kind: "damage", player: 0, card: 22, lane: 2, amount: 2 }], ctx);
  assert.deepEqual(dmg.map((f) => [f.t, f.seat, f.lane]), [["lunge", 1, 2], ["hit", 0, 2]]);
  assert.equal(dmg[1].delay, HIT_DELAY);
  assert.equal(plan(view(), view(), [{ kind: "damage", player: 1, card: 30, lane: 0, amount: 1 }], ctx)[0].delay, 0, "a spell's damage is immediate");
});

test("cards drawn, turns and spells", () => {
  const drew = next((v) => { v.players[0].hand.push({ uid: 99, card: "the-pig", owner: 0 }, { uid: 98, card: "the-pig", owner: 0 }); v.players[1].hand_count = 5; });
  const fx = plan(view(), drew, [], ctx);
  assert.deepEqual(fx.filter((f) => f.t === "deal").map((f) => [f.uid, f.delay]), [[99, 0], [98, 120]]);
  assert.ok(kinds(fx).includes("oppdraw"));

  const turn = plan(view(), view(), [{ kind: "turn_start", player: 1 }, { kind: "play", player: 0, card: 11, card_id: "corn-scepter" }, { kind: "play", player: 0, card: 10, card_id: "cool-dog" }], ctx);
  assert.deepEqual(turn, [{ t: "turn", seat: 1, mine: false, delay: 0 }, { t: "cast", card: "corn-scepter", seat: 0 }]);
});

test("a Floop turns at once; a cast spell is given time to be read", () => {
  const flooped = next((v) => { v.players[0].lanes[0].creature.status = "flooped"; });
  assert.equal(plan(view(), flooped, [{ kind: "floop", player: 0, card: 20 }], ctx)[0].delay, 0);
  assert.ok(paceFor([{ kind: "play", player: 0, card: 11, card_id: "corn-scepter" }], cards) >= CAST_MS, "the next update waits for the spell");
  assert.ok(paceFor([{ kind: "play", player: 0, card: 10, card_id: "cool-dog" }], cards) < CAST_MS);
});

test("a new Building pops in", () => {
  const built = next((v) => { v.players[0].lanes[3].building = { uid: 95, card: "blood-fortress", owner: 0, status: "ready" }; });
  assert.deepEqual(plan(view(), built, [], ctx), [{ t: "build", seat: 0, lane: 3 }]);
});

test("the turn changes only after the last action has played out, plus a pause", () => {
  const after = next((v) => { v.players[1].hp = 21; v.players[0].lanes[0].creature.status = "fought"; v.players[0].hand.push({ uid: 99, card: "the-pig", owner: 0 }); });
  const events = [{ kind: "attack", player: 0, card: 20 }, { kind: "hp_loss", player: 1, amount: 4 }, { kind: "turn_start", player: 1 }, { kind: "draw", player: 0, card: 99 }];
  const fx = plan(view(), after, events, ctx);
  const turn = fx.find((f) => f.t === "turn");
  const lastBlow = Math.max(...fx.filter((f) => ["hp", "hit", "hpbar", "settle", "lunge"].includes(f.t)).map((f) => (f.delay ?? 0) + 600));
  assert.ok(turn.delay >= lastBlow + TURN_PAUSE_MS - 100, "banner waits for the fight, then a pause");
  assert.equal(fx.find((f) => f.t === "deal").delay, turn.delay, "the new turn's draw waits with it");
  assert.ok(paceFor(events, cards) >= turn.delay + BANNER_MS, "the next update waits for the banner");

  const bare = plan(view(), view(), [{ kind: "turn_start", player: 1 }], ctx);
  assert.equal(bare[0].delay, 0, "nothing to wait for within this update");
  assert.ok(paceFor([{ kind: "turn_start", player: 1 }], cards) >= BANNER_MS);
});

test("only a bare turn change needs the pacer's pause; a last Fight does not", async () => {
  const { bareTurnChange } = await import("../js/anim.js");
  assert.equal(bareTurnChange({ events: [{ kind: "turn_start" }, { kind: "draw" }] }), true);
  assert.equal(bareTurnChange({ events: [{ kind: "attack" }, { kind: "damage" }, { kind: "turn_start" }] }), false);
  assert.equal(bareTurnChange({ events: [{ kind: "attack" }] }), false);
});

test("Creatures readied by a new turn stay turned until the turn banner shows", () => {
  const before = next((v) => { v.players[0].lanes[0].creature.status = "fought"; v.players[1].lanes[0].creature.status = "fought"; });
  const fx = plan(before, view(), [{ kind: "turn_start", player: 0 }], ctx);
  const turn = fx.find((f) => f.t === "turn");
  const settles = fx.filter((f) => f.t === "settle");
  assert.equal(settles.length, 2);
  for (const s of settles) assert.equal(s.delay, turn.delay);

  // after a last Fight the readying waits for the banner too, not for the blow
  const after = next((v) => { v.players[1].hp = 21; });
  const events = [{ kind: "attack", player: 1, card: 30 }, { kind: "hp_loss", player: 0, amount: 4 }, { kind: "turn_start", player: 0 }];
  const fx2 = plan(before, after, events, ctx);
  const t2 = fx2.find((f) => f.t === "turn");
  assert.ok(t2.delay > 0);
  assert.ok(fx2.filter((f) => f.refresh).every((f) => f.delay === t2.delay));
});

test("a spell the opponent casts is planned and announced with who cast it, just as one of mine is", () => {
  const events = [{ kind: "play", player: 1, card: 31, card_id: "corn-scepter" }];
  const fx = plan(view(), view(), events, ctx);
  assert.deepEqual(fx, [{ t: "cast", card: "corn-scepter", seat: 1 }]);
  const c = { cards, view: view(), names: ["Finn", "Jake"] };
  assert.equal(castCaption(fx[0], c), "Jake cast Corn Scepter");
  assert.equal(castCaption({ t: "cast", card: "corn-scepter", seat: 0 }, c), "You cast Corn Scepter");
  assert.equal(castCaption(fx[0], { ...c, names: [] }), "Seat 1 cast Corn Scepter"); // a seat with no name
  assert.ok(paceFor(events, cards) >= CAST_MS, "and the next update waits for it");
});

test("two spells in one update are both planned, in order", () => {
  const events = [{ kind: "play", player: 1, card: 31, card_id: "corn-scepter" }, { kind: "play", player: 1, card: 32, card_id: "corn-scepter" }];
  assert.equal(plan(view(), view(), events, ctx).filter((f) => f.t === "cast").length, 2);
});

// Burning ticks at the start of the new turn: it is shown after the Fight that ended the last turn, and after the banner.
test("burn damage plays after the final attack and the turn banner, all at once", () => {
  const after = next((v) => {
    v.players[1].hp = 21; v.players[0].hp = 23;
    v.players[0].lanes[0].creature.status = "fought";
  });
  const events = [
    { kind: "attack", player: 0, card: 20, lane: 0 }, { kind: "hp_loss", player: 1, amount: 4 },
    { kind: "turn_start", player: 1 },
    { kind: "damage", player: 1, card: 30, lane: 2, amount: 2, cause: "burn" },
    { kind: "damage", player: 1, card: 31, lane: 3, amount: 1, cause: "burn" },
    { kind: "hp_loss", player: 0, amount: 2, cause: "burn" },
  ];
  const fx = plan(view(), after, events, ctx);
  const turn = fx.find((f) => f.t === "turn");
  const attackHit = fx.find((f) => f.t === "hp" && !f.burn);
  const ticks = fx.filter((f) => f.burn);
  assert.equal(ticks.length, 3);
  assert.ok(ticks.every((f) => f.delay >= turn.delay + BANNER_MS), "every tick waits for the banner");
  assert.ok(ticks.every((f) => f.delay > attackHit.delay + 900), "and for the attack's damage to be over");
  assert.equal(new Set(ticks.map((f) => f.delay)).size, 1, "all at once, like other effects on several cards");
  assert.equal(fx.filter((f) => f.t === "hit").length, 2);
  // the bar for the player who burns moves in its own step, after the banner
  const bars = fx.filter((f) => f.t === "hpbar" && f.seat === 0);
  assert.equal(bars.length, 1);
  assert.ok(bars[0].late && bars[0].delay >= turn.delay + BANNER_MS);
  // the turn's pace leaves room for all of it
  assert.ok(paceFor(events, cards) >= ticks[0].delay + 900, "the next update waits for the burn");
});

test("burn damage with no attack still waits for the banner, and a death waits for its tick", () => {
  const after = next((v) => { v.players[1].lanes[0].creature = null; });
  const events = [
    { kind: "turn_start", player: 1 },
    { kind: "damage", player: 1, card: 30, lane: 0, amount: 3, cause: "burn" },
    { kind: "die", player: 1, card: 30, lane: 0 },
  ];
  const fx = plan(view(), after, events, ctx);
  const turn = fx.find((f) => f.t === "turn"), hit = fx.find((f) => f.t === "hit"), ghost = fx.find((f) => f.t === "ghost");
  assert.equal(turn.delay, 0);
  assert.ok(hit.delay >= BANNER_MS && hit.burn);
  assert.equal(ghost.delay, hit.delay + DIE_DELAY, "it falls after the burn that destroyed it");
  assert.ok(paceFor(events, cards) >= ghost.delay + 560);
});

test("burning at the start of a turn is not an action: a turn that only burns is still a bare turn change", async () => {
  const { bareTurnChange, startOfTurn } = await import("../js/anim.js");
  const ev = [{ kind: "turn_start" }, { kind: "damage", cause: "burn" }, { kind: "hp_loss", cause: "burn" }, { kind: "draw" }];
  assert.equal(bareTurnChange({ events: ev }), true);
  assert.equal(startOfTurn(ev).length, 2);
  assert.equal(startOfTurn([{ kind: "damage" }, { kind: "turn_start" }]).length, 0, "damage before the turn starts is the last action's");
});

// Floating numbers that start together on one target must not sit on each other.
const num = (over) => ({ t: "hit", seat: 1, lane: 0, amount: 1, delay: 0, ...over });

test("two hits at once on one Creature get different places and starts, each a little after the last", () => {
  const fx = [num({}), num({}), num({})];
  spreadNumbers(fx);
  const spots = fx.map((f) => `${f.dx},${f.dy},${f.rot}`);
  assert.equal(new Set(spots).size, 3, "three different places");
  assert.deepEqual(fx.map((f) => f.delay), [0, NUMBER_STAGGER, 2 * NUMBER_STAGGER]);
  assert.deepEqual([fx[0].dx, fx[0].dy, fx[0].rot], [0, 0, 0], "the first is where it always was");
  assert.ok(fx.every((f) => Math.abs(f.dx) <= 60), "all stay on the card");
});

test("numbers on different targets, or far apart in time, are left alone", () => {
  const fx = [num({}), num({ lane: 1 }), num({ seat: 0 }), num({ delay: 2000 })];
  spreadNumbers(fx);
  assert.ok(fx.every((f) => f.dx === 0 && f.rot === 0 && f.delay === (f.delay >= 2000 ? 2000 : 0)));
});

test("heal and damage on one Creature sit apart: heal to the left, damage to the right", () => {
  const fx = [num({ t: "hit" }), num({ t: "heal" })];
  spreadNumbers(fx);
  const [hit, heal] = fx;
  assert.ok(heal.dx < 0 && hit.dx > 0, `heal ${heal.dx}, damage ${hit.dx}`);
  // a player's go above and below, away from the avatar they sit beside
  const p = [num({ t: "hp" }), num({ t: "hpgain" })];
  spreadNumbers(p);
  assert.ok(p[1].dy < 0 && p[0].dy > 0 && p.every((f) => f.dx >= 0), "heal above, damage below, never towards the avatar");
});

test("the burn step is spread on its own, apart from the Fight's numbers", () => {
  const fx = [num({ delay: 260 }), num({ delay: 0, late: true }), num({ delay: 0, late: true })];
  spreadNumbers(fx);
  assert.equal(fx[0].dx, 0, "the Fight's hit is not moved by the burn that comes after the banner");
  assert.notEqual(fx[1].dx, fx[2].dx);
});

test("plan() gives the numbers of one update their places, and the same update the same places", () => {
  const events = [{ kind: "damage", player: 1, card: 30, lane: 0, amount: 1 }, { kind: "damage", player: 1, card: 30, lane: 0, amount: 1 }, { kind: "heal", player: 1, card: 30, lane: 0, amount: 2 }];
  const after = next((v) => { v.players[1].lanes[0].creature.damage = 1; });
  const a = plan(view(), after, events, ctx).filter((f) => f.t === "hit" || f.t === "heal");
  const b = plan(view(), after, events, ctx).filter((f) => f.t === "hit" || f.t === "heal");
  assert.deepEqual(a, b);
  assert.equal(new Set(a.map((f) => `${f.dx},${f.dy}`)).size, 3);
});

import { CAST_THEIRS_MS, castMs, stageMs, AFTER_CAST_MS } from "../js/anim.js";

test("the opponent's spell stays on show longer than your own", () => {
  assert.equal(castMs(0, 0), CAST_MS);
  assert.equal(castMs(1, 0), CAST_THEIRS_MS);
  assert.ok(CAST_THEIRS_MS >= 2 * CAST_MS, "long enough to read");
  const mine = [{ kind: "play", player: 0, card: 11, card_id: "corn-scepter" }];
  const theirs = [{ kind: "play", player: 1, card: 11, card_id: "corn-scepter" }];
  assert.equal(stageMs(mine, cards, 0), CAST_MS - 150);
  assert.equal(stageMs(theirs, cards, 0), CAST_THEIRS_MS - 150);
  assert.equal(stageMs([{ kind: "play", player: 1, card: 10, card_id: "cool-dog" }], cards, 0), 0, "a Creature is not a spell");
  assert.equal(paceFor(mine, cards, 0), CAST_MS - 150 + AFTER_CAST_MS);
  assert.equal(paceFor(theirs, cards, 0), CAST_THEIRS_MS - 150 + AFTER_CAST_MS, "the next update waits for the longer spell");
  // both seats casting in one update: the longer one sets the wait
  assert.equal(stageMs([...mine, ...theirs], cards, 0), CAST_THEIRS_MS - 150);
  // a spell and then the turn changing waits for the spell too
  assert.ok(paceFor([...theirs, { kind: "turn_start", player: 0 }], cards, 0) >= CAST_THEIRS_MS - 150 + BANNER_MS);
});

test("the numbers burning changes are held until its animation, then change (#125)", async (t) => {
  const { holdNumbers } = await import("../js/anim.js");
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const node = (n) => ({ textContent: String(n) });
  const def = { lastChild: node(1) }, hp = { lastChild: node(20) }, other = { lastChild: node(3) };
  const root = { querySelector: (sel) => ({
    '.tile[data-seat="1"][data-lane="2"] .tstat.def': def,
    '.shield[data-seat="0"] span': hp,
    '.tile[data-seat="0"][data-lane="0"] .tstat.def': other,
  })[sel] ?? null };
  holdNumbers(root, [
    { t: "hit", seat: 1, lane: 2, amount: 1, delay: 3000, late: true },
    { t: "hit", seat: 1, lane: 2, amount: 2, delay: 3000, late: true }, // two hits on one Creature
    { t: "hp", seat: 0, amount: 2, delay: 3000, late: true },
    { t: "hit", seat: 0, lane: 0, amount: 1, delay: 0 },                // not the start of a turn: left alone
    { t: "hit", seat: 1, lane: 5, amount: 1, delay: 3000, late: true }, // the Creature died: nothing on screen
  ]);
  assert.equal(def.lastChild.textContent, "4", "DEF shows what it was before the burning");
  assert.equal(hp.lastChild.textContent, "22");
  assert.equal(other.lastChild.textContent, "3");
  t.mock.timers.tick(3100);
  assert.equal(def.lastChild.textContent, "4", "not yet: the animation has not started");
  t.mock.timers.tick(100);
  assert.equal(def.lastChild.textContent, "1");
  assert.equal(hp.lastChild.textContent, "20");
});

test("a Creature that burning kills keeps its numbers until it dies, and a hit on a Creature not yet hurt waits to turn it red (#125)", () => {
  const prev = view();
  prev.players[1].lanes[0].creature = { uid: 90, card: "cool-dog", status: "ready", damage: 0, tokens: { attack: 1 } };
  prev.players[1].lanes[1].creature = { uid: 91, card: "cool-dog", status: "ready", damage: 1 };
  const events = [{ kind: "turn_start", player: 1 }, { kind: "damage", player: 1, lane: 0, card: 90, amount: 1, cause: "burn" }, { kind: "damage", player: 1, lane: 1, card: 91, amount: 1, cause: "burn" }, { kind: "die", player: 1, lane: 0, card: 90 }];
  const v = next((x) => { x.players[1].lanes[0].creature = null; x.players[1].lanes[1].creature = { uid: 91, card: "cool-dog", status: "ready", damage: 2 }; });
  const fx = plan(prev, v, events, ctx);
  const ghost = fx.find((f) => f.t === "ghost");
  assert.equal(ghost.thing.tokens.attack, 1);
  assert.equal(ghost.thing.damage, 0);
  const hits = fx.filter((f) => f.t === "hit");
  assert.deepEqual(hits.map((f) => [f.lane, f.wasHurt]), [[0, false], [1, true]]);
});
