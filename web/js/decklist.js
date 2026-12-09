// What the home screen's deck shelf offers: the starter decks, then (when signed in) the player's own.
// Pure: main.js fetches the lists and draws the shelf.
import { fromCards, landscapeRow } from "./deckmodel.js";
import { landscapeName } from "./describe.js";
import { t, cardText } from "./i18n.js";
import { problemTexts } from "./errors.js";

// The colour of a deck's box and of its Landscape diamonds, as in the design's Lobby board.
const BOX = { cornfield: "#5ea83a", blue_plains: "#3f7fc0", useless_swamp: "#6e4f98", sandy_lands: "#c98a1f", nice_lands: "#c85a8f", icy_lands: "#4aa3b8", lava_flats: "#d24a2a" };
const DIAMOND = { cornfield: "#7cc74e", blue_plains: "#5aaee8", useless_swamp: "#9b7bbf", sandy_lands: "#f0b84a", nice_lands: "#f08fbc", icy_lands: "#9bdcec", lava_flats: "#ff8a4a" };
const NEUTRAL = "#5e6b78";

export const boxColour = (landscape) => BOX[landscape] ?? NEUTRAL;
export const diamondColour = (landscape) => DIAMOND[landscape] ?? "#d6d0c4";

/** "Blue Plains", or "Cornfield + Blue Plains" for a deck of two types, from its four Landscapes. */
export function landscapeTitle(lands) {
  return [...new Set(lands.filter(Boolean))].map(landscapeName).join(t("deck.lands_sep"));
}

// The starter decks come in pairs, one set to a box: Finn and Jake, BMO and Lady, PB and LSP, Fionna and Cake.
// Gunter and Lemongrab share a box, and so do Ice King and Marceline, and Fern and Flame Princess.
// This is how they are laid out, by their Hero. Any deck not named here follows, in the order it came.
const STARTER_ORDER = ["finn", "jake", "bmo", "lady-rainicorn", "princess-bubblegum", "lumpy-space-princess", "fionna", "cake", "gunter", "lemongrab", "ice-king", "marceline", "fern", "flame-princess"];

/** The starter decks from GET /api/decks, in the order of the game's boxes. */
export function inBoxOrder(presets) {
  const rank = (d) => { const i = STARTER_ORDER.indexOf(d.hero); return i < 0 ? STARTER_ORDER.length : i; };
  return presets.map((d, i) => [d, i]).sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1]).map(([d]) => d);
}

/** "Hero: Finn", with the kind of deck in front when it is not a starter ("Custom · Hero: Jake"). */
const subtitle = (kind, hero) => [kind, hero && t("deck.hero", { name: hero.name })].filter(Boolean).join(t("detail.sep"));

/**
 * @param {{set:string,name:string,owner?:string,size:number,landscapes:string[]}[]} presets  playable starter decks from GET /api/decks
 * @param {{id:string,name:string,hero:string,cards:string[],playable:boolean,problems?:{code:string,params?:object,text?:string}[]}[]} saved  from GET /api/my/decks
 * @param {object} cards  the catalog by id
 * @returns {{starters:Box[], mine:Box[]}}  Box: {value, name, sub, lands, size, disabled, title}
 */
export function shelf(presets, saved, cards) {
  return {
    starters: presets.map((d) => ({
      value: `${d.set} ${d.name}`,
      kind: "starter", hero: d.hero ?? "", heroName: cards[d.hero]?.name ?? "", edited: 0, playedAt: 0,
      name: cardText(d.title || d.name),
      sub: subtitle("", cards[d.hero]),
      lands: d.landscapes,
      size: d.size,
      disabled: false,
      title: landscapeTitle(d.landscapes),
    })),
    // A deck still being built is on the shelf, so it can be found, but cannot be taken.
    mine: saved.map((d) => {
      // The Landscapes the deck is played with: the server says (a player may have chosen them), else the cards do.
      const lands = d.landscapes?.length === 4 ? d.landscapes : landscapeRow(fromCards(d.cards), cards);
      return {
        value: `my:${d.id}`,
        kind: "mine", hero: d.hero ?? "", heroName: cards[d.hero]?.name ?? "", edited: Date.parse(d.updated) || 0, playedAt: Date.parse(d.last_played) || 0,
        name: d.name || t("deck.untitled"),
        sub: d.playable ? subtitle(t("deck.custom"), cards[d.hero]) : t("deck.unfinished"),
        lands,
        size: d.cards.length,
        disabled: !d.playable,
        title: d.playable ? landscapeTitle(lands) : problemTexts(d.problems, cards).join(t("targets.sep")),
      };
    }),
  };
}

