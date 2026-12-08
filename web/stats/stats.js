// The /stats page: the shared totals from GET /api/stats as tiles and bars, for a chosen range of days, with a trend and a
// comparison with another range. It is not linked from the game, and it is for the person who runs the server, so it is in
// English only and has no dependencies. Days are UTC, as the server counts them.
import { h } from "../js/dom.js";
import {
  summarize, topCards, pct, QUICK, METRICS, parseState, stateQuery, resolve, apiQuery, rangeLabel, sinceNote, delta, deltaText,
  chartData, todayUTC, previousPeriod,
} from "./model.mjs";

const REFRESH_MS = 30_000;
const TOP = 15;
const root = document.getElementById("root"), meta = document.getElementById("meta"), controls = document.getElementById("controls");
let names = {}, showAll = false, last = null;
let state = parseState(location.search); // what is being looked at, kept in the link

const n = (v) => (v ?? 0).toLocaleString();
const words = (key) => key.replace(/_/g, " ");
const NS = "http://www.w3.org/2000/svg";

/** A change next to a figure: a small coloured note, or nothing when there is no comparison. */
const note = (cur, prev) => {
  const d = delta(cur, prev);
  return d ? h("small", { class: `delta ${d.dir}` }, deltaText(d)) : null;
};

/** A row of label, bar (width is part of `max`) and number, with the change from the comparison under the number. */
function bar(label, value, max, { cls = "", text = "", prev } = {}) {
  return h("div", { class: "row" },
    h("span", { class: "label", title: label }, label),
    h("div", { class: "track", role: "img", "aria-label": `${label}: ${n(value)}` }, h("div", { class: `fill ${cls}`, style: `width:${max > 0 ? (value / max) * 100 : 0}%` })),
    h("span", { class: "num" }, text || n(value), note(value, prev)));
}
const stat = (value, label, cur, prev) => h("div", { class: "well stat" }, h("b", {}, value), h("span", {}, label), note(cur, prev));
const empty = (text) => h("p", { class: "empty" }, text);

/** Two counts (bot and person) as one stacked bar. */
function stacked(title, split) {
  const total = split.bot + split.person;
  return h("div", {},
    h("div", { class: "row" }, h("span", { class: "label" }, title),
      h("div", { class: "track", role: "img", "aria-label": `${title}: ${n(split.bot)} against the bot, ${n(split.person)} against a person` },
        h("div", { class: "fill", style: `width:${total ? (split.bot / total) * 100 : 0}%` }), h("div", { class: "fill b", style: `width:${total ? (split.person / total) * 100 : 0}%` })),
      h("span", { class: "num" }, n(split.total))));
}

// ---- the trend

const el = (tag, attrs = {}, ...kids) => {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids.filter(Boolean));
  return e;
};

/** One bar per day of the range; the comparison's days are outlined behind them, lined up by position. */
function trend(data, metric) {
  const { main, prev, max } = chartData(data.days, data.cmp?.days, metric);
  const label = METRICS.find(([k]) => k === metric)[1];
  if (!main.length) return empty("No days to draw. Pick a range (not All time) to see it day by day.");
  const W = 640, H = 170, pad = 4, slot = (W - pad * 2) / main.length, bw = Math.max(1, Math.min(34, slot * 0.7));
  const y = (v) => H - 4 - (v / max) * (H - 24);
  const bars = main.map((d, i) => {
    const x = pad + i * slot + (slot - bw) / 2;
    return el("g", {},
      prev ? el("rect", { x, y: y(prev[i]?.n ?? 0), width: bw, height: H - 4 - y(prev[i]?.n ?? 0), class: "cbar" }, el("title", {}, `${prev[i]?.day ?? ""}: ${n(prev[i]?.n ?? 0)}`)) : null,
      el("rect", { x: x + (prev ? bw * 0.18 : 0), y: y(d.n), width: prev ? bw * 0.64 : bw, height: Math.max(0, H - 4 - y(d.n)), class: "mbar" }, el("title", {}, `${d.day}: ${n(d.n)}`)));
  });
  const svg = el("svg", { viewBox: `0 0 ${W} ${H}`, class: "chart", role: "img", "aria-label": `${label} by day, ${main[0].day} to ${main.at(-1).day}, up to ${n(max)}` }, ...bars,
    el("text", { x: pad, y: 12, class: "axis" }, n(max)));
  return h("div", {}, svg,
    h("div", { class: "axisrow" }, h("span", {}, main[0].day), h("span", {}, `${label}, per day (UTC)`), h("span", {}, main.at(-1).day)),
    prev ? h("div", { class: "split" }, h("span", {}, h("i"), rangeLabel(data.range)), h("span", {}, h("i", { class: "c" }), `${rangeLabel(data.cmpRange)} (compared by position)`)) : null);
}

