// Wires the pieces together: the lobby form, the connection, the state
// reducer and the renderer. Everything here is plumbing; the logic is in the
// other modules.
import { Connection, wsUrl, normaliseServer } from "./net.js";
import { sandboxCode, onConnectMessage, FORK_KEY, exportFileName } from "./sandbox.js";
import { newSandboxUi, exportDialog } from "./sandboxui.js";
import { initialState, reduce, setStatus, leave } from "./state.js";
import { renderGame, updateDetail } from "./render.js";
import { isMyDecision, LOG_LIMIT } from "./state.js";
import { ActionPicker, sources, floopKinds, kindKey } from "./picker.js";
import { plan, applyEffects, paceFor, stageMs, reduced, restOf, TURN_PAUSE_MS, bareTurnChange } from "./anim.js";
import { Pacer } from "./pacer.js";
import { preloadArt } from "./preload.js";
import { loginUrl, accountView, loginErrorText, withoutLoginError } from "./account.js";
import { shelf, pickDeck, inBoxOrder, boxColour, diamondColour, RANDOM, botDeckFor, emptyPrefs, cleanPrefs, toggleFavorite, notePlayed, arrange, noView, filterChoices } from "./decklist.js";
import { shelfBar } from "./shelfbar.js";

// The star on a deck box's lid: a five-pointed outline that fills gold when the deck is a favorite.
const STAR = '<path d="M12 2.8l2.7 6.1 6.6.6-5 4.4 1.5 6.5L12 17l-5.8 3.4 1.5-6.5-5-4.4 6.6-.6z" stroke-linejoin="round"/>';
import { createBuilder } from "./builder.js";
import { h, svg } from "./dom.js";
import { APP_NAME } from "./brand.js";
import { feedbackLinks } from "./feedback.js";
import { gameLogText, logFileName } from "./gamelog.js";
import { cardName } from "./describe.js";
import { fillAvatar } from "./avatar.js";
import { revealGroups, showReveal } from "./reveal.js";
import { t, has, cardText, setLocale, pickLocale, availableLocales, applyDocument, translateDom, locale } from "./i18n.js";
import { errorText, closedText } from "./errors.js";

const $ = (id) => document.getElementById(id);
const store = (k, v) => { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, v); } catch {} };
const load = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
const sstore = (k, v) => { try { v == null ? sessionStorage.removeItem(k) : sessionStorage.setItem(k, v); } catch {} };
const sload = (k) => { try { return sessionStorage.getItem(k); } catch { return null; } };

const params = new URLSearchParams(location.search);
let sandboxToJoin = sandboxCode(location.search); // ?sandbox=CODE: join that sandbox room once connected

// ---------- language

// The language is chosen from ?lang= (also how the pseudo-locales en-XA and en-XB are tried), then the player's saved
// choice, then the browser's languages. Changing it reloads the page: a game in progress is rejoined on the way back.
const offeredLocales = await availableLocales();
await setLocale(pickLocale(params.get("lang") || load("cw.locale") || "", offeredLocales, navigator.languages ?? []));
applyDocument();
translateDom();
document.title = APP_NAME;
$("hero-title").textContent = APP_NAME;

function fillLanguages() {
  const sel = $("lang");
  sel.parentElement.hidden = offeredLocales.length < 2;
  sel.replaceChildren(...offeredLocales.map((l) => new Option(l.name, l.tag, false, l.tag === locale())));
  sel.onchange = () => {
    store("cw.locale", sel.value);
    const url = new URL(location.href);
    url.searchParams.delete("lang");
    location.href = url.href;
  };
}
fillLanguages();
// Served together with the game server (Docker, a reverse proxy) the server is the page's own
// origin; the dev static server on :5173 talks to a game server on :8080.
const defaultServer = location.port === "5173" ? "http://localhost:8080" : location.origin;
let server = normaliseServer(params.get("server") || load("cw.server") || defaultServer);
let state = initialState();
let cards = {};
let decks = [];
let catalogError = "";
let account = accountView(null, null);
let myDecks = []; // the signed-in player's saved decks
let prefs = emptyPrefs(); // what the deck shelf remembers: favorites, hidden starters, order (on the account when signed in, else in this browser)
let shelfView = noView(); // the search and filters on the shelf: not remembered
let shelfOpen = load("cw.shelfopen") === "1"; // the filters and sort order are folded away until asked for
let shelfSearch = null; // the search box, kept between draws so typing is not interrupted
let selectedDeck = ""; // the deck on the shelf that will be played
// What the player is in the middle of: the card they clicked (source), the
// picker that tracks their choices for it, and what the card on show is.
const ui = { source: "", picker: null, awaitingKind: false, inspect: null, discard: null, feedback: [], sandbox: newSandboxUi(), forking: false };
let conn = null;
let staging = false; // a cast spell is on show; what it did is shown when it ends
let stageTimer = null;
let modalSeq = -1;
let actSeq = -1; // the update whose Floop buttons and highlights have been shown
let pendingFx = null; // what to animate on the next render: the step from one view to the next

