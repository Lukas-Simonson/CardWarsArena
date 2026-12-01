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
