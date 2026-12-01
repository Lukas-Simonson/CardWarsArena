// A sandbox room is played from two browser tabs: the /scenario page makes the room and the first tab takes seat 0, and
// a link with ?sandbox=CODE takes the other seat. This is the part the game page needs (see server/docs/protocol.md,
// "Sandbox"); the page that makes rooms is in scenario/.

/** Room codes are four letters and digits, without the look-alikes (server/internal/server/ids.go). */
const CODE = /^[A-HJ-NP-Z2-9]{4}$/;

/**
 * The room code in a link's query (?sandbox=ABCD), upper-cased, or "" when there is none or it cannot be one. A browser
 * may add a "/" after what was pasted (Zen and Firefox have been seen to), so anything that is not a letter or a digit
 * at either end is ignored.
 */
export function sandboxCode(search) {
  const raw = new URLSearchParams(search).get("sandbox") ?? "";
  const code = raw.toUpperCase().replace(/^[^A-Z0-9]+|[^A-Z0-9]+$/g, "");
  return CODE.test(code) ? code : "";
}

/** What to say to take the second seat of a sandbox room. */
export const joinSandbox = (room, name) => ({ type: "join_sandbox", room, name });

/**
 * What a tab says when it connects: a link to a sandbox (?sandbox=CODE) means "take the other seat", and wins over a
 * session this tab saved earlier (a tab that already played, or one copied from the tab that made the room, would
 * otherwise rejoin its old seat, or fail on a room that is gone, and never join). Without a link it rejoins its saved
 * session for this server, if it has one. Null when there is nothing to say.
 */
export function onConnectMessage({ saved, server, sandbox, name }) {
  if (sandbox) return joinSandbox(sandbox, name);
  if (saved && saved.server === server) return { type: "rejoin", room: saved.room, token: saved.token };
  return null;
}

/** The game page, for the tab that made the room to carry on in: with `server` when it is not the page's own origin. */
export function gameLink(origin, server = "") {
  const u = new URL("/", origin);
  if (server && new URL(server).origin !== new URL(origin).origin) u.searchParams.set("server", server);
  return u.href;
}

/** The address to open in another tab to take the other seat. `server` is added when the game server is not the page's origin. */
export function seatLink(origin, room, server = "") {
  const u = new URL("/", origin);
  u.searchParams.set("sandbox", room);
  if (server && new URL(server).origin !== new URL(origin).origin) u.searchParams.set("server", server);
  return u.href;
}

// ---- edits: what the sandbox panel on the game screen sends (docs: server/docs/protocol.md, "Sandbox")

/** The kinds of edit the panel offers, in the order it shows them. */
export const EDIT_KINDS = ["give", "put_creature", "put_building", "set_hp", "set_actions", "set_landscape"];

/** The Landscape types a lane can have, in the order the card data lists them. */
export const LANDSCAPES = ["cornfield", "blue_plains", "useless_swamp", "nice_lands", "sandy_lands", "icy_lands", "lava_flats"];

const whole = (v, min, max) => {
  const s = String(v ?? "").trim();
  const n = /^-?\d+$/.test(s) ? Number(s) : NaN;
  return Number.isInteger(n) && n >= min && n <= max ? n : null;
};

/**
 * The `edit` message for what was filled in, or { error: { key, params } } naming what is wrong (the caller words it).
 * `f` has strings and booleans as the form holds them: seat ("1" or "2"), lane ("1" to "4"), card, damage, hp, actions,
 * landscape, exhausted, face_down, frozen. Seats and lanes are counted from 1 for people and from 0 for the server.
 */
export function editMessage(kind, f) {
  const bad = (field, min, max) => ({ error: { key: "sandbox.need_number", params: { field, min, max } } });
  const seat = whole(f.seat, 1, 2);
  const lane = whole(f.lane, 1, 4);
  const card = String(f.card ?? "").trim();
  if (seat === null && kind !== "set_actions") return bad("seat", 1, 2);
  switch (kind) {
    case "give":
      return card ? { edit: { kind: "give", seat: seat - 1, card } } : { error: { key: "sandbox.need_card", params: {} } };
    case "put_creature": {
      const damage = whole(f.damage || "0", 0, 9999);
      if (lane === null) return bad("lane", 1, 4);
      if (!card) return { error: { key: "sandbox.need_card", params: {} } };
      if (damage === null) return bad("damage", 0, 9999);
      return { edit: { kind: "put", seat: seat - 1, lane: lane - 1, creature: { card, ...(damage && { damage }), ...(f.exhausted && { exhausted: true }) } } };
    }
    case "put_building":
      if (lane === null) return bad("lane", 1, 4);
      if (!card) return { error: { key: "sandbox.need_card", params: {} } };
      return { edit: { kind: "put", seat: seat - 1, lane: lane - 1, building: { card, ...(f.exhausted && { exhausted: true }) } } };
    case "set_hp": {
      const hp = whole(f.hp, 1, 999);
      return hp === null ? bad("hp", 1, 999) : { edit: { kind: "set_hp", seat: seat - 1, hp } };
    }
    case "set_actions": {
      const actions = whole(f.actions, 0, 20);
      return actions === null ? bad("actions", 0, 20) : { edit: { kind: "set_actions", actions } };
    }
    case "set_landscape":
      if (lane === null) return bad("lane", 1, 4);
      if (!LANDSCAPES.includes(f.landscape)) return { error: { key: "sandbox.need_landscape", params: {} } };
      return { edit: { kind: "set_landscape", seat: seat - 1, lane: lane - 1, landscape: f.landscape, ...(f.face_down && { face_down: true }), ...(f.frozen && { frozen: true }) } };
  }
  return { error: { key: "sandbox.need_card", params: {} } };
}

// ---- recordings: what an export hands out and an import takes

/** Is this parsed JSON a recording (a scenario and its log), as `export` answers? */
export const isRecording = (v) => Boolean(v) && typeof v === "object" && !Array.isArray(v) && "scenario" in v && Array.isArray(v.log);

/**
 * What to send to start a sandbox from pasted JSON that is either a scenario or a recording: the scenario, and for a
 * recording its log and stamps (the card data it was made with, where it ended), so the server can say what is off.
 */
export function createFields(value) {
  if (!isRecording(value)) return { scenario: value };
  const out = { scenario: value.scenario, log: value.log };
  if (value.data_version) out.data_version = value.data_version;
  if (value.end) out.end = value.end;
  return out;
}

/** A name for a downloaded export. */
export const exportFileName = (kind, room) => `cardwars-${kind}-${room || "sandbox"}.json`;

/** Where a fork is handed to the tab that opens it: the recording, once. */
export const FORK_KEY = "cw.fork";