// ---------- state changes

// Updates are shown one at a time, each given time to play out, so a bot that
// moves in quick succession can be followed. Rests are skipped when it is our
// turn to act: there is nothing to watch, and our own move should answer at once.
const pacer = new Pacer({
  deliver: dispatch,
  holdFor: (msg) => (msg.view?.phase === "mulligan" ? 0 : paceFor(msg.events, cards, msg.view?.you)),
  // Our own moves answer at once; but the turn never changes while something is
  // still playing, and not until a short pause after it.
  skipWait: (msg) => isMyDecision(state) && !bareTurnChange(msg),
  gapFor: (msg) => (bareTurnChange(msg) && state.view?.phase !== "mulligan" ? TURN_PAUSE_MS : 0),
});

/** Messages from the server: updates wait their turn; everything else is immediate. */
function onServerMessage(msg) {
  if (msg.type === "update") return pacer.push(msg);
  if (msg.type === "joined" || msg.type === "room_closed") pacer.clear();
  dispatch(msg);
}

function dispatch(msg) {
  if (msg.type === "error") ui.forking = false; // a fork that was refused is not waiting for its export
  if (msg.type === "exported") return showExported(msg.export);
  if (msg.type === "position") return showPosition(msg);
  const before = state;
  state = reduce(state, msg, cards);
  if (msg.view) preloadArt(msg.view.preload, cards);
  if (msg.type === "update") resetSelection(); // the position changed: old clicks no longer apply
  if (msg.type === "update" && state.seq !== before.seq) {
    for (const group of revealGroups(msg.events)) showReveal(group, { you: state.view?.you, name: state.names?.[group.player], cards });
  }
  if (msg.type === "update" && before.view && state.seq !== before.seq) pendingFx = { seq: state.seq, prev: before.view, events: msg.events ?? [] };
  if (msg.type === "joined") sstore("cw.session", JSON.stringify({ server, room: msg.room, token: msg.token }));
  if (msg.type === "room_closed") { sstore("cw.session", null); resetUi(); }
  if (msg.type === "error" && (msg.code === "bad_token" || msg.code === "room_not_found")) sstore("cw.session", null);
  if (state !== before) render();
}

// ---------- sandbox: what an export answers (the tray that asks is in sandboxui.js)

const pretty = (v) => JSON.stringify(v, null, 2);

/** A recording came back: a fork is handed to a new tab (it opens from a link in the dialog), anything else is shown to copy. */
function showExported(rec) {
  const room = state.session?.room;
  if (ui.forking) {
    ui.forking = false;
    let stored = true;
    try { localStorage.setItem(FORK_KEY, JSON.stringify({ server, recording: rec })); } catch { stored = false; }
    const link = new URL("/scenario/", location.origin);
    link.searchParams.set("fork", "1");
    if (normaliseServer(server) !== location.origin) link.searchParams.set("server", server);
    exportDialog({ title: t("sandbox.fork_title", { n: rec.log.length }), text: pretty(rec), link: stored ? link.href : "", fileName: exportFileName("game", room), kind: "game" });
    return;
  }
  exportDialog({ title: t("sandbox.export_title_game"), text: pretty(rec), fileName: exportFileName("game", room), kind: "game" });
}

/** A position came back: the scenario to copy, and what it could not say exactly. */
function showPosition(msg) {
  exportDialog({ title: t("sandbox.export_title_position"), text: pretty(msg.position), notes: (msg.dropped ?? []).map((p) => p.text), fileName: exportFileName("position", state.session?.room), kind: "position" });
}

