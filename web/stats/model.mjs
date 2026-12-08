// What the /stats page shows, worked out from GET /api/stats (shape: server/docs/protocol.md, "Statistics"). Pure, so
// it is tested without a page (test/stats.test.mjs).

/** a / b as a whole percent, or null when there is nothing to divide by. */
export const pct = (a, b) => (b > 0 ? Math.round((a / b) * 100) : null);

/** Entries of a count map as [key, n], most first, ties by key. */
export const ranked = (map = {}) => Object.entries(map).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));

/** The cards played, most first, named from the catalogue (`names`: id -> name) or by id when it is not there. */
export function topCards(played, names = {}, limit = Infinity) {
  return ranked(played).slice(0, limit).map(([id, n]) => ({ id, name: names[id] ?? id, n }));
}

/** A deck bucket as a name: the starter deck's Hero ("lady-rainicorn" is "Lady Rainicorn"), or every deck players built. */
export const deckName = (hero) => (hero === "custom" ? "Player-built decks" : hero.split("-").map((w) => w[0].toUpperCase() + w.slice(1)).join(" "));

/** The decks by how often they were played, each with its win rate. */
export function deckRows(decks = {}) {
  return Object.entries(decks)
    .map(([hero, d]) => ({ hero, name: deckName(hero), started: d.started, won: d.won, rate: pct(d.won, d.started) }))
    .sort((a, b) => b.started - a.started || a.hero.localeCompare(b.hero));
}

/** The headline numbers and the splits, ready to draw. Works for a server that has counted nothing. */
export function summarize(r) {
  const started = r.games.started.total, completed = r.games.completed.total;
  const vsBot = r.results.player_wins + r.results.bot_wins.total;
  return {
    started, completed, abandoned: r.games.abandoned,
    completion: pct(completed, started),
    cardsPlayed: r.plays.cards.total, damage: r.combat.damage_dealt, destroyed: r.combat.creatures_destroyed,
    kinds: { started: r.games.started, completed: r.games.completed },
    vsBot: { player: r.results.player_wins, bot: r.results.bot_wins.total, playerRate: pct(r.results.player_wins, vsBot), games: vsBot },
    byBot: ranked(r.results.bot_wins.by_bot),
    byType: ranked(r.plays.cards.by_type),
    actions: [["floops", r.plays.floops], ["fights", r.plays.fights], ["hero_abilities", r.plays.hero_abilities]],
    decks: deckRows(r.decks),
  };
}

// ---- dates (UTC), ranges and the page's state

const DAY_MS = 86_400_000;
const at = (day) => Date.parse(`${day}T00:00:00Z`);

/** Is this a real calendar day written YYYY-MM-DD? */
export const isDay = (s) => typeof s === "string" && /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(at(s)) && new Date(at(s)).toISOString().slice(0, 10) === s;
export const addDays = (day, n) => new Date(at(day) + n * DAY_MS).toISOString().slice(0, 10);
export const daysBetween = (from, to) => Math.round((at(to) - at(from)) / DAY_MS);
/** Today in UTC, which is how the server counts days. */
export const todayUTC = (now = new Date()) => now.toISOString().slice(0, 10);

/** The quick choices, in order. */
export const QUICK = [["today", "Today"], ["7d", "Last 7 days"], ["30d", "Last 30 days"], ["all", "All time"]];

/** A quick choice as a range ending today, or null for all time. */
export function quickRange(name, today) {
  switch (name) {
    case "today": return { from: today, to: today };
    case "7d": return { from: addDays(today, -6), to: today };
    case "30d": return { from: addDays(today, -29), to: today };
    default: return null;
  }
}

/** The days just before a range, as many as it has, so the two can be compared fairly. */
export function previousPeriod({ from, to }) {
  const n = daysBetween(from, to) + 1;
  return { from: addDays(from, -n), to: addDays(from, -1) };
}

const validRange = (from, to) => isDay(from) && isDay(to) && from <= to && daysBetween(from, to) < 3660;

/** The metrics the trend can draw, as the server names them in each day. */
export const METRICS = [["games_started", "Games started"], ["games_completed", "Games completed"], ["cards_played", "Cards played"], ["floops", "Floops"], ["fights", "Fights"], ["damage_dealt", "Damage dealt"]];

