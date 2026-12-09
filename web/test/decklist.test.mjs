import { test } from "node:test";
import assert from "node:assert/strict";
import { shelf, pickDeck, inBoxOrder, landscapeTitle, boxColour, diamondColour, emptyPrefs, cleanPrefs, toggleFavorite, notePlayed, arrange, noView, isFiltering, showControls, sortOf, filterChoices, MAX_PLAYED } from "../js/decklist.js";

const cards = {
  pup: { id: "pup", name: "Corn Pup", landscape: "cornfield" },
  ice: { id: "ice", name: "Icicle", landscape: "icy_lands" },
  finn: { id: "finn", name: "Finn", type: "hero" },
  jake: { id: "jake", name: "Jake", type: "hero" },
};
const blue = ["blue_plains", "blue_plains", "blue_plains", "blue_plains"];
const presets = [
  { set: "Finn Vs Jake", name: "Finn's Deck", owner: "Finn", hero: "finn", size: 40, landscapes: blue },
  { set: "Finn Vs Jake", name: "Jake's Deck", owner: "Jake", hero: "jake", size: 40, landscapes: ["cornfield", "cornfield", "cornfield", "cornfield"] },
];
const saved = [
  { id: "a1", name: "Ponies", hero: "finn", cards: ["pup", "pup", "ice"], playable: true, problems: [] },
  { id: "b2", name: "", hero: "", cards: ["pup"], playable: false, problems: [{ code: "choose_hero", text: "choose a Hero" }, { code: "deck_too_small", params: { n: 1, min: 40 }, text: "1 cards: a deck needs at least 40" }] },
];

test("starters are asked for by words, titled with the deck's own name and led by their Hero", () => {
  const [finn] = shelf(presets, [], cards).starters;
  assert.deepEqual(finn, { value: "Finn Vs Jake Finn's Deck", kind: "starter", hero: "finn", heroName: "Finn", edited: 0, playedAt: 0, name: "Finn's Deck", sub: "Hero: Finn", lands: blue, size: 40, disabled: false, title: "Blue Plains" });
});

test("a saved deck is asked for as my:<id>, with its Landscapes worked out from its cards", () => {
  const [ponies] = shelf(presets, saved, cards).mine;
  assert.equal(ponies.value, "my:a1");
  assert.deepEqual(ponies.lands, ["cornfield", "cornfield", "icy_lands", "icy_lands"]);
  assert.deepEqual([ponies.name, ponies.sub, ponies.size, ponies.disabled, ponies.title], ["Ponies", "Custom · Hero: Finn", 3, false, "Cornfield + Icy Lands"]);
});

test("an unfinished deck is on the shelf but cannot be taken, and says why", () => {
  const wip = shelf(presets, saved, cards).mine[1];
  assert.deepEqual([wip.name, wip.sub, wip.disabled], ["Untitled deck", "Unfinished", true]);
  assert.equal(wip.title, "Choose a Hero.; 1 card: a deck needs at least 40.");
});

test("a starter deck says only who leads it, and has no subtitle without a Hero", () => {
  assert.equal(shelf(presets, [], cards).starters[1].sub, "Hero: Jake");
  assert.equal(shelf([{ ...presets[0], hero: "" }], [], cards).starters[0].sub, "");
});

test("a guest has only the starters", () => {
  assert.deepEqual(shelf(presets, [], cards).mine, []);
});

test("titles name each Landscape once", () => {
  assert.equal(landscapeTitle(blue), "Blue Plains");
  assert.equal(landscapeTitle(["cornfield", "cornfield", "icy_lands", "icy_lands"]), "Cornfield + Icy Lands");
  assert.equal(landscapeTitle([]), "");
});

test("the remembered deck is kept while it can be taken, otherwise the first that can", () => {
  const boxes = shelf(presets, saved, cards);
  assert.equal(pickDeck(boxes, "my:a1"), "my:a1");
  assert.equal(pickDeck(boxes, "my:b2"), "Finn Vs Jake Finn's Deck"); // unfinished
  assert.equal(pickDeck(boxes, "my:gone"), "Finn Vs Jake Finn's Deck"); // deleted, or signed out
  assert.equal(pickDeck(boxes, null), "Finn Vs Jake Finn's Deck");
  assert.equal(pickDeck(shelf([], [], cards), "x"), "");
});