function resetSelection() { ui.source = ""; ui.picker = null; ui.awaitingKind = false; }
function resetUi() { resetSelection(); ui.inspect = null; ui.discard = null; ui.sandbox = newSandboxUi(); ui.forking = false; }

function send(msg) {
  if (!conn?.send(msg)) dispatch({ type: "error", code: "not_connected", message: "not connected to the server" });
}

// ---------- user intent

const ctxNow = () => ({ view: state.view, cards, names: state.names, known: state.known });
const sourcesNow = () => (isMyDecision(state) ? sources(state.view.legal) : {});

function sendAction(action) {
  if (staging) return;
  send({ type: "action", action, seq: state.seq });
  resetSelection();
  render();
}

/** Click a card that can act: start a picker over everything it can do (or one kind). */
function select(key, kind = "") {
  if (staging) return;
  const actions = sourcesNow()[key];
  if (!actions) return;
  ui.source = key;
  ui.picker = new ActionPicker(actions, ctxNow(), kind);
  ui.awaitingKind = kind === "" && ui.picker.kinds().length > 1;
  const only = ui.picker.candidates;
  // In the Fight phase a Creature can only attack: no need to ask twice.
  if (state.view.phase === "fight" && only.length === 1 && only[0].kind === "attack") return sendAction(only[0]);
  render();
}

/** Send the action if the clicks so far have settled on exactly one. */
function settle() {
  const action = ui.picker?.result();
  if (action) sendAction(action);
  else render();
}

/**
 * Floop a card. With one Floop to use, go straight on; with two (its own and one its Hero grants it) ask which,
 * since using either Floops the card.
 */
function floop(key) {
  const actions = sourcesNow()[key] ?? [];
  const kinds = floopKinds(actions);
  if (kinds.length < 2) return select(key, kinds[0] ?? "floop");
  const v = state.view, ctx = ctxNow();
  const creature = v.players[v.you].lanes[Number(key.split(":")[1])]?.creature;
  const name = cardName(ctx, creature?.card);
  const dlg = h("dialog", { class: "modal parch practicedialog floopdialog", "aria-labelledby": "floop-title" });
  const options = kinds.map((k) => {
    const a = actions.find((x) => kindKey(x) === k);
    const granted = a?.via === "hero";
    const source = granted ? v.players[v.you].hero?.card : creature?.card;
    const text = cards[source]?.text;
    return h("button", { type: "button", class: "botdeck floopopt", onclick: () => { dlg.close(); select(key, k); } },
      h("b", {}, granted ? t("floop.hero_title", { name: cardName(ctx, source) }) : t("floop.own_title", { name })),
      h("span", {}, granted ? t("floop.hero_text", { name }) : t("floop.own_text")),
      text && h("span", { class: "floopText" }, text));
  });
  dlg.append(
    h("h2", { id: "floop-title" }, t("floop.title", { name })),
    h("p", { class: "ink" }, t("floop.text", { name })),
    h("div", { class: "botdecks floopopts" }, options),
    h("div", { class: "modalrow modalrow2" }, h("button", { type: "button", class: "btn-steel", onclick: () => dlg.close() }, t("prompt.cancel"))));
  dlg.addEventListener("close", () => dlg.remove());
  dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
  document.body.append(dlg);
  dlg.showModal();
}

const toggle = (key, kind) => (ui.source === key && !kind ? (resetSelection(), render()) : select(key, kind));

const logText = () => gameLogText(state, cards, LOG_LIMIT);

/** Copies the whole game log; with no clipboard (or it refused) shows the text, selected, to copy by hand. */
async function copyLog(button) {
  const text = logText();
  try {
    await navigator.clipboard.writeText(text);
    if (button) {
      const was = button.textContent;
      button.textContent = t("log.copied");
      setTimeout(() => { if (button.isConnected) button.textContent = was; }, 1500);
    }
  } catch {
    const box = h("textarea", { class: "well decktext", readonly: true, rows: "14", spellcheck: "false", "aria-label": t("log.dialog_title") });
    box.value = text;
    const dlg = h("dialog", { class: "modal parch deckdialog", "aria-label": t("log.dialog_title") },
      h("h2", {}, t("log.dialog_title")), h("p", {}, t("log.dialog_text")), box,
      h("div", { class: "modalrow" }, h("button", { type: "button", class: "btn-steel modalopt", onclick: () => dlg.close() }, t("common.close"))));
    dlg.addEventListener("close", () => dlg.remove());
    dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
    document.body.append(dlg);
    dlg.showModal();
    box.select();
  }
}

