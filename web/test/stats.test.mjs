import { test } from "node:test";
import assert from "node:assert/strict";
import { pct, ranked, topCards, deckRows, deckName, summarize } from "../stats/model.mjs";

const report = {
  v: 2, kept: true,
  games: { started: { total: 140, bot: 90, person: 50 }, completed: { total: 120, bot: 80, person: 40 }, abandoned: 20 },
  results: { player_wins: 75, bot_wins: { total: 45, by_bot: { random: 14, heuristic: 31 } } },
  plays: { cards: { total: 3800, by_type: { creature: 2411, spell: 900, building: 489 } }, floops: 903, fights: 1500, hero_abilities: 210 },
  combat: { damage_dealt: 21000, creatures_destroyed: 2300 },
  decks: { finn: { started: 40, won: 14 }, custom: { started: 60, won: 30 }, jake: { started: 0, won: 0 } },
  cards: { played: { "corn-dog": 87, "blue-candy": 64, "a-card": 87 } },
};

test("a percent is whole, and null with nothing to divide", () => {
  assert.equal(pct(1, 3), 33);
  assert.equal(pct(2, 3), 67);
  assert.equal(pct(0, 0), null);
});

test("counts are ranked most first, ties by name", () => {
  assert.deepEqual(ranked({ b: 1, a: 1, c: 5 }), [["c", 5], ["a", 1], ["b", 1]]);
  assert.deepEqual(ranked(undefined), []);
});

test("top cards are named from the catalogue, or by id, and limited", () => {
  const top = topCards(report.cards.played, { "corn-dog": "Corn Dog" }, 2);
  assert.deepEqual(top, [{ id: "a-card", name: "a-card", n: 87 }, { id: "corn-dog", name: "Corn Dog", n: 87 }]);
});

test("decks are by how often they were played, with a win rate", () => {
  assert.deepEqual(deckRows(report.decks).map((d) => [d.hero, d.rate]), [["custom", 50], ["finn", 35], ["jake", null]]);
});

test("the summary has the headline numbers and the splits", () => {
  const s = summarize(report);
  assert.equal(s.completion, 86);
  assert.deepEqual([s.started, s.completed, s.abandoned, s.destroyed], [140, 120, 20, 2300]);
  assert.deepEqual(s.vsBot, { player: 75, bot: 45, playerRate: 63, games: 120 });
  assert.deepEqual(s.byBot[0], ["heuristic", 31]);
  assert.equal(s.byType[0][0], "creature");
});

test("a server that has counted nothing still summarizes", () => {
  const zero = { games: { started: { total: 0, bot: 0, person: 0 }, completed: { total: 0, bot: 0, person: 0 }, abandoned: 0 },
    results: { player_wins: 0, bot_wins: { total: 0, by_bot: {} } }, plays: { cards: { total: 0, by_type: { creature: 0 } }, floops: 0, fights: 0, hero_abilities: 0 },
    combat: { damage_dealt: 0, creatures_destroyed: 0 }, decks: {}, cards: { played: {} } };
  const s = summarize(zero);
  assert.equal(s.completion, null);
  assert.equal(s.vsBot.playerRate, null);
  assert.deepEqual(s.decks, []);
});

test("a deck is named for its Hero, and custom decks say what they are", () => {
  assert.equal(deckName("lady-rainicorn"), "Lady Rainicorn");
  assert.equal(deckName("finn"), "Finn");
  assert.equal(deckName("custom"), "Player-built decks");
  assert.equal(deckRows(report.decks)[0].name, "Player-built decks");
});

import { isDay, addDays, daysBetween, todayUTC, quickRange, previousPeriod, parseState, stateQuery, resolve, apiQuery, rangeLabel, sinceNote, delta, deltaText, chartData, defaultState } from "../stats/model.mjs";

test("days are real calendar days in UTC, and add up across months and years", () => {
  assert.equal(isDay("2026-12-31"), true);
  for (const bad of ["2026-02-30", "2026-13-01", "26-12-01", "2026-1-1", "yesterday", "", null, undefined]) assert.equal(isDay(bad), false, String(bad));
  assert.equal(addDays("2026-12-31", 1), "2027-01-01");
  assert.equal(addDays("2026-03-01", -1), "2026-02-28");
  assert.equal(addDays("2024-03-01", -1), "2024-02-29");
  assert.equal(daysBetween("2026-12-01", "2026-12-08"), 7);
  assert.equal(todayUTC(new Date("2026-12-08T23:59:59-05:00")), "2026-12-09", "a New York evening is already tomorrow in UTC");
});

test("the quick choices end today and all time has no range", () => {
  assert.deepEqual(quickRange("today", "2026-12-08"), { from: "2026-12-08", to: "2026-12-08" });
  assert.deepEqual(quickRange("7d", "2026-12-08"), { from: "2026-12-02", to: "2026-12-08" });
  assert.deepEqual(quickRange("30d", "2026-12-08"), { from: "2026-11-09", to: "2026-12-08" });
  assert.equal(quickRange("all", "2026-12-08"), null);
});

test("the previous period is the days just before, as many as the range has", () => {
  assert.deepEqual(previousPeriod({ from: "2026-12-02", to: "2026-12-08" }), { from: "2026-11-25", to: "2026-12-01" });
  assert.deepEqual(previousPeriod({ from: "2026-12-08", to: "2026-12-08" }), { from: "2026-12-07", to: "2026-12-07" });
  assert.deepEqual(previousPeriod({ from: "2027-01-01", to: "2027-01-31" }), { from: "2026-12-01", to: "2026-12-31" });
});