/** The value to select: the one remembered if it is still on the shelf and can be taken, else the first that can. */
export function pickDeck(boxes, remembered) {
  const all = [...boxes.starters, ...boxes.mine].filter((b) => !b.disabled);
  return all.find((b) => b.value === remembered)?.value ?? all[0]?.value ?? "";
}

/** The value meaning "pick a deck for me" in the Practice modal. */
export const RANDOM = "random";

/**
 * The deck the bot plays: `choice` as is when it names a starter deck or one of the player's saved decks (`mine`,
 * the ones that can be taken), else (Random, or a deck that is no longer offered) a starter picked with `rand`
 * (0 up to 1), leaving out the player's own deck when another is left. Random never picks a saved deck.
 * Returns the deck's value ("Set Name" or "my:<id>"), or undefined when there are no decks.
 */
export function botDeckFor(choice, starters, own, rand = Math.random, mine = []) {
  if (starters.some((b) => b.value === choice) || mine.some((b) => b.value === choice && !b.disabled)) return choice;
  const others = starters.filter((b) => b.value !== own);
  const pool = others.length ? others : starters;
  return pool.length ? pool[Math.min(pool.length - 1, Math.floor(rand() * pool.length))].value : undefined;
}

// ---------- the shelf's settings, search, filters and order

/** What the shelf remembers for a player: favorites (deck values), hidden starters, the chosen order, when starters were played (Unix s). */
export const emptyPrefs = () => ({ favorites: [], hide_starters: false, sort: "", played: {} });

/** Settings from storage or the server, with anything missing or odd put right. */
export function cleanPrefs(raw) {
  const p = raw && typeof raw === "object" ? raw : {};
  const played = {};
  for (const [k, v] of Object.entries(p.played && typeof p.played === "object" ? p.played : {})) if (Number.isFinite(v) && v >= 0) played[k] = v;
  return {
    favorites: [...new Set(Array.isArray(p.favorites) ? p.favorites.filter((f) => typeof f === "string" && f) : [])],
    hide_starters: p.hide_starters === true,
    sort: SORTS.includes(p.sort) ? p.sort : "",
    played,
  };
}

/** The orders the shelf offers. "game": the starters in the order of the game's boxes, then the player's own as they come. */
export const SORTS = ["game", "recent", "name", "edited"];

/** The most starter decks whose play is remembered (the oldest go first). */
export const MAX_PLAYED = 50;

// The shelf is left as it was until it is useful: the controls come with a few decks of the player's own.
export const OWN_DECKS_FOR_CONTROLS = 3;
// With this many saved decks the order that helps most is the most recently played first.
export const MANY_OWN_DECKS = 8;

export const isFavorite = (prefs, value) => prefs.favorites.includes(value);

/** The settings with the deck starred, or not. */
export function toggleFavorite(prefs, value) {
  const favorites = isFavorite(prefs, value) ? prefs.favorites.filter((f) => f !== value) : [...prefs.favorites, value];
  return { ...prefs, favorites };
}