function downloadLog() {
  const url = URL.createObjectURL(new Blob([logText()], { type: "text/plain;charset=utf-8" }));
  const a = h("a", { href: url, download: logFileName(state.session?.room) });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

const on = {
  onCopyLog: copyLog,
  onDownloadLog: downloadLog,
  onHand(uid, cardId) { ui.inspect = cardId; toggle(`hand:${uid}`); },
  onLane(lane, source, cardId) { if (cardId) ui.inspect = cardId; toggle(`lane:${lane}:${source}`); },
  onFloop(lane, source) { floop(`lane:${lane}:${source}`); },
  onAbility(lane, source, index) { select(`lane:${lane}:${source}`, `activate:${index}`); },
  onHeroAbility(index) { select("hero", `activate:${index}`); },
  onThaw(lane) { select(`thaw:${lane}`, "thaw"); },
  onPending() { select("pending"); },
  onToken(token) {
    if (staging || !ui.picker?.pick(token)) return;
    if (token.startsWith("discard_card:")) ui.discard = null; // the card is chosen: the pile viewer has done its job, whoever opened it
    settle();
  },
  onKind(kind) { select(ui.source, kind); },
  onSkip() { if (!staging && ui.picker?.skip()) settle(); },
  onConfirm() { const a = ui.picker?.confirm(); if (a) sendAction(a); },
  onCancel() { resetSelection(); render(); },
  onAction(action) { sendAction(action); },
  onInspect(cardId, hover = false) {
    ui.inspect = cardId;
    if (hover) updateDetail($("game"), ctxNow(), cardId);
    else render();
  },
  onUndo() { send({ type: "undo", seq: state.seq }); },
  onExport(kind) { send({ type: kind === "position" ? "export_position" : "export" }); },
  onFork(at) { ui.forking = true; send({ type: "export", ...(at != null && { at }) }); },
  onEdit(edit) { ui.sandbox.error = ""; send({ type: "edit", edit }); },
  onSandboxChange() { render(); },
  onDiscard(seat) { ui.discard = ui.discard === seat ? null : seat; render(); },
  onLeave() {
    if (state.session) send({ type: "leave" });
    pacer.clear();
    clearTimeout(stageTimer); staging = false; pendingFx = null;
    state = leave(state);
    sstore("cw.session", null);
    resetUi();
    render();
  },
};

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && (ui.picker || ui.discard != null)) { ui.discard = null; resetSelection(); render(); }
});

const form = () => {
  setPrefs(notePlayed(prefs, selectedDeck, Math.floor(Date.now() / 1000)), false); // a starter deck's play is for Recently played
  return { name: $("name").value, deck: selectedDeck };
};

$("vsbot").onclick = openPractice;

