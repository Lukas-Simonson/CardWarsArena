import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { parseScenario, problemLines, errorText } from "../scenario/model.mjs";

test("pasted text is read as one JSON object, or refused in words", () => {
  assert.deepEqual(parseScenario('{"version":1}'), { value: { version: 1 } });
  assert.match(parseScenario("").error, /Paste a scenario/);
  assert.match(parseScenario("   ").error, /Paste a scenario/);
  assert.match(parseScenario("{ nope").error, /not valid JSON/);
  assert.match(parseScenario("[1,2]").error, /one JSON object/);
  assert.match(parseScenario('"text"').error, /one JSON object/);
  assert.match(parseScenario("null").error, /one JSON object/);
});

test("the example is a scenario that reads as JSON, and says what it is for", () => {
  const ex = parseScenario(readFileSync(new URL("../scenario/example.json", import.meta.url), "utf8"));
  assert.equal(ex.value.version, 1);
  assert.equal(ex.value.players.length, 2);
});

test("every problem the server found is a line, with its path", () => {
  const msg = {
    type: "error", code: "bad_scenario", message: "players[0].hand[0]: unknown card \"nope\"",
    params: { path: "players[0].hand[0]", problems: [
      { code: "scenario_unknown_card", params: { path: "players[0].hand[0]" }, text: "players[0].hand[0]: unknown card \"nope\"" },
      { code: "scenario_range", params: { path: "players[1].hp" }, text: "players[1].hp: 0 is not between 1 and 999" }] },
  };
  assert.deepEqual(problemLines(msg).map((l) => l.path), ["players[0].hand[0]", "players[1].hp"]);
  assert.equal(problemLines(msg).length, 2);
  assert.deepEqual(problemLines({ message: "boom" }), [{ path: "", text: "boom" }]);
});

test("a server error that is not about the scenario gets a short sentence", () => {
  assert.match(errorText({ code: "sandbox_off" }), /no sandbox rooms/);
  assert.match(errorText({ code: "rate_limited" }), /leave one first/);
  assert.equal(errorText({ code: "weird", message: "as sent" }), "as sent");
});
