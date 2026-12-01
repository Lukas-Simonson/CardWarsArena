// What the /scenario page works out before it sends anything and after the server answers. Pure, so it is tested without a
// page (test/scenario.test.mjs).

/** Read what was pasted: { value } for a JSON object, or { error } in words. */
export function parseScenario(text) {
  const t = String(text ?? "").trim();
  if (!t) return { error: "Paste a scenario first, or press \"Load an example\"." };
  let value;
  try {
    value = JSON.parse(t);
  } catch (err) {
    return { error: `That is not valid JSON: ${err.message}` };
  }
  if (value === null || typeof value !== "object" || Array.isArray(value)) return { error: "A scenario is one JSON object, { ... }." };
  return { value };
}

/** The problems in a server `error` message as lines to show: { path, text }, the path where the server named one. */
export function problemLines(msg) {
  const list = msg?.params?.problems;
  if (Array.isArray(list) && list.length) return list.map((p) => ({ path: p.params?.path ?? "", text: p.text ?? p.code ?? "" }));
  return [{ path: msg?.params?.path ?? "", text: msg?.message ?? "The server refused it." }];
}

const WORDS = {
  sandbox_off: "This server has no sandbox rooms.",
  rate_limited: "Too many sandbox rooms from this address: leave one first.",
  server_full: "The server is full: try again later.",
  already_in_room: "You are already in a room: leave it first.",
};

/** A short sentence for a server error that is not a problem with the scenario itself. */
export const errorText = (msg) => WORDS[msg?.code] ?? msg?.message ?? "Something went wrong.";