/** "Who do you want to face?": the starter decks and Random. Start (or Enter) plays; Cancel, Esc or a click outside leaves. */
function openPractice() {
  const { starters, mine } = shelf(decks, myDecks, cards);
  const offered = [...starters, ...mine];
  let choice = load("cw.botdeck");
  if (choice !== RANDOM && !offered.some((b) => b.value === choice && !b.disabled)) choice = RANDOM;
  const own = selectedDeck;
  const dlg = h("dialog", { class: "modal parch practicedialog", "aria-labelledby": "practice-title" });
  const options = h("div", { class: "botdecks", role: "radiogroup", "aria-labelledby": "practice-title" });
  const radios = () => [...options.querySelectorAll('[role="radio"]:not(:disabled)')];
  const draw = () => {
    const opt = (value, name, sub, lands, disabled = false, title = null) => h("button", {
      type: "button", role: "radio", class: "botdeck", "aria-checked": String(value === choice), disabled, title,
      style: lands ? `border-color:${boxColour(lands[0])}` : null,
      onclick: () => { choice = value; draw(); },
      ondblclick: start,
    },
      h("div", { class: "lands", "aria-hidden": "true" }, (lands ?? []).map((l) => h("i", { style: `background:${diamondColour(l)}` }))),
      h("b", {}, name), h("span", {}, sub));
    options.replaceChildren(
      opt(RANDOM, t("practice.random"), t("practice.random_sub"), null),
      ...starters.map((b) => opt(b.value, b.name, b.sub, b.lands)),
      ...(mine.length ? [h("h3", { class: "botdecks-h" }, t("practice.yours")), ...mine.map((b) => opt(b.value, b.name, b.sub, b.lands, b.disabled, b.title))] : []));
    options.querySelector('[aria-checked="true"]')?.focus();
  };
  function start() {
    store("cw.botdeck", choice);
    dlg.close();
    send({ type: "create", ...form(), vs_bot: true, bot_deck: botDeckFor(choice, starters, own, Math.random, mine), bot: $("bot").value || undefined });
  }
  dlg.append(
    h("h2", { id: "practice-title" }, t("practice.title")),
    options,
    h("div", { class: "modalrow modalrow2" },
      h("button", { type: "button", class: "btn-steel", onclick: () => dlg.close() }, t("prompt.cancel")),
      h("button", { type: "button", class: "btn-green", onclick: start }, t("practice.start"))));
  dlg.addEventListener("close", () => dlg.remove());
  dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
  dlg.addEventListener("keydown", (e) => {
    const all = radios(), i = all.indexOf(document.activeElement);
    const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (step && i >= 0) {
      e.preventDefault();
      const next = (i + step + all.length) % all.length;
      choice = next === 0 ? RANDOM : offered.filter((b) => !b.disabled)[next - 1].value;
      draw();
    }
  });
  document.body.append(dlg);
  draw();
  dlg.showModal();
  options.querySelector('[aria-checked="true"]')?.focus();
}
$("create").onclick = () => send({ type: "create", ...form(), vs_bot: false });
const joinRoom = () => { const room = $("code").value.trim().toUpperCase(); if (room) send({ type: "join", room, ...form() }); };
$("join").onclick = joinRoom;
$("code").addEventListener("keydown", (e) => { if (e.key === "Enter") joinRoom(); });
$("applyServer").onclick = () => applyServer($("server").value);
$("server").addEventListener("keydown", (e) => { if (e.key === "Enter") applyServer($("server").value); });
$("name").onchange = () => { if (!account.user) store("cw.name", $("name").value); showWho(); };
$("name").oninput = showWho;
$("build").onclick = openBuilder;
$("bot").onchange = () => store("cw.bot", $("bot").value);

// ---------- deck builder

const builder = createBuilder({
  root: $("builder"),
  server: () => server,
  cards: () => cards,
  starters: () => decks,
  onClose: () => render(),
  onSaved: (list) => { myDecks = list; renderShelf(); },
  remembered: () => load("cw.builder.deck"),
  remember: (id) => store("cw.builder.deck", id),
});

function openBuilder() { builder.open().then(render); render(); }

// ---------- account

/** Ask the server what sign-in it offers and who this player is. A server without it just shows nothing. */
async function loadAccount() {
  let config = null, me = null;
  try {
    const opts = { credentials: "include" };
    const c = await fetch(`${server}/api/auth/config`, opts);
    if (c.ok) {
      config = await c.json();
      const m = await fetch(`${server}/api/auth/me`, opts);
      if (m.ok) me = await m.json();
    }
  } catch {}
  account = accountView(config, me);
  myDecks = [];
  prefs = readLocalPrefs();
  if (account.user) {
    try {
      const r = await fetch(`${server}/api/my/decks`, { credentials: "include" });
      if (r.ok) myDecks = await r.json();
    } catch {}
    try {
      const r = await fetch(`${server}/api/my/deck-prefs`, { credentials: "include" });
      if (r.ok) prefs = cleanPrefs(await r.json()); // the account's settings, not this browser's
    } catch {}
  }
  renderAccount();
  renderShelf();
}

function renderAccount() {
  const box = $("account"), name = $("name"), here = location.origin + location.pathname;
  box.hidden = !account.show;
  if (account.user) {
    box.replaceChildren(h("button", { type: "button", class: "btn-steel", onclick: signOut }, t("account.sign_out")));
    name.value = account.user.name; // the server plays you under this name whatever is sent
    name.disabled = true;
  } else {
    box.replaceChildren(...account.providers.map((p) => h("a", { class: "btn-purple", href: loginUrl(server, p.name, here), title: t("account.sign_in_title", { provider: p.label }) }, t("account.sign_in", { provider: p.label }))));
    name.disabled = false;
    name.value = load("cw.name") || t("account.default_name");
  }
  const build = $("build");
  build.hidden = !account.show; // a server with no accounts has no decks to build
  build.disabled = !account.user;
  build.title = account.user ? "" : t("account.build_title");
  showWho();
}