test("every Landscape has a colour, and an unknown one still gets one", () => {
  for (const l of ["cornfield", "blue_plains", "useless_swamp", "sandy_lands", "nice_lands", "icy_lands"]) {
    assert.match(boxColour(l), /^#[0-9a-f]{6}$/);
    assert.match(diamondColour(l), /^#[0-9a-f]{6}$/);
  }
  assert.match(boxColour("nope"), /^#[0-9a-f]{6}$/);
  assert.match(diamondColour(undefined), /^#[0-9a-f]{6}$/);
});

test("the starter decks are laid out as the game pairs them", () => {
  const heroes = ["gunter", "cake", "bmo", "finn", "fionna", "lumpy-space-princess", "jake", "lady-rainicorn", "princess-bubblegum"];
  assert.deepEqual(inBoxOrder(heroes.map((hero) => ({ hero }))).map((d) => d.hero),
    ["finn", "jake", "bmo", "lady-rainicorn", "princess-bubblegum", "lumpy-space-princess", "fionna", "cake", "gunter"]);
});

test("a saved deck is shown with the Landscapes the server says it is played with, chosen or not", () => {
  const chosen = [{ id: "c", name: "Chosen", hero: "finn", cards: ["pup", "pup"], playable: true, landscapes: ["icy_lands", "icy_lands", "blue_plains", "blue_plains"], landscapes_chosen: true }];
  const [box] = shelf(presets, chosen, cards).mine;
  assert.deepEqual(box.lands, ["icy_lands", "icy_lands", "blue_plains", "blue_plains"]);
  assert.equal(box.title, "Icy Lands + Blue Plains");
});

test("a deck the order does not name follows the rest, in the order it came, and nothing is lost", () => {
  const list = [{ hero: "new-b" }, { hero: "cake" }, { hero: "new-a" }, { hero: "finn" }];
  assert.deepEqual(inBoxOrder(list).map((d) => d.hero), ["finn", "cake", "new-b", "new-a"]);
  assert.deepEqual(inBoxOrder([]), []);
  assert.equal(list[0].hero, "new-b"); // the list it was given is left alone
});

import { botDeckFor, RANDOM } from "../js/decklist.js";

test("a named bot deck is used as is, even the player's own", () => {
  const starters = [{ value: "A Finn" }, { value: "A Jake" }];
  assert.equal(botDeckFor("A Jake", starters, "A Jake"), "A Jake");
});

test("Random never picks the player's own deck while another is left", () => {
  const starters = [{ value: "A Finn" }, { value: "A Jake" }, { value: "B BMO" }];
  for (const r of [0, 0.3, 0.5, 0.99]) assert.notEqual(botDeckFor(RANDOM, starters, "A Jake", () => r), "A Jake");
  assert.equal(botDeckFor(RANDOM, starters, "A Jake", () => 0), "A Finn");
  assert.equal(botDeckFor(RANDOM, starters, "A Jake", () => 0.99), "B BMO");
});

test("a saved deck can be named, but Random never picks one", () => {
  const starters = [{ value: "A Finn" }, { value: "A Jake" }];
  const mine = [{ value: "my:1" }, { value: "my:2", disabled: true }];
  assert.equal(botDeckFor("my:1", starters, "A Finn", () => 0, mine), "my:1");
  assert.equal(botDeckFor("my:2", starters, "A Finn", () => 0, mine), "A Jake"); // unfinished: not offered
  for (const r of [0, 0.5, 0.99]) assert.ok(starters.some((b) => b.value === botDeckFor(RANDOM, starters, "my:1", () => r, mine)));
});

test("Random with one deck, an own deck that is not a starter, or no decks", () => {
  assert.equal(botDeckFor(RANDOM, [{ value: "A Finn" }], "A Finn"), "A Finn");
  assert.equal(botDeckFor(RANDOM, [{ value: "A Finn" }, { value: "A Jake" }], "my:7", () => 0.6), "A Jake");
  assert.equal(botDeckFor(RANDOM, [], ""), undefined);
  assert.equal(botDeckFor("gone", [{ value: "A Finn" }], "", () => 0), "A Finn");
});

test("a deck's title in the language shown is its name on the shelf; the English name stays its identity", () => {
  const [finn] = shelf([{ ...presets[0], title: "Le deck de Finn", owner_title: "Finn" }], [], cards).starters;
  assert.equal(finn.name, "Le deck de Finn");
  assert.equal(finn.value, "Finn Vs Jake Finn's Deck");
});

// ---- the shelf's search, filters, favorites and order (#124)

const own = (id, name, hero, extra = {}) => ({ id, name, hero, cards: ["pup"], playable: true, problems: [], updated: "2026-01-01T00:00:00Z", last_played: null, ...extra });
const many = [
  own("a", "Ponies", "finn", { updated: "2026-03-01T00:00:00Z", last_played: "2026-04-01T00:00:00Z" }),
  own("b", "burn it down", "jake", { updated: "2026-05-01T00:00:00Z" }),
  own("c", "Éclair", "finn", { updated: "2026-02-01T00:00:00Z", last_played: "2026-06-01T00:00:00Z" }),
];
const boxes = () => shelf(presets, many, cards);
const names = (list) => list.map((b) => b.name);

test("with no settings the shelf is as it was: starters in the game's order, then the player's own", () => {
  const { favorites, rest, hidden } = arrange(boxes(), emptyPrefs());
  assert.deepEqual(favorites, []);
  assert.deepEqual(names(rest), ["Finn's Deck", "Jake's Deck", "Ponies", "burn it down", "Éclair"]);
  assert.equal(hidden, 0);
});

test("favorites are a row of their own ahead of the rest, starters included, and leave the rest", () => {
  const prefs = toggleFavorite(toggleFavorite(emptyPrefs(), "my:c"), "Finn Vs Jake Jake's Deck");
  const { favorites, rest } = arrange(boxes(), prefs);
  assert.deepEqual(names(favorites), ["Jake's Deck", "Éclair"]); // in the chosen order
  assert.deepEqual(names(rest), ["Finn's Deck", "Ponies", "burn it down"]);
  assert.deepEqual(toggleFavorite(prefs, "my:c").favorites, ["Finn Vs Jake Jake's Deck"], "starring again takes the star off");
});

test("sorting: by name (ignoring case and accents), recently played, recently edited", () => {
  const sort = (s) => names(arrange(boxes(), { ...emptyPrefs(), sort: s }).rest);
  assert.deepEqual(sort("name"), ["burn it down", "Éclair", "Finn's Deck", "Jake's Deck", "Ponies"]);
  assert.deepEqual(sort("recent"), ["Éclair", "Ponies", "Finn's Deck", "Jake's Deck", "burn it down"]); // never played ones keep the game's order
  assert.deepEqual(sort("edited"), ["burn it down", "Ponies", "Éclair", "Finn's Deck", "Jake's Deck"]); // starters were never edited
});

test("a starter deck's play is remembered in the settings, and counts for Recently played", () => {
  const prefs = { ...notePlayed(emptyPrefs(), "Finn Vs Jake Jake's Deck", 1_800_000_000), sort: "recent" };
  assert.deepEqual(names(arrange(boxes(), prefs).rest).slice(0, 3), ["Jake's Deck", "Éclair", "Ponies"]);
  assert.equal(notePlayed(emptyPrefs(), "my:a", 5).played["my:a"], undefined, "a saved deck's time is the server's");
  let p = emptyPrefs();
  for (let i = 0; i < MAX_PLAYED + 5; i++) p = notePlayed(p, `set deck ${i}`, i + 1);
  assert.equal(Object.keys(p.played).length, MAX_PLAYED);
  assert.ok(p.played[`set deck ${MAX_PLAYED + 4}`] && !p.played["set deck 0"], "the oldest go first");
});

test("the default order is the most recently played first once there are many saved decks", () => {
  assert.equal(sortOf(emptyPrefs(), boxes()), "game");
  const lots = shelf(presets, Array.from({ length: 9 }, (_, i) => own(`d${i}`, `Deck ${i}`, "finn")), cards);
  assert.equal(sortOf(emptyPrefs(), lots), "recent");
  assert.equal(sortOf({ ...emptyPrefs(), sort: "name" }, lots), "name", "a chosen order wins");
});

test("search matches every word, in the deck's name or its Hero, ignoring case and accents", () => {
  const find = (query) => names(arrange(boxes(), emptyPrefs(), { ...noView(), query }).rest);
  assert.deepEqual(find("ECLAIR"), ["Éclair"]);
  assert.deepEqual(find("jake"), ["Jake's Deck", "burn it down"]); // its Hero is Jake
  assert.deepEqual(find("finn pon"), ["Ponies"]);
  assert.deepEqual(find("zzz"), []);
  assert.deepEqual(find("  "), names(arrange(boxes(), emptyPrefs()).rest), "blank words match everything");
});

test("filters: kind, Hero, Landscape, playable only; they add up", () => {
  const set = (view) => names(arrange(shelf(presets, [...many, own("w", "Wip", "finn", { playable: false })], cards), emptyPrefs(), { ...noView(), ...view }).rest);
  assert.deepEqual(set({ kind: "starter" }), ["Finn's Deck", "Jake's Deck"]);
  assert.deepEqual(set({ kind: "mine", playable: true }), ["Ponies", "burn it down", "Éclair"]);
  assert.deepEqual(set({ kind: "mine" }).length, 4);
  assert.deepEqual(set({ hero: "jake" }), ["Jake's Deck", "burn it down"]);
  assert.deepEqual(set({ land: "blue_plains" }), ["Finn's Deck"]);
  assert.deepEqual(set({ hero: "finn", kind: "mine", query: "ponies" }), ["Ponies"]);
  assert.equal(isFiltering(noView()), false);
  assert.equal(isFiltering({ ...noView(), land: "x" }), true);
});

test("the Heroes and Landscapes on offer are those on the shelf", () => {
  const c = filterChoices(boxes());
  assert.deepEqual(c.heroes, [{ value: "finn", name: "Finn" }, { value: "jake", name: "Jake" }]);
  assert.deepEqual(c.lands.sort(), ["blue_plains", "cornfield"]);
});

test("starter decks can be hidden once the player has a deck of their own to play, and favorites stay", () => {
  const prefs = { ...emptyPrefs(), hide_starters: true, favorites: ["Finn Vs Jake Jake's Deck"] };
  const r = arrange(boxes(), prefs);
  assert.deepEqual(names(r.favorites), ["Jake's Deck"]);
  assert.deepEqual(names(r.rest), ["Ponies", "burn it down", "Éclair"]);
  assert.equal(r.hidden, 1);
  // a player with nothing of their own to play keeps the starters whatever is set
  const none = arrange(shelf(presets, [], cards), { ...emptyPrefs(), hide_starters: true });
  assert.equal(none.rest.length, 2);
  assert.equal(none.hidden, 0);
});

test("filtering and ordering never change which deck is selected", () => {
  const b = boxes();
  const before = pickDeck(b, "my:a");
  arrange(b, emptyPrefs(), { ...noView(), query: "zzz" });
  assert.equal(pickDeck(b, "my:a"), before);
  assert.equal(before, "my:a");
});

test("the controls wait until they are useful", () => {
  assert.equal(showControls(shelf(presets, [], cards), emptyPrefs(), noView()), false);
  assert.equal(showControls(shelf(presets, many.slice(0, 2), cards), emptyPrefs(), noView()), false);
  assert.equal(showControls(boxes(), emptyPrefs(), noView()), true);
  assert.equal(showControls(shelf(presets, [], cards), toggleFavorite(emptyPrefs(), "x"), noView()), true, "so the stars can be seen to be kept");
});

test("settings from storage or the server are put right", () => {
  assert.deepEqual(cleanPrefs(null), emptyPrefs());
  assert.deepEqual(cleanPrefs({ favorites: ["a", "a", "", 3], hide_starters: "yes", sort: "popular", played: { x: 5, y: -1, z: "no" } }), { favorites: ["a"], hide_starters: false, sort: "", played: { x: 5 } });
  assert.equal(cleanPrefs({ sort: "name" }).sort, "name");
});