/** Draw one answer: the figures for the range, the trend, and the change from the comparison where there is one. */
function draw(data) {
  const { report, cmp } = data;
  const s = summarize(report), c = cmp ? summarize(cmp.report) : null;
  const section = (title, ...kids) => h("section", { class: "parch" }, h("h2", {}, title), ...kids);
  const maxOf = (rows) => Math.max(0, ...rows.map((r) => r[1] ?? r.n ?? 0));
  const prevOf = (rows, key) => (c ? (rows.find((r) => r[0] === key)?.[1] ?? 0) : undefined);

  const cards = topCards(report.cards.played, names, showAll ? Infinity : TOP);
  const cardMax = cards[0]?.n ?? 0;
  const typeMax = maxOf(s.byType), actMax = maxOf(s.actions), botMax = maxOf(s.byBot);
  const everyCard = Object.keys(report.cards.played).length;
  const comparing = c ? `Changes are against ${rangeLabel(data.cmpRange)}.` : "";

  root.replaceChildren(...[
    c ? h("p", { class: "comparing" }, `Showing ${rangeLabel(data.range)}. ${comparing}`) : null,
    h("div", { class: "tiles" },
      stat(n(s.started), "games started", s.started, c?.started), stat(n(s.completed), "games completed", s.completed, c?.completed), stat(n(s.abandoned), "abandoned", s.abandoned, c?.abandoned),
      stat(s.completion == null ? "–" : `${s.completion}%`, "reach a winner", 0, undefined), stat(n(s.cardsPlayed), "cards played", s.cardsPlayed, c?.cardsPlayed),
      stat(n(s.damage), "damage dealt", s.damage, c?.damage), stat(n(s.destroyed), "Creatures destroyed", s.destroyed, c?.destroyed)),
    section("Over time",
      h("div", { class: "row metric" }, h("label", { for: "metric" }, "Show"), h("select", { id: "metric", onchange: (e) => setState({ metric: e.target.value }) }, METRICS.map(([k, l]) => h("option", { value: k, selected: state.metric === k }, l)))),
      trend(data, state.metric)),
    h("div", { class: "grid" },
      section("Games",
        stacked("Started", s.kinds.started), stacked("Completed", s.kinds.completed),
        h("div", { class: "split" }, h("span", {}, h("i"), "against the bot"), h("span", {}, h("i", { class: "b" }), "against a person"))),
      section("Against the bot",
        s.vsBot.games === 0 ? empty("No finished games against the bot in this range.") : [
          bar("Player wins", s.vsBot.player, s.vsBot.games, { cls: "good", text: `${n(s.vsBot.player)} (${s.vsBot.playerRate}%)`, prev: c?.vsBot.player }),
          bar("Bot wins", s.vsBot.bot, s.vsBot.games, { cls: "b", text: `${n(s.vsBot.bot)} (${100 - s.vsBot.playerRate}%)`, prev: c?.vsBot.bot }),
          ...s.byBot.map(([bot, v]) => bar(`  won by ${bot}`, v, botMax, { prev: prevOf(c?.byBot ?? [], bot) }))])),
    h("div", { class: "grid" },
      section("Cards played by type", s.byType.some((r) => r[1]) ? s.byType.map(([k, v]) => bar(k, v, typeMax, { text: `${n(v)} (${pct(v, s.cardsPlayed) ?? 0}%)`, prev: prevOf(c?.byType ?? [], k) })) : empty("Nothing played in this range.")),
      section("Actions", s.actions.map(([k, v]) => bar(words(k), v, actMax, { prev: prevOf(c?.actions ?? [], k) })))),
    section("How often each deck wins",
      h("p", { class: "hint" }, "Every game a deck was played in. The green part of each bar is the share it won; the numbers are games won / games played (win rate)" + (c ? ", and the change is in games played" : "") + ". Starter decks are named for their Hero."),
      s.decks.length === 0 ? empty("No decks played in this range.") : s.decks.map((d) =>
        bar(d.name, d.won, d.started, { cls: "good", text: `${n(d.won)} / ${n(d.started)}${d.rate == null ? "" : ` (${d.rate}%)`}`, prev: c ? (c.decks.find((x) => x.hero === d.hero)?.started ?? 0) : undefined }))),
    section(showAll ? "All cards played" : `Most played cards (top ${TOP})`,
      h("p", { class: "hint" }, "How many times each card was played, across all games in the range."),
      cards.length === 0 ? empty("No cards played in this range.") : cards.map((x) => bar(x.name, x.n, cardMax, { prev: c ? (cmp.report.cards.played[x.id] ?? 0) : undefined })),
      everyCard > TOP && h("button", { type: "button", class: "btn-steel small", onclick: () => { showAll = !showAll; draw(last); } }, showAll ? `Show the top ${TOP}` : `Show all ${everyCard}`))].filter(Boolean)); // a null would be written out as the word "null"
}

// ---- the controls: which days to look at, and what to compare with

function setState(patch) {
  state = { ...state, ...patch };
  if (state.range === "all") state.cmp = "off"; // all time has nothing before it
  history.replaceState(null, "", location.pathname + stateQuery(state));
  drawControls();
  return load();
}