/** The player chip: the first letter of the name, and whether they are signed in. */
function showWho() {
  fillAvatar($("avatar"), $("name").value, account.user?.avatar);
  $("whosub").textContent = t(account.user ? "account.signed_in" : account.show ? "account.guest" : "account.name_hint");
}

async function signOut() {
  builder.close();
  try { await fetch(`${server}/api/auth/logout`, { method: "POST", credentials: "include" }); } catch {}
  sstore("cw.session", null);
  state = leave(state);
  await loadAccount();
  connect(); // who a connection is is settled when it opens
  render();
}

// ---------- rendering

function render() {
  const inRoom = !!state.session;
  if (inRoom && builder.isOpen()) builder.close(); // a game has started: the builder has nothing to say
  $("lobby").hidden = inRoom || builder.isOpen();
  $("game").hidden = !inRoom;
  const s = $("status");
  s.textContent = ["open", "connecting", "reconnecting", "closed"].includes(state.status) ? t(`status.${state.status}`) : state.status;
  s.className = "conn " + (state.status === "open" ? "ok" : state.status === "closed" ? "bad" : "warn");
  const banner = $("banner");
  const gone = inRoom && state.view && state.opponent.connected === false ? t("error.opponent_gone") : "";
  const msg = errorText(state.error, cards) || catalogError || gone || (!inRoom && state.closedReason ? closedText(state.closedCode, state.closedReason) : "");
  banner.hidden = !msg;
  banner.textContent = msg;
  banner.className = "banner" + (!state.error && !catalogError ? " info" : "");
  for (const id of ["vsbot", "create", "join"]) $(id).disabled = state.status !== "open" || !decks.length;
  if (inRoom && !staging) {
    const fx = pendingFx?.seq === state.seq && state.view ? pendingFx : null;
    const effects = fx ? plan(fx.prev, state.view, fx.events, ctxNow()) : [];
    const casts = effects.filter((f) => f.t === "cast");
    if (casts.length && !fx.staged) {
      // A spell is shown first, over the position it was cast in; its effects
      // (damage, a death) play once it has been seen.
      const before = { ...state, view: { ...fx.prev, legal: [], awaiting: [] } };
      renderGame($("game"), { state: before, cards, ui: { ...ui, source: "", picker: null, awaitingKind: false, discard: null } }, on);
      const stage = stageMs(fx.events, cards, state.view.you);
      // Continue on the opponent's spell: what it did is shown now, and the next update waits only for that (not for the rest of the time the card would have stayed).
      const onContinue = () => {
        if (!staging) return;
        clearTimeout(stageTimer);
        staging = false;
        pacer.releaseTo(paceFor(fx.events, cards, state.view.you) - stage);
        render();
      };
      applyEffects($("game"), casts, { ...ctxNow(), view: before.view, onContinue });
      staging = fx.staged = true;
      stageTimer = setTimeout(() => { staging = false; render(); }, stage);
      return;
    }
    // A dialog waits for the motion of this update to finish; a re-render of the same update does not replay it.
    const game = $("game");
    const rest = restOf(effects.filter((f) => f.t !== "cast"));
    game.style.setProperty("--modal-delay", `${Math.max(350, rest + 150)}ms`);
    // What can be done now (buttons, highlights) waits for the motion too, but not on a re-render of the same update.
    game.style.setProperty("--act-delay", `${rest}ms`);
    game.classList.toggle("acts-again", actSeq === state.seq);
    actSeq = state.seq;
    renderGame(game, { state, cards, ui: { ...ui, modalAgain: modalSeq === state.seq } }, on);
    if (state.view?.question) {
      modalSeq = state.seq;
      if (!game.querySelector(".modal")?.contains(document.activeElement)) game.querySelector(".modalopt")?.focus();
    }
    if (fx) applyEffects($("game"), effects.filter((f) => f.t !== "cast"), ctxNow());
    pendingFx = null; // later re-renders (a click, a hover) must not replay it
  }
}

// ---------- connecting