/** The settings noting a game started with a starter deck at `nowSec` (a saved deck's time is kept by the server). */
export function notePlayed(prefs, value, nowSec) {
  if (value.startsWith("my:")) return prefs;
  const played = { ...prefs.played, [value]: nowSec };
  const keep = Object.entries(played).sort((a, b) => b[1] - a[1]).slice(0, MAX_PLAYED);
  return { ...prefs, played: Object.fromEntries(keep) };
}

/** The order in use: the one chosen, else the most recently played first for a player with many decks, else the game's. */
export const sortOf = (prefs, boxes) => prefs.sort || (boxes.mine.length > MANY_OWN_DECKS ? "recent" : "game");

/** What narrows the shelf: nothing at all by default. */
export const noView = () => ({ query: "", kind: "all", hero: "", land: "", playable: false });
export const isFiltering = (view) => !!(view.query.trim() || view.kind !== "all" || view.hero || view.land || view.playable);

const fold = (s) => s.toLocaleLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "");

/** Does the deck match the search words (all of them, in its name or Hero) and the filters? */
function matches(b, view) {
  if (view.kind !== "all" && b.kind !== view.kind) return false;
  if (view.hero && b.hero !== view.hero) return false;
  if (view.land && !b.lands.includes(view.land)) return false;
  if (view.playable && b.disabled) return false;
  const words = fold(view.query).split(/\s+/).filter(Boolean);
  const hay = fold(`${b.name} ${b.heroName}`);
  return words.every((w) => hay.includes(w));
}

/**
 * What the shelf shows: the favorites in a row of their own, then the rest, each in the chosen order.
 * Starter decks the player has hidden are left out (when they have a deck of their own to play instead; a favorite
 * starter stays); `hidden` counts them. `boxes` is shelf()'s answer; nothing here changes which deck is selected.
 * @returns {{favorites:Box[], rest:Box[], hidden:number}}
 */
export function arrange(boxes, prefs, view = noView()) {
  const all = [...boxes.starters, ...boxes.mine];
  const order = new Map(all.map((b, i) => [b.value, i]));
  const playedAt = (b) => (b.kind === "mine" ? b.playedAt : (prefs.played[b.value] ?? 0) * 1000);
  const byGame = (a, b) => order.get(a.value) - order.get(b.value);
  const sorters = {
    game: byGame,
    name: (a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base", numeric: true }) || byGame(a, b),
    recent: (a, b) => playedAt(b) - playedAt(a) || byGame(a, b),
    edited: (a, b) => b.edited - a.edited || byGame(a, b), // starters were never edited: after the player's own, in the game's order
  };
  const sorter = sorters[sortOf(prefs, boxes)];
  const shown = all.filter((b) => matches(b, view)).sort(sorter);
  const own = boxes.mine.some((b) => !b.disabled);
  const hideStarters = prefs.hide_starters && own;
  const fav = new Set(prefs.favorites);
  const favorites = shown.filter((b) => fav.has(b.value));
  const rest = shown.filter((b) => !fav.has(b.value) && !(hideStarters && b.kind === "starter"));
  const hidden = hideStarters ? shown.filter((b) => b.kind === "starter" && !fav.has(b.value)).length : 0;
  return { favorites, rest, hidden };
}

/** Whether the shelf has its search, filters and order: once the player has decks of their own, or has set something up. */
export const showControls = (boxes, prefs, view) =>
  boxes.mine.length >= OWN_DECKS_FOR_CONTROLS || prefs.favorites.length > 0 || prefs.hide_starters || isFiltering(view) || !!prefs.sort;

/** The Heroes and Landscapes the decks on the shelf have, for the filters: [{value, name}] and [value]. */
export function filterChoices(boxes) {
  const all = [...boxes.starters, ...boxes.mine];
  const heroes = new Map();
  for (const b of all) if (b.hero && b.heroName) heroes.set(b.hero, b.heroName);
  const lands = [...new Set(all.flatMap((b) => b.lands))];
  return {
    heroes: [...heroes].map(([value, name]) => ({ value, name })).sort((a, b) => a.name.localeCompare(b.name)),
    lands,
  };
}
