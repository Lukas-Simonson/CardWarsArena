// The client's model of the server conversation. Pure: reduce(state, msg)
// returns the next state and never touches the DOM or the network.
import { describeEvent } from "./describe.js";

export const LOG_LIMIT = 2000; // lines kept for the panel and for copying the game out

export function initialState() {
  return {
    status: "closed",      // connection: closed | connecting | open | reconnecting
    session: null,         // { room, token, seat, vsBot, sandbox } once seated
    waiting: false,        // room created, no opponent yet
    names: [],             // seat display names
    avatars: [],           // seat picture addresses, "" for a guest or the bot
    opponent: { connected: null, name: "" },
    view: null,            // latest view from the server
    seq: 0,                // seq of that view
    known: {},             // uid -> card id, for naming cards in events
    log: [],               // human-readable event lines
    error: null,           // last error shown to the player: { code, reason, params, message }
    closedReason: "",      // why the last room ended, in English
    closedCode: "",        // and as a code
    steps: 0,              // sandbox: actions and edits since the scenario (what undo can take back)
    warnings: [],          // sandbox: what loading the scenario or recording had to say (problems)
  };
}

/** Remember the card id of every instance visible in a view. */
export function learnCards(known, view) {
  const out = { ...known };
  const add = (c) => c && (out[c.uid] = c.card);
  for (const p of view.players) {
    add(p.hero);
    (p.hand ?? []).forEach(add);
    p.discard.forEach(add);
    (p.removed ?? []).forEach(add);
    for (const l of p.lanes) {
      add(l.creature);
      add(l.building);
      (l.extra ?? []).forEach(add);
      (l.creature?.under ?? []).forEach(add);
    }
  }
  add(view.pending);
  (view.question?.options ?? []).forEach((o) => o.card && add(o.card)); // the cards a question shows
  add(view.question?.subject);
  return out;
}

export function setStatus(state, status) {
  return { ...state, status };
}

/** Clear the current room (used when leaving). */
export function leave(state) {
  return { ...state, session: null, view: null, seq: 0, steps: 0, warnings: [], waiting: false, log: [], error: null, opponent: { connected: null, name: "" } };
}

/**
 * Apply one server message. `cards` is the catalog (id -> card) used to name
 * cards in the log.
 */
export function reduce(state, msg, cards = {}) {
  switch (msg.type) {
    case "joined": {
      const sameRoom = state.session?.room === msg.room;
      return {
        ...(sameRoom ? state : leave(state)),
        session: { room: msg.room, token: msg.token, seat: msg.seat, vsBot: !!msg.vs_bot, sandbox: !!msg.sandbox },
        names: msg.names ?? state.names,
        avatars: msg.avatars ?? state.avatars,
        warnings: msg.warnings ?? (sameRoom ? state.warnings : []),
        error: null,
        closedReason: "",
        closedCode: "",
      };
    }
    case "waiting":
      return { ...state, waiting: true };
    case "opponent":
      return { ...state, opponent: { connected: msg.connected, name: msg.name ?? "" } };
    case "update": {
      if (msg.seq < state.seq) return state; // an older update arriving late
      const names = msg.names?.length ? msg.names : state.names;
      const known = learnCards(state.known, msg.view);
      for (const e of msg.events ?? []) if (e.card && e.card_id) known[e.card] = e.card_id;
      const ctx = { view: msg.view, cards, names, known };
      // The view is the position after all the events, so its turn number is the last turn_start's; count back from it.
      let turn = msg.view?.turn;
      const events = [...(msg.events ?? [])].reverse().map((e) => (e.kind === "turn_start" && turn ? { ...e, turn: turn-- } : e)).reverse();
      const lines = events.map((e) => describeEvent(ctx, e));
      const log = lines.length ? [...state.log, ...lines].slice(-LOG_LIMIT) : state.log;
      const avatars = msg.avatars?.length ? msg.avatars : state.avatars;
      return { ...state, view: msg.view, seq: msg.seq, steps: msg.log ?? 0, names, avatars, known, log, waiting: false, error: null };
    }
    case "room_closed":
      return { ...leave(state), closedReason: msg.message ?? "room closed", closedCode: msg.reason ?? "" };
    case "error":
      return { ...state, error: { code: msg.code, reason: msg.reason, params: msg.params, message: msg.message ?? "" } };
    default: // hello, pong, anything newer than this client
      return state;
  }
}

/** Seats the server is waiting on. */
export const awaited = (state) => state.view?.awaiting ?? [];

/** Is it this seat's decision? */
export const isMyDecision = (state) => !!state.view && state.view.awaiting.includes(state.view.you) && state.view.legal.length > 0;