function fillDecks(list) {
  decks = inBoxOrder(list.filter((d) => d.playable));
  renderShelf();
}

const readLocalPrefs = () => { try { return cleanPrefs(JSON.parse(load("cw.deckprefs"))); } catch { return emptyPrefs(); } };

/** Keep the shelf's settings: on the account when signed in, else in this browser. `draw` is false when nothing on screen changes. */
function setPrefs(next, draw = true) {
  if (JSON.stringify(next) === JSON.stringify(prefs)) return;
  prefs = next;
  if (account.user) {
    fetch(`${server}/api/my/deck-prefs`, { method: "PUT", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify(next) }).catch(() => {});
  } else store("cw.deckprefs", JSON.stringify(next));
  if (draw) renderShelf();
}

/** "Pick your deck": a box for each deck, the favorites in a row of their own first. The chosen one is lifted. */
function renderShelf() {
  const boxes = shelf(decks, myDecks, cards);
  selectedDeck = pickDeck(boxes, selectedDeck || load("cw.deck")); // from all the decks: searching and filtering never change it
  const { favorites, rest, hidden } = arrange(boxes, prefs, shelfView);
  const starred = new Set(prefs.favorites);
  const box = (b) => h("div", { class: "deckwrap" }, h("button", {
    type: "button", class: "deckbox", disabled: b.disabled, title: b.title || null,
    "aria-pressed": b.value === selectedDeck ? "true" : "false", style: `background:${boxColour(b.lands[0])}`,
    onclick: () => { selectedDeck = b.value; store("cw.deck", b.value); renderShelf(); },
  },
    h("div", { class: "lid", "aria-hidden": "true" }),
    h("div", { class: "dbody" },
      h("div", { class: "lands", "aria-hidden": "true" }, b.lands.map((l) => h("i", { style: `background:${diamondColour(l)}` }))),
      h("div", { class: "parch plate" }, h("b", {}, b.name), h("span", {}, b.sub)),
      h("div", { class: "dfoot" }, h("span", {}, t("shelf.cards", { n: b.size })), b.value === selectedDeck && h("span", { class: "picked" }, t("shelf.selected"))))),
    h("button", {
      type: "button", class: `star${starred.has(b.value) ? " on" : ""}`, "aria-pressed": starred.has(b.value) ? "true" : "false",
      "aria-label": t(starred.has(b.value) ? "shelf.unstar" : "shelf.star", { name: b.name }), title: t(starred.has(b.value) ? "shelf.unstar" : "shelf.star", { name: b.name }),
      onclick: () => setPrefs(toggleFavorite(prefs, b.value)),
    }, svg(STAR, { viewBox: "0 0 24 24" })));
  const grid = (list) => h("div", { class: "shelfgrid" }, list.map(box));
  const bar = $("shelfbar");
  const focus = !!shelfSearch && document.activeElement === shelfSearch; // moving the box into the new bar takes its focus
  const el = shelfBar({ boxes, prefs, view: shelfView, choices: filterChoices(boxes), count: favorites.length + rest.length, open: shelfOpen, on: shelfEvents }, shelfSearch);
  shelfSearch = el.querySelector('input[type="search"]');
  bar.replaceChildren(el);
  if (focus) shelfSearch.focus({ preventScroll: true });
  const none = !favorites.length && !rest.length;
  $("shelf").replaceChildren(...[
    ...(favorites.length ? [h("h3", { class: "shelfhead" }, t("shelf.favorites")), grid(favorites), rest.length > 0 && h("h3", { class: "shelfhead" }, t("shelf.rest"))] : []),
    ...(rest.length ? [grid(rest)] : []),
    hidden > 0 && h("p", { class: "shelfnote" }, t("shelf.hidden_note", { n: hidden }), " ", h("button", { type: "button", class: "linkbtn", onclick: () => setPrefs({ ...prefs, hide_starters: false }) }, t("shelf.show_starters"))),
    none && boxes.starters.length + boxes.mine.length > 0 && h("p", { class: "shelfnote", role: "status" }, t("shelf.empty"), " ", h("button", { type: "button", class: "linkbtn", onclick: shelfEvents.onClear }, t("shelf.clear")))].filter(Boolean));
  $("lobbyhint").textContent = !decks.length ? t("shelf.none") : account.show && !account.user ? t("shelf.sign_in") : "";
}

