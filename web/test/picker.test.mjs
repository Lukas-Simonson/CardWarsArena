import { test } from "node:test";
import assert from "node:assert/strict";
import { ActionPicker, discardSeats, sources, sourceKey, kindKey, slotsOf, tokenOfRef, parseToken, isGeneral, floopKinds, kindLabel } from "../js/picker.js";
import { buildPrompt } from "../js/prompt.js";
import { view, ctxFor } from "./fixtures.mjs";

const creatureRef = (player, lane) => ({ kind: "creature", player, lane });
const play = (card, lane, targets) => ({ kind: "play_card", card, lane, ...(targets ? { targets } : {}) });

test("general actions have no source; others group by source", () => {
  const legal = [{ kind: "draw" }, { kind: "end_main" }, play(10, 0), play(10, 3), { kind: "attack", lane: 2 }, { kind: "floop", lane: 0, source: "creature" }, { kind: "activate", lane: 1, source: "building", index: 1 }];
  assert.ok(isGeneral(legal[0]) && isGeneral(legal[1]));
  const s = sources(legal);
  assert.deepEqual(Object.keys(s).sort(), ["hand:10", "lane:0:creature", "lane:1:building", "lane:2:creature"]);
  assert.equal(s["hand:10"].length, 2);
  assert.equal(sourceKey({ kind: "play_pending" }), "pending");
  assert.equal(kindKey(legal[6]), "activate:1");
});

test("tokens round-trip", () => {
  assert.equal(tokenOfRef({ kind: "creature", player: 1, lane: 2 }), "creature:1:2");
  assert.equal(tokenOfRef({ kind: "discard_card", player: 0, card: 13 }), "discard_card:0:13");
  assert.equal(tokenOfRef({ kind: "hand_card", player: 0, card: 12 }), "hand_card:12");
  assert.deepEqual(parseToken("dest:3"), { kind: "dest", lane: 3 });
  assert.deepEqual(parseToken("creature:1:2"), { kind: "creature", player: 1, lane: 2 });
  assert.deepEqual(parseToken("discard_card:0:13"), { kind: "discard_card", player: 0, uid: 13 });
});

test("a Creature needs a lane; a Spell does not", () => {
  const ctx = ctxFor();
  assert.deepEqual(slotsOf(play(10, 2), ctx), [["dest:2"]]);
  assert.deepEqual(slotsOf(play(11, 0, [[creatureRef(1, 0)]]), ctx), [["creature:1:0"]]);
});

test("a Creature is placed with one click on a lane", () => {
  const ctx = ctxFor();
  const p = new ActionPicker([play(10, 0), play(10, 1), play(10, 3)], ctx);
  assert.equal(p.result(), null, "nothing is sent before a click");
  assert.deepEqual(p.options().tokens, ["dest:0", "dest:1", "dest:3"]);
  assert.equal(p.pick("dest:9"), false);
  assert.ok(p.pick("dest:1"));
  assert.deepEqual(p.result(), play(10, 1));
});

test("a choice-free Spell waits for confirm()", () => {
  const ctx = ctxFor();
  const p = new ActionPicker([{ kind: "play_card", card: 11 }], ctx);
  assert.equal(p.result(), null);
  assert.deepEqual(p.options().tokens, []);
  assert.deepEqual(p.confirm(), { kind: "play_card", card: 11 });
});

test("targets narrow the actions and an optional slot offers Skip", () => {
  const ctx = ctxFor();
  const a = [play(11, 0, [[creatureRef(1, 0)]]), play(11, 0, [[creatureRef(1, 2)]]), play(11, 0, [[]])];
  const p = new ActionPicker(a, ctx);
  assert.deepEqual(p.options().tokens, ["creature:1:0", "creature:1:2"]);
  assert.ok(p.options().can_skip);
  assert.equal(p.options().skip_label, "Skip");
  assert.ok(p.skip());
  assert.deepEqual(p.result(), a[2]);
});