/** Two date inputs and the button that applies them. `onApply(from, to)` is called with what was typed, checked. */
function dates(idPrefix, from, to, label, onApply) {
  const f = h("input", { type: "date", id: `${idPrefix}-from`, value: from, "aria-label": `${label}: from`, max: todayUTC() });
  const t = h("input", { type: "date", id: `${idPrefix}-to`, value: to, "aria-label": `${label}: to`, max: todayUTC() });
  const msg = h("span", { class: "bad", role: "alert" });
  const apply = () => {
    if (!f.value || !t.value) return void (msg.textContent = "Pick both dates.");
    if (f.value > t.value) return void (msg.textContent = "The first date is after the second.");
    msg.textContent = "";
    onApply(f.value, t.value);
  };
  return h("span", { class: "dates" }, f, " to ", t, h("button", { type: "button", class: "btn-steel small", onclick: apply }, "Show"), msg);
}

function drawControls() {
  const today = todayUTC();
  const { main } = resolve(state, today);
  const quick = QUICK.map(([k, l]) => h("button", { type: "button", class: `btn-steel small${state.range === k ? " on" : ""}`, "aria-pressed": String(state.range === k), onclick: () => setState({ range: k, from: "", to: "" }) }, l));
  const cmpOptions = [["off", "Nothing"], ["prev", "The previous period"], ["custom", "Other dates"]];
  controls.replaceChildren(h("section", { class: "parch controls" },
    h("div", { class: "crow" }, h("b", {}, "Days (UTC)"), quick,
      dates("range", state.range === "custom" ? state.from : (main?.from ?? ""), state.range === "custom" ? state.to : (main?.to ?? ""), "Range", (from, to) => setState({ range: "custom", from, to }))),
    h("div", { class: "crow" }, h("label", { for: "cmp" }, h("b", {}, "Compare with")),
      h("select", { id: "cmp", disabled: !main, onchange: (e) => {
        const cmp = e.target.value;
        const prev = main ? previousPeriod(main) : null;
        setState(cmp === "custom" ? { cmp, cfrom: state.cfrom || prev?.from || "", cto: state.cto || prev?.to || "" } : { cmp });
      } }, cmpOptions.map(([k, l]) => h("option", { value: k, selected: state.cmp === k }, l))),
      !main ? h("span", { class: "muted" }, "All time has nothing before it to compare with.") : null,
      state.cmp === "custom" ? dates("cmp", state.cfrom, state.cto, "Compare", (cfrom, cto) => setState({ cmp: "custom", cfrom, cto })) : null,
      state.cmp === "prev" && main ? h("span", { class: "muted" }, rangeLabel(previousPeriod(main))) : null)));
}

// ---- loading

/** One answer from the server, or an error in words. */
async function get(query) {
  const res = await fetch(`../api/stats${query}`, { cache: "no-store" });
  if (res.status === 404) throw new Error("Statistics are turned off on this server.");
  if (res.status === 400) throw new Error((await res.json().catch(() => ({}))).error ?? "The server did not accept that range.");
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
  const got = await res.json();
  if (got.v !== 2 && got.v !== 3) throw new Error(`This page reads version 2 or 3 of the statistics; the server sends version ${got.v}.`);
  return got;
}

async function load() {
  const today = todayUTC();
  const { main, compare } = resolve(state, today);
  try {
    const report = await get(apiQuery(main, true));
    let days = report.days ?? [], range = main;
    if (!main && report.since) { // all time has no days of its own: the trend is every counted day
      range = { from: report.since, to: today };
      days = (await get(apiQuery(range, true))).days ?? [];
    }
    let cmp = null;
    if (compare) {
      const other = await get(apiQuery(compare, true));
      cmp = { report: other, days: other.days ?? [] };
    }
    last = { report, days, range, since: report.since, cmp, cmpRange: compare };
    draw(last);
    const unsupported = main && !report.range ? " This server does not count by day, so this is all time." : "";
    meta.textContent = `Updated ${new Date().toLocaleTimeString()}. ${report.kept ? "Totals are kept across restarts." : "Totals start again at zero on a restart (no database)."}${unsupported} ${sinceNote(main, report.since) ?? (report.since ? `Counted by day since ${report.since}.` : "")}${compare ? ` ${sinceNote(compare, report.since) ? "The comparison: " + sinceNote(compare, report.since) : ""}` : ""} Not linked from the game.`;
  } catch (err) {
    if (!last) root.replaceChildren(h("section", { class: "parch error" }, h("h2", {}, "No statistics"), h("p", {}, err.message)));
    meta.textContent = last ? `Could not refresh (${err.message}); showing the last numbers.` : "";
  }
}

// Card names come from the catalogue; without it the page shows ids.
fetch("../api/cards").then((r) => (r.ok ? r.json() : [])).then((list) => { names = Object.fromEntries(list.map((c) => [c.id, c.name])); if (last) draw(last); }).catch(() => {});
drawControls();
await load();
setInterval(load, REFRESH_MS);