const shelfEvents = {
  onToggle: (open) => { shelfOpen = open; store("cw.shelfopen", open ? "1" : null); renderShelf(); document.querySelector(".filtertoggle")?.focus({ preventScroll: true }); },
  onView: (patch) => { shelfView = { ...shelfView, ...patch }; renderShelf(); },
  onClear: () => { shelfView = noView(); renderShelf(); },
  onSort: (sort) => setPrefs({ ...prefs, sort }),
  onHideStarters: (hide) => setPrefs({ ...prefs, hide_starters: hide }),
};

/** The feedback and repository links in the footer, when the server turns them on (it does not by default). */
function fillFeedback(answer) {
  const links = feedbackLinks(answer);
  ui.feedback = links.filter((l) => l.id !== "repo"); // the forms are also offered during a game
  $("feedback").hidden = !links.length;
  $("feedback").replaceChildren(...links.map((l) => h("a", { href: l.url, target: "_blank", rel: "noopener" }, l.label)));
}

/** The kinds of bot the server offers (an older server without /api/bots keeps the plain "Random"). The Heuristic bot is the default. */
function fillBots({ default: first, bots }) {
  const sel = $("bot");
  sel.replaceChildren(...bots.map((name) => new Option(has(`bot.${name}`) ? t(`bot.${name}`) : name[0].toUpperCase() + name.slice(1), name)));
  const saved = load("cw.bot");
  sel.value = bots.includes(saved) ? saved : bots.includes("heuristic") ? "heuristic" : first;
}

/** A card as the server sent it, its words shown the way this locale shows them (see cardText). */
const localizedCard = (c) => ({ ...c, name: cardText(c.name), text: cardText(c.text), notes: cardText(c.notes), clarification: cardText(c.clarification) });

async function loadCatalog() {
  catalogError = "";
  try {
    const [c, d, b] = await Promise.all([fetch(`${server}/api/cards?lang=${encodeURIComponent(locale())}`), fetch(`${server}/api/decks?lang=${encodeURIComponent(locale())}`), fetch(`${server}/api/bots`).catch(() => null)]);
    if (!c.ok || !d.ok) throw new Error(`HTTP ${c.status}/${d.status}`);
    if (b?.ok) fillBots(await b.json());
    fillFeedback(await fetch(`${server}/api/feedback`).then((r) => (r.ok ? r.json() : null)).catch(() => null));
    cards = Object.fromEntries((await c.json()).map((x) => [x.id, localizedCard(x)]));
    fillDecks(await d.json());
  } catch (err) {
    catalogError = t("error.catalog", { server, detail: err.message, host: location.host });
  }
}

function connect() {
  conn?.close();
  conn = new Connection({
    url: wsUrl(server),
    onMessage: onServerMessage,
    onStatus(status) {
      state = setStatus(state, status);
      if (status === "open") rejoin();
      render();
    },
  });
  conn.open();
}

/** After (re)connecting, take our seat back if we had one, or take the seat a sandbox link offers. */
function rejoin() {
  let saved = null;
  try { saved = JSON.parse(sload("cw.session") ?? "null"); } catch {}
  const msg = onConnectMessage({ saved, server, sandbox: sandboxToJoin, name: $("name").value });
  if (!msg) return;
  conn.send(msg);
  if (sandboxToJoin) {
    // Once asked, forget the link, so a reload (or a reconnect) comes back through the saved session instead of asking again.
    sandboxToJoin = "";
    history.replaceState(null, "", withoutParam(location.href, "sandbox"));
  }
}

const withoutParam = (href, name) => { const u = new URL(href); u.searchParams.delete(name); return u.href; };

async function applyServer(text) {
  const s = normaliseServer(text);
  if (!s) return;
  server = s;
  store("cw.server", server);
  $("server").value = server;
  pacer.clear();
  state = initialState();
  resetUi();
  await loadCatalog();
  await loadAccount();
  connect();
  render();
}

$("server").value = server;
$("name").value = load("cw.name") || t("account.default_name");
showWho();
store("cw.server", server);
render();
await loadCatalog();
await loadAccount();
connect();
const loginError = loginErrorText(location.search);
if (loginError) {
  dispatch({ type: "error", code: "login_error", message: loginError });
  history.replaceState(null, "", withoutLoginError(location.href));
}
render();