test("slots that every action leaves empty need no click", () => {
  const ctx = ctxFor();
  const a = [
    play(11, 0, [[], [], []]),
    play(11, 0, [[], [], [{ kind: "lane", player: 0, lane: 1 }]]),
    play(11, 0, [[], [], [{ kind: "lane", player: 0, lane: 2 }]]),
  ];
  const p = new ActionPicker(a, ctx);
  assert.deepEqual(p.options().tokens, ["lane:0:1", "lane:0:2"], "the first two empty slots are already closed");
  assert.ok(p.options().can_skip, "the third is optional");
  assert.ok(p.pick("lane:0:2"));
  assert.deepEqual(p.result(), a[2]);
});

test("several targets in one slot are chosen one by one", () => {
  const ctx = ctxFor();
  const both = [creatureRef(1, 0), creatureRef(1, 2)];
  const a = [play(11, 0, [[creatureRef(1, 0)]]), play(11, 0, [both])];
  const p = new ActionPicker(a, ctx);
  assert.ok(p.pick("creature:1:0"));
  assert.equal(p.result(), null, "still ambiguous: Done or one more");
  assert.equal(p.options().skip_label, "Done");
  assert.deepEqual(p.options().tokens, ["creature:1:2"]);
  assert.ok(p.pick("creature:1:2"));
  assert.deepEqual(p.result(), a[1]);
});

test("a source with several kinds lists them, and restricts to one", () => {
  const ctx = ctxFor();
  const acts = [{ kind: "attack", lane: 0 }, { kind: "floop", lane: 0, source: "creature", targets: [[creatureRef(1, 0)]] }];
  assert.deepEqual(new ActionPicker(acts, ctx).kinds(), ["attack", "floop"]);
  const f = new ActionPicker(acts, ctx, "floop");
  assert.deepEqual(f.options().tokens, ["creature:1:0"]);
  assert.ok(f.pick("creature:1:0"));
  assert.deepEqual(f.result(), acts[1]);
});

test("cost targets come before effect targets", () => {
  const ctx = ctxFor();
  const a = { kind: "play_card", card: 11, cost_targets: [[{ kind: "hand_card", player: 0, card: 12 }]], targets: [[creatureRef(1, 0)]] };
  const p = new ActionPicker([a], ctx);
  assert.deepEqual(p.options().tokens, ["hand_card:12"]);
  assert.ok(p.pick("hand_card:12"));
  assert.deepEqual(p.options().tokens, ["creature:1:0"]);
  assert.ok(p.pick("creature:1:0"));
  assert.deepEqual(p.result(), a);
});

test("token order does not depend on the order the server listed actions", () => {
  const ctx = ctxFor();
  const a = [play(10, 3), play(10, 0), play(10, 1)];
  assert.deepEqual(new ActionPicker(a, ctx).options().tokens, new ActionPicker([...a].reverse(), ctx).options().tokens);
});

// ---- prompt

const myTurn = (over) => ctxFor(view({ legal: [{ kind: "draw" }], ...over }));

test("prompt: waiting, idle, fight phase", () => {
  assert.match(buildPrompt(ctxFor(view({ awaiting: [1] })), false, "", null, false).text, /Waiting for Jake/);
  assert.match(buildPrompt(myTurn(), true, "", null, false).text, /click a glowing card/);
  assert.match(buildPrompt(myTurn({ phase: "fight" }), true, "", null, false).text, /Fight!/);
  assert.equal(buildPrompt(myTurn({ over: true }), true, "", null, false).text, "Game over");
});

test("prompt: choosing a lane, a target, and confirming", () => {
  const ctx = myTurn();
  const lanes = new ActionPicker([play(10, 0), play(10, 1)], ctx);
  const p1 = buildPrompt(ctx, true, "hand:10", lanes, false);
  assert.equal(p1.text, "Choose a lane for Cool Dog");
  assert.ok(p1.cancel);
  const spell = new ActionPicker([{ kind: "play_card", card: 11 }], ctx);
  const p2 = buildPrompt(ctx, true, "hand:11", spell, false);
  assert.equal(p2.confirm, "Cast Corn Scepter");
  const targets = new ActionPicker([play(11, 0, [[creatureRef(1, 0)]]), play(11, 0, [[]])], ctx);
  const p3 = buildPrompt(ctx, true, "hand:11", targets, false);
  assert.equal(p3.text, "Choose a target for Corn Scepter (optional)");
  assert.equal(p3.skip, "Skip");
});