/** What the page is showing: a range (a quick choice or custom dates), optionally a second range to compare with, and the trend's metric. */
export const defaultState = () => ({ range: "7d", from: "", to: "", cmp: "off", cfrom: "", cto: "", metric: METRICS[0][0] });

/** The page's state from a query string (so a link shows what was being looked at); anything that does not make sense falls back. */
export function parseState(search) {
  const q = new URLSearchParams(search), s = defaultState();
  const r = q.get("r");
  if (QUICK.some(([k]) => k === r)) s.range = r;
  else if (validRange(q.get("from"), q.get("to"))) Object.assign(s, { range: "custom", from: q.get("from"), to: q.get("to") });
  if (s.range !== "all") {
    if (q.get("cmp") === "prev") s.cmp = "prev";
    else if (q.get("cmp") === "custom" && validRange(q.get("cfrom"), q.get("cto"))) Object.assign(s, { cmp: "custom", cfrom: q.get("cfrom"), cto: q.get("cto") });
  }
  if (METRICS.some(([k]) => k === q.get("metric"))) s.metric = q.get("metric");
  return s;
}

/** The state as a query string, leaving out what is the default. */
export function stateQuery(s) {
  const q = new URLSearchParams();
  if (s.range === "custom") { q.set("from", s.from); q.set("to", s.to); } else if (s.range !== "7d") q.set("r", s.range);
  if (s.cmp === "prev") q.set("cmp", "prev");
  if (s.cmp === "custom") { q.set("cmp", "custom"); q.set("cfrom", s.cfrom); q.set("cto", s.cto); }
  if (s.metric !== METRICS[0][0]) q.set("metric", s.metric);
  const text = q.toString();
  return text ? `?${text}` : "";
}

/** The ranges the state means today: `main` (null is all time) and `compare` (null for none; none for all time, which has nothing before it). */
export function resolve(s, today) {
  const main = s.range === "custom" ? { from: s.from, to: s.to } : quickRange(s.range, today);
  let compare = null;
  if (main && s.cmp === "prev") compare = previousPeriod(main);
  if (main && s.cmp === "custom") compare = { from: s.cfrom, to: s.cto };
  return { main, compare };
}

/** The query for GET /api/stats: a range or none, with or without the per-day trend. */
export const apiQuery = (range, daily = false) => (range ? `?from=${range.from}&to=${range.to}${daily ? "&daily=1" : ""}` : "");

/** A range in words. */
export const rangeLabel = (r) => (!r ? "All time" : r.from === r.to ? r.from : `${r.from} to ${r.to}`);

/** A warning when a range reaches back before the days were counted, or null. */
export function sinceNote(range, since) {
  if (!range || !since) return null;
  if (range.to < since) return `Days were only counted from ${since}, so there is nothing for ${rangeLabel(range)}. Earlier games are only in "All time".`;
  if (range.from < since) return `Days were only counted from ${since}: ${rangeLabel({ from: range.from, to: addDays(since, -1) })} has no daily numbers. Earlier games are only in "All time".`;
  return null;
}

// ---- comparing

/** How a figure changed from `prev` to `cur`: the difference, the percent (null when there was nothing before), and which way. null without a previous. */
export function delta(cur, prev) {
  if (prev === undefined || prev === null) return null;
  const diff = cur - prev;
  return { diff, prev, pct: prev === 0 ? null : Math.round((diff / prev) * 100), dir: diff > 0 ? "up" : diff < 0 ? "down" : "same" };
}

/** A change in words for a small label next to a figure. */
export function deltaText(d) {
  if (!d) return "";
  if (d.dir === "same") return `no change (was ${d.prev.toLocaleString()})`;
  if (d.pct === null) return `new (was 0)`;
  return `${d.pct > 0 ? "+" : ""}${d.pct}% (was ${d.prev.toLocaleString()})`;
}

/** One metric of each day, in order. */
export const seriesOf = (days = [], metric) => days.map((d) => d[metric] ?? 0);

/** The chart's data: the days of the main range, with the comparison's days lined up by position (the first day against the first day). */
export function chartData(days = [], compareDays, metric) {
  const main = days.map((d) => ({ day: d.day, n: d[metric] ?? 0 }));
  const prev = compareDays ? compareDays.map((d) => ({ day: d.day, n: d[metric] ?? 0 })) : null;
  const max = Math.max(1, ...main.map((d) => d.n), ...(prev ?? []).map((d) => d.n));
  return { main, prev, max };
}
