// The /scenario page: paste a scenario, start a sandbox room from it, and hand over to the game. It is not linked from
// the game and is for contributors, so it is in English only (like /stats) and has no dependencies. The room is made
// here; the game page takes the seat over through the saved session, and a link with ?sandbox=CODE takes the other.
import { Connection, wsUrl, normaliseServer } from "../js/net.js";
import { h } from "../js/dom.js";
import { seatLink, gameLink, createFields, FORK_KEY } from "../js/sandbox.js";
import { parseScenario, problemLines, errorText } from "./model.mjs";

const $ = (id) => document.getElementById(id);
const store = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
const sstore = (k, v) => { try { v == null ? sessionStorage.removeItem(k) : sessionStorage.setItem(k, v); } catch {} };

// The same server the game page would use: ?server=, the saved one, or this origin (the dev server on :5173 uses :8080).
const params = new URLSearchParams(location.search);
const server = normaliseServer(params.get("server") || store("cw.server") || (location.port === "5173" ? "http://localhost:8080" : location.origin));

let conn = null, open = false, busy = false, room = null;

const setStatus = (text) => { $("status").textContent = text; };
/** Show what is wrong, one line each, with the path in the scenario where the server named one. */
const showProblems = (lines, heading) => {
  const bare = (l) => (l.path && l.text.startsWith(`${l.path}: `) ? l.text.slice(l.path.length + 2) : l.text);
  $("problems").replaceChildren(...(lines.length ? [h("b", {}, heading), h("ul", {}, lines.map((l) => h("li", {}, l.path && [h("code", {}, l.path), " "], bare(l))))] : []));
};

function onMessage(msg) {
  switch (msg.type) {
    case "joined":
      if (!msg.sandbox) return;
      room = msg;
      showNotes(msg.warnings ?? []);
      sstore("cw.session", JSON.stringify({ server, room: msg.room, token: msg.token }));
      showMade();
      break;
    case "error":
      busy = false;
      $("start").disabled = !open;
      setStatus("");
      if (msg.code === "bad_scenario") showProblems(problemLines(msg), "The server refused this scenario:");
      else if (msg.code === "bad_log") showProblems([{ path: `log[${msg.params?.index ?? "?"}]`, text: msg.message }], "The recording could not be replayed:");
      else showProblems([{ path: "", text: errorText(msg) }], "Could not start:");
      break;
    case "room_closed":
      leftRoom();
      break;
  }
}

/** What loading had to say that is not an error (a renamed card, other card data, a replay that ends elsewhere). */
const showNotes = (list) => {
  $("notes").replaceChildren(...(list.length ? [h("b", {}, "Notes about this game:"), h("ul", {}, list.map((p) => h("li", {}, p.text ?? p.code)))] : []));
};

function showMade() {
  busy = false;
  showProblems([]);
  setStatus("");
  $("room").textContent = room.room;
  $("link").value = seatLink(location.origin, room.room, server);
  $("write").hidden = true;
  $("made").hidden = false;
}

function leftRoom() {
  room = null;
  sstore("cw.session", null);
  busy = false;
  $("made").hidden = true;
  $("write").hidden = false;
  $("start").disabled = !open;
}

$("start").onclick = () => {
  if (busy) return;
  const parsed = parseScenario($("text").value);
  if (parsed.error) return showProblems([{ path: "", text: parsed.error }], "Cannot start:");
  showProblems([]);
  const name = store("cw.name") || "Player";
  if (!conn.send({ type: "create_sandbox", name, ...createFields(parsed.value) })) return showProblems([{ path: "", text: "Not connected to the server yet." }], "Cannot start:");
  busy = true;
  $("start").disabled = true;
  setStatus("Starting…");
};

$("example").onclick = async () => {
  try {
    const res = await fetch("example.json");
    if (!res.ok) throw new Error(`${res.status}`);
    $("text").value = JSON.stringify(await res.json(), null, 2);
    showProblems([]);
  } catch (err) {
    showProblems([{ path: "", text: `Could not load the example: ${err.message}` }], "Cannot load:");
  }
};

$("copy").onclick = async () => {
  try { await navigator.clipboard.writeText($("link").value); $("copy").textContent = "Copied"; } catch { $("link").select(); }
  setTimeout(() => { $("copy").textContent = "Copy"; }, 1500);
};
$("link").onfocus = () => $("link").select();

// The game page takes the seat over: it is saved in this tab's session, and the game page rejoins it.
$("play").onclick = () => { location.href = gameLink(location.origin, server); };
$("again").onclick = () => { conn.send({ type: "leave" }); leftRoom(); };

// A fork handed over from the game screen (its Fork button): the recording is waiting in this browser, once. It is put in
// the box and started as soon as the connection is open.
let fork = false;
if (params.get("fork")) {
  try {
    const stored = JSON.parse(localStorage.getItem(FORK_KEY) ?? "null");
    localStorage.removeItem(FORK_KEY);
    if (stored?.recording) { $("text").value = JSON.stringify(stored.recording, null, 2); fork = true; }
  } catch { /* nothing was handed over: the box is empty */ }
}

conn = new Connection({
  url: wsUrl(server),
  onMessage,
  onStatus(status) {
    open = status === "open";
    $("start").disabled = !open || busy;
    if (!room && !busy) setStatus(open ? "" : status === "closed" ? "" : "Connecting…");
    if (open && fork) { fork = false; $("start").click(); } // after the button is enabled
  },
});
conn.open();