test("prompt: asks which kind first", () => {
  const ctx = myTurn();
  const acts = [{ kind: "attack", lane: 0 }, { kind: "floop", lane: 0, source: "creature" }];
  const p = buildPrompt(ctx, true, "lane:0:creature", new ActionPicker(acts, ctx), true);
  assert.equal(p.text, "What should The Pig do?");
  assert.deepEqual(p.kinds, [["attack", "Fight"], ["floop", "Floop"]]);
});

// ---- choices (the modal)

test("choose answers a Choice and belongs to no card on the board", () => {
  assert.ok(isGeneral({ kind: "choose", option: 3 }));
  assert.deepEqual(sources([{ kind: "choose", option: 3 }]), {});
});

test("prompt: a Choice tells the decider to use the dialog and everyone else to wait", () => {
  const question = { player: 0, card: "corn-scepter", text: { key: "question.discard", params: { n: 2 } }, answer: "hand", options: [] };
  const mine = ctxFor(view({ question, legal: [{ kind: "choose", option: 0 }] }));
  assert.match(buildPrompt(mine, true, "", null, false).text, /Corn Scepter: make your choice in the dialog/);
  const theirs = ctxFor(view({ question: { ...question, player: 1 }, awaiting: [1] }));
  assert.match(buildPrompt(theirs, false, "", null, false).text, /Waiting for Jake to decide \(Corn Scepter\)/);
});

test("the picker says what each choice is for", async () => {
  const { ActionPicker } = await import("../js/picker.js");
  const { ctxFor, view } = await import("./fixtures.mjs");
  const ref = (lane) => ({ kind: "creature", player: 0, lane });
  const act = (heal, hurt) => ({ kind: "activate", lane: 0, targets: [heal, hurt], labels: ["Heal 1 damage from", "Deal 1 damage to"] });
  const p = new ActionPicker([act([ref(1)], []), act([], [ref(1)]), act([ref(1)], [ref(2)])], ctxFor(view()));
  assert.equal(p.label(), "Heal 1 damage from");
  p.pick("creature:0:1"); // both remaining choices heal it, so that slot is done
  assert.equal(p.label(), "Deal 1 damage to");

  const q = new ActionPicker([act([], []), act([ref(1)], []), act([ref(1), ref(2)], []), act([], [ref(1)])], ctxFor(view()));
  assert.equal(q.options().skip_label, "Next: Deal 1 damage to", "the button names the step it leads to");
  q.pick("creature:0:1");
  assert.equal(q.options().skip_label, "Next: Deal 1 damage to");
  q.skip();
  assert.equal(q.options().skip_label, "Skip", "the last step just ends");
});

test("prompt: a labelled choice says what it is for", () => {
  const ctx = ctxFor(view());
  const me = ctx.view.players[ctx.view.you];
  const mine = me.lanes.findIndex((l) => l.creature);
  const ref = (lane) => ({ kind: "creature", player: ctx.view.you, lane });
  const act = (heal, hurt) => ({ kind: "activate", lane: mine, targets: [heal, hurt], labels: ["Heal 1 damage from", "Deal 1 damage to"] });
  const picker = new ActionPicker([act([ref(mine)], []), act([], [ref(mine)])], ctx);
  const p = buildPrompt(ctx, true, `lane:${mine}:creature`, picker, false);
  assert.match(p.text, /^(Step \d of \d: )?Heal 1 damage from: choose a target for /);
});

test("a Hero's ability is its own source and is prompted by the Hero's name", () => {
  const ability = { kind: "activate", source: "hero", index: 0, targets: [[{ kind: "hand_card", player: 0, card: 10 }], [creatureRef(1, 0)]] };
  assert.equal(sourceKey(ability), "hero");
  assert.deepEqual(Object.keys(sources([{ kind: "draw" }, ability, play(10, 0)])).sort(), ["hand:10", "hero"]);
  const v = view({ legal: [ability] });
  v.players[0].hero = { uid: 2, card: "the-pig", owner: 0 };
  const picker = new ActionPicker([ability], ctxFor(v));
  const prompt = buildPrompt(ctxFor(v), true, "hero", picker, false);
  assert.match(prompt.text, /The Pig/);
});