test("what the page shows is kept in the link, with nonsense falling back", () => {
  assert.deepEqual(parseState(""), defaultState());
  const s = parseState("?from=2026-11-01&to=2026-11-30&cmp=custom&cfrom=2026-10-01&cto=2026-10-31&metric=floops");
  assert.deepEqual(s, { range: "custom", from: "2026-11-01", to: "2026-11-30", cmp: "custom", cfrom: "2026-10-01", cto: "2026-10-31", metric: "floops" });
  assert.equal(stateQuery(s), "?from=2026-11-01&to=2026-11-30&cmp=custom&cfrom=2026-10-01&cto=2026-10-31&metric=floops");
  assert.equal(stateQuery(defaultState()), "", "the default is no query");
  assert.deepEqual(parseState(stateQuery(s)), s, "what is written reads back");
  assert.equal(parseState("?r=30d&cmp=prev").cmp, "prev");
  assert.equal(parseState("?r=all&cmp=prev").cmp, "off", "all time has nothing before it to compare with");
  assert.equal(parseState("?from=2026-12-05&to=2026-12-01").range, "7d", "a backwards range is not used");
  assert.equal(parseState("?from=x&to=y&r=banana&metric=nope&cmp=custom&cfrom=bad").range, "7d");
  assert.equal(parseState("?cmp=custom&cfrom=2026-10-31&cto=2026-10-01").cmp, "off");
});

test("a state means ranges today, and the query for each", () => {
  const today = "2026-12-08";
  assert.deepEqual(resolve(parseState("?r=7d&cmp=prev"), today), { main: { from: "2026-12-02", to: "2026-12-08" }, compare: { from: "2026-11-25", to: "2026-12-01" } });
  assert.deepEqual(resolve(parseState("?r=all"), today), { main: null, compare: null });
  assert.deepEqual(resolve(parseState("?r=today&cmp=custom&cfrom=2026-12-01&cto=2026-12-01"), today).compare, { from: "2026-12-01", to: "2026-12-01" });
  assert.equal(apiQuery(null), "");
  assert.equal(apiQuery({ from: "2026-12-01", to: "2026-12-07" }, true), "?from=2026-12-01&to=2026-12-07&daily=1");
  assert.equal(apiQuery({ from: "2026-12-01", to: "2026-12-07" }), "?from=2026-12-01&to=2026-12-07");
  assert.equal(rangeLabel(null), "All time");
  assert.equal(rangeLabel({ from: "2026-12-01", to: "2026-12-01" }), "2026-12-01");
  assert.equal(rangeLabel({ from: "2026-12-01", to: "2026-12-07" }), "2026-12-01 to 2026-12-07");
});

test("a range that reaches back before days were counted says so", () => {
  const r = (from, to) => ({ from, to });
  assert.equal(sinceNote(r("2026-12-05", "2026-12-08"), "2026-12-01"), null);
  assert.match(sinceNote(r("2026-11-20", "2026-12-08"), "2026-12-01"), /only counted from 2026-12-01.*2026-11-20 to 2026-11-30 has no daily numbers/);
  assert.match(sinceNote(r("2026-11-01", "2026-11-10"), "2026-12-01"), /nothing for 2026-11-01 to 2026-11-10/);
  assert.equal(sinceNote(null, "2026-12-01"), null);
  assert.equal(sinceNote(r("2026-11-01", "2026-11-10"), ""), null);
});

test("a change is a difference, a percent, a direction and words", () => {
  assert.deepEqual(delta(12, 10), { diff: 2, prev: 10, pct: 20, dir: "up" });
  assert.deepEqual(delta(5, 10), { diff: -5, prev: 10, pct: -50, dir: "down" });
  assert.equal(delta(3, 3).dir, "same");
  assert.equal(delta(4, 0).pct, null, "there is no percent of nothing");
  assert.equal(delta(4, undefined), null);
  assert.equal(deltaText(delta(12, 10)), "+20% (was 10)");
  assert.equal(deltaText(delta(5, 10)), "-50% (was 10)");
  assert.equal(deltaText(delta(4, 0)), "new (was 0)");
  assert.equal(deltaText(delta(3, 3)), "no change (was 3)");
  assert.equal(deltaText(null), "");
  assert.equal(deltaText(delta(2000, 1000)), "+100% (was 1,000)");
});

test("the chart lines the comparison's days up with the main range's by position", () => {
  const main = [{ day: "2026-12-02", games_started: 3 }, { day: "2026-12-03", games_started: 0 }, { day: "2026-12-04" }];
  const prev = [{ day: "2026-11-25", games_started: 9 }, { day: "2026-11-26", games_started: 1 }, { day: "2026-11-27", games_started: 2 }];
  const c = chartData(main, prev, "games_started");
  assert.deepEqual(c.main.map((d) => d.n), [3, 0, 0], "a day with nothing is zero");
  assert.deepEqual(c.prev.map((d) => d.n), [9, 1, 2]);
  assert.equal(c.max, 9, "one scale for both");
  assert.equal(chartData(main, null, "games_started").prev, null);
  assert.equal(chartData([], null, "games_started").max, 1, "an empty chart still has a scale");
});