test("removing a frozen token is a source of its own: a Landscape, and the card to discard", () => {
  const ctx = ctxFor();
  const legal = [
    { kind: "thaw", lane: 2, card: 31 }, { kind: "thaw", lane: 2, card: 32 }, { kind: "thaw", lane: 0, card: 31 }, { kind: "draw" },
  ];
  assert.equal(sourceKey(legal[0]), "thaw:2");
  assert.equal(kindKey(legal[0]), "thaw");
  assert.deepEqual(Object.keys(sources(legal)).sort(), ["thaw:0", "thaw:2"]);
  assert.deepEqual(slotsOf(legal[0], ctx), [["hand_card:31"]]);

  const p = new ActionPicker(sources(legal)["thaw:2"], ctx, "thaw");
  assert.equal(p.result(), null, "nothing is discarded before a click");
  assert.deepEqual(p.options().tokens, ["hand_card:31", "hand_card:32"]);
  assert.equal(p.pick("hand_card:32"), true);
  assert.deepEqual(p.result(), { kind: "thaw", lane: 2, card: 32 });
});


test("a card's two Floops are told apart, the first keeping the plain key", () => {
  const own = { kind: "floop", lane: 0 }, granted = { kind: "floop", lane: 0, index: 1, via: "hero" };
  assert.equal(kindKey(own), "floop");
  assert.equal(kindKey(granted), "floop:1");
  assert.deepEqual(floopKinds([own, granted, { ...granted, targets: [] }, { kind: "attack", lane: 0 }]), ["floop", "floop:1"]);
  assert.deepEqual(floopKinds([granted]), ["floop:1"]); // only the granted one is usable: no choice to make
  assert.equal(kindLabel("floop:1", "hero"), "Floop (Hero's)");
  assert.equal(kindLabel("floop"), "Floop");
});

// Reclaim Landscape: flip a face-down Landscape, move a Building to a Lane without one; every part optional, and the Lane
// is asked only once a Building is chosen (the server lists exactly the combinations that make sense).
const reclaim = (() => {
  const flip = { kind: "landscape", player: 0, lane: 1 }, building = { kind: "building", player: 0, lane: 0 };
  const labels = ["Flip", "Move", "Move to"], skip_labels = ["Don't flip a Landscape", "Don't move a Building", ""];
  const act = (targets) => ({ kind: "play_card", card: 11, targets, labels, skip_labels });
  const lanes = [2, 3].map((lane) => ({ kind: "lane", player: 0, lane }));
  return [
    act([[], [], []]), act([[flip], [], []]),
    ...lanes.flatMap((l) => [act([[], [building], [l]]), act([[flip], [building], [l]])]),
  ];
})();

test("Reclaim Landscape: skipping the Building never asks for a Lane, and the skip says what it skips", () => {
  const ctx = myTurn();
  const p = new ActionPicker(reclaim, ctx);
  const o1 = p.options();
  assert.deepEqual(o1.tokens, ["landscape:0:1"]);
  assert.equal(o1.skip_label, "Don't flip a Landscape");
  assert.equal(o1.optional, true);
  assert.equal(buildPrompt(ctx, true, "hand:11", p, false).text, "Step 1 of 3: Flip: choose a Landscape for Corn Scepter (optional)");
  assert.ok(p.skip());
  const o2 = p.options();
  assert.deepEqual(o2.tokens, ["building:0:0"]);
  assert.equal(o2.skip_label, "Don't move a Building");
  assert.ok(p.skip());
  // the Lane question is not asked: nothing is left to click, and the card is not played by that click
  assert.deepEqual(p.options().tokens, []);
  assert.equal(p.result(), null);
  const prompt = buildPrompt(ctx, true, "hand:11", p, false);
  assert.equal(prompt.text, "This won't do anything: Corn Scepter has nothing chosen.");
  assert.equal(prompt.confirm, "Cast Corn Scepter anyway");
  assert.deepEqual(p.confirm().targets, [[], [], []]);
});

test("Reclaim Landscape: flip only waits for a Confirm that says what is skipped", () => {
  const ctx = myTurn();
  const p = new ActionPicker(reclaim, ctx);
  assert.ok(p.pick("landscape:0:1"));
  assert.equal(p.options().skip_label, "Don't move a Building");
  assert.ok(p.skip());
  assert.equal(p.result(), null);
  const prompt = buildPrompt(ctx, true, "hand:11", p, false);
  assert.match(prompt.text, /^Flip .*\(your, lane 2\)\. Don't move a Building\.$/);
  assert.equal(prompt.confirm, "Cast Corn Scepter");
});

test("Reclaim Landscape: move only asks which Lane, then summarizes before it is cast", () => {
  const ctx = myTurn();
  const p = new ActionPicker(reclaim, ctx);
  assert.ok(p.skip()); // no flip
  assert.ok(p.pick("building:0:0"));
  const o = p.options();
  assert.deepEqual(o.tokens, ["lane:0:2", "lane:0:3"]);
  assert.equal(o.optional, false, "a Building to move needs somewhere to go");
  assert.equal(buildPrompt(ctx, true, "hand:11", p, false).text, "Step 2 of 2: Move to: choose a lane for Corn Scepter", "a card with several steps numbers them");
  assert.ok(p.pick("lane:0:3"));
  assert.equal(p.result(), null, "the flip was declined, so it is confirmed first");
  assert.match(buildPrompt(ctx, true, "hand:11", p, false).text, /^Don't flip a Landscape\. Move building \(your, lane 1\)\. Move to lane 4 \(your side\)\.$/);
});

test("Reclaim Landscape: flip and move together are played at the last click", () => {
  const ctx = myTurn();
  const p = new ActionPicker(reclaim, ctx);
  assert.ok(p.pick("landscape:0:1"));
  assert.ok(p.pick("building:0:0"));
  assert.ok(p.pick("lane:0:2"));
  const a = p.result();
  assert.ok(a, "nothing was declined: no confirmation needed");
  assert.deepEqual(a.targets.map((s) => s.length), [1, 1, 1]);
});

test("a card without wording for skipping is played at the last click as before", () => {
  const ctx = myTurn();
  const p = new ActionPicker([play(11, 0, [[creatureRef(1, 0)]]), play(11, 0, [[]])], ctx);
  assert.ok(p.skip());
  assert.deepEqual(p.result().targets, [[]]);
});

// Heal-or-damage cards (Green Candy, Auto-Plucker): pick the Creature first, then say what to do to it.
const healOrDamage = (() => {
  const c0 = { kind: "creature", player: 0, lane: 0 }, c1 = { kind: "creature", player: 0, lane: 1 };
  const labels = ["Heal 1 damage", "Deal 1 damage"], skip_labels = ["Don't heal or deal damage", ""], groups = ["mode", "mode"];
  const act = (targets) => ({ kind: "play_card", card: 11, targets, labels, skip_labels, groups });
  // c0 is damaged (may be healed or damaged), c1 is whole (damage only)
  return [act([[], []]), act([[c0], []]), act([[], [c0]]), act([[], [c1]])];
})();

test("heal-or-damage: the Creature is chosen first, then heal or damage directly", () => {
  const ctx = myTurn();
  const p = new ActionPicker(healOrDamage, ctx);
  const o = p.options();
  assert.deepEqual(o.tokens, ["creature:0:0", "creature:0:1"]);
  assert.equal(o.skip_label, "Don't heal or deal damage");
  assert.ok(p.pick("creature:0:0"));
  const modes = p.options();
  assert.deepEqual(modes.modes, [{ token: "mode:0", label: "Heal 1 damage" }, { token: "mode:1", label: "Deal 1 damage" }]);
  const prompt = buildPrompt(ctx, true, "hand:11", p, false);
  assert.equal(prompt.text, "What should Corn Scepter do to it?");
  assert.deepEqual(prompt.modes, [["mode:0", "Heal 1 damage"], ["mode:1", "Deal 1 damage"]]);
  assert.ok(p.pick("mode:1"));
  assert.deepEqual(p.result().targets, [[], [{ kind: "creature", player: 0, lane: 0 }]]);
});

test("heal-or-damage: a Creature with only one possible use still asks, offering just that", () => {
  const p = new ActionPicker(healOrDamage, myTurn());
  assert.ok(p.pick("creature:0:1"));
  assert.deepEqual(p.options().modes.map((m) => m.token), ["mode:1"]);
});

test("heal-or-damage: choosing nothing is confirmed with a warning", () => {
  const ctx = myTurn();
  const p = new ActionPicker(healOrDamage, ctx);
  assert.ok(p.skip());
  assert.equal(p.result(), null);
  const prompt = buildPrompt(ctx, true, "hand:11", p, false);
  assert.equal(prompt.text, "This won't do anything: Corn Scepter has nothing chosen.");
  assert.equal(prompt.confirm, "Cast Corn Scepter anyway");
});

// Apple Pieclops: heal some Creatures and damage others, each chosen as "which Creature", then "heal or damage it".
test("heal-and-damage-several: each Creature is picked, then healed or damaged, until Done", () => {
  const ctx = myTurn();
  const c = (lane) => ({ kind: "creature", player: 0, lane });
  const labels = ["Heal 1 damage", "Deal 1 damage"], groups = ["mode", "mode"];
  const act = (h, d) => ({ kind: "activate", lane: 0, targets: [h.map(c), d.map(c)], labels, groups });
  const all = [act([], []), act([1], []), act([], [1]), act([2], []), act([], [2]), act([1], [2]), act([2], [1]), act([1, 2], []), act([], [1, 2])];
  const p = new ActionPicker(all, ctx);
  assert.deepEqual(p.options().tokens, ["creature:0:1", "creature:0:2"]);
  assert.ok(p.options().can_skip); // heal and damage nothing
  assert.ok(p.pick("creature:0:1"));
  assert.equal(p.options().can_skip, false); // the mode is owed
  assert.deepEqual(p.options().modes.map((m) => m.label), ["Heal 1 damage", "Deal 1 damage"]);
  assert.ok(p.pick("mode:0"));
  assert.deepEqual(p.options().tokens, ["creature:0:2"]); // the healed one is not offered again
  assert.ok(p.options().can_skip);
  assert.ok(p.pick("creature:0:2"));
  assert.deepEqual(p.options().modes.map((m) => m.token), ["mode:0", "mode:1"]);
  assert.ok(p.pick("mode:1"));
  assert.deepEqual(p.result().targets, [[c(1)], [c(2)]]);
});

// Blood Transfusion: remove a card from either player's discard pile, then heal a Creature.
test("a card that takes from either discard pile shows both piles, and says so", () => {
  const ctx = myTurn();
  const lab = ["Remove from the game", "Heal"];
  const act = (seat, uid, lane) => ({ kind: "play_card", card: 11, labels: lab, targets: [[{ kind: "discard_card", player: seat, card: uid }], [{ kind: "creature", player: 0, lane }]] });
  const p = new ActionPicker([act(0, 5, 0), act(1, 7, 0), act(1, 8, 0)], ctx);
  const o = p.options();
  assert.deepEqual(o.tokens, ["discard_card:0:5", "discard_card:1:7", "discard_card:1:8"]);
  assert.deepEqual(discardSeats(o.tokens, null, 0), [0, 1]); // mine first
  assert.deepEqual(discardSeats(o.tokens, null, 1), [1, 0]);
  assert.equal(buildPrompt(ctx, true, "hand:11", p, false).text, "Step 1 of 2: Remove from the game: choose a card from either discard pile for Corn Scepter");
  assert.ok(p.pick("discard_card:1:7"));
  assert.deepEqual(p.options().tokens, ["creature:0:0"]);
  assert.deepEqual(discardSeats(p.options().tokens, null, 0), []); // the viewer has nothing more to show: it closes
});

test("a card that takes only from your own pile shows just that pile, and the one you opened is added", () => {
  const ctx = myTurn();
  const act = { kind: "play_card", card: 11, targets: [[{ kind: "discard_card", player: 0, card: 5 }]] };
  const p = new ActionPicker([act], ctx);
  assert.equal(buildPrompt(ctx, true, "hand:11", p, false).text, "Choose a card from the discard pile for Corn Scepter");
  assert.deepEqual(discardSeats(p.options().tokens, null, 0), [0]);
  assert.deepEqual(discardSeats(p.options().tokens, 1, 0), [0, 1]);
  assert.deepEqual(discardSeats([], 1, 0), [1]); // just looking at their pile
  assert.deepEqual(discardSeats([], null, 0), []);
});

test("the server's piles show a pile that has nothing to take as well, while a card is being chosen from a pile", () => {
  const ctx = myTurn();
  const act = { kind: "play_card", card: 11, piles: [0, 1], labels: ["Remove from the game"], targets: [[{ kind: "discard_card", player: 0, card: 5 }]] };
  const p = new ActionPicker([act], ctx);
  const o = p.options();
  assert.deepEqual(o.piles, [0, 1]);
  assert.deepEqual(discardSeats(o.tokens, null, 0, o.piles), [0, 1]); // theirs is empty but allowed: shown, saying so
  assert.deepEqual(discardSeats([], null, 0, o.piles), []); // no pile is wanted at the moment: nothing opens
});

// Cherished Cobnoblin: remove 1 or 2 tokens from a Creature (a group of two slots), then pick the Creature that gets them.
test("a group followed by another slot: the Creature and the amount, then where the tokens go", () => {
  const ctx = myTurn();
  const c = (player, lane) => ({ kind: "creature", player, lane });
  const labels = ["Remove 1 token from", "Remove 2 tokens from", "Place them on"], groups = ["mode", "mode", ""];
  const act = (one, two, to) => ({ kind: "floop", lane: 0, targets: [one.map((l) => c(1, l)), two.map((l) => c(1, l)), [c(0, to)]], labels, groups });
  const all = [act([0], [], 1), act([], [0], 1), act([0], [], 2), act([], [0], 2)];
  const p = new ActionPicker(all, ctx);
  assert.deepEqual(p.options().tokens, ["creature:1:0"]);
  assert.ok(p.pick("creature:1:0"));
  assert.deepEqual(p.options().modes.map((m) => m.label), ["Remove 1 token from", "Remove 2 tokens from"]);
  assert.ok(p.pick("mode:1"));
  assert.deepEqual(p.options().tokens, ["creature:0:1", "creature:0:2"]);
  assert.ok(p.pick("creature:0:2"));
  assert.deepEqual(p.result().targets, [[], [c(1, 0)], [c(0, 2)]]);
});

test("each Building in a Lane is its own token: the Lane's own, and each extra one by its card", () => {
  assert.equal(tokenOfRef({ kind: "building", player: 0, lane: 3 }), "building:0:3", "the Lane's own Building has no card");
  assert.equal(tokenOfRef({ kind: "building", player: 0, lane: 3, card: 41 }), "building:0:3:41");
  assert.deepEqual(parseToken("building:0:3"), { kind: "building", player: 0, lane: 3 });
  assert.deepEqual(parseToken("building:0:3:41"), { kind: "building", player: 0, lane: 3, uid: 41 });
  assert.notEqual(tokenOfRef({ kind: "building", player: 0, lane: 3, card: 41 }), tokenOfRef({ kind: "building", player: 0, lane: 3, card: 42 }), "two Buildings of one name are two choices");
});

test("Lumbercaddy's Floop offers every Building in a Lane with extras, then the Lane to move it to", () => {
  const lane = (n) => ({ kind: "lane", player: 0, lane: n });
  const b = (card) => ({ kind: "building", player: 0, lane: 3, ...(card ? { card } : {}) });
  const floops = [b(), b(41), b(42)].flatMap((from) => [0, 1, 2].map((n) => ({ kind: "floop", lane: 0, source: "creature", targets: [[from], [lane(n)]], labels: ["Move", "to"] })));
  const p = new ActionPicker(floops, ctxFor());
  const first = p.options().tokens;
  assert.deepEqual([...first].sort(), ["building:0:3", "building:0:3:41", "building:0:3:42"], "all three, including the two with the same name");
  assert.ok(p.pick("building:0:3:41"));
  assert.deepEqual([...p.options().tokens].sort(), ["lane:0:0", "lane:0:1", "lane:0:2"]);
  assert.ok(p.pick("lane:0:1"));
  assert.deepEqual(p.result().targets, [[b(41)], [lane(1)]], "what is sent names the exact extra Building");
});
