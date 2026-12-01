import { test } from "node:test";
import assert from "node:assert/strict";
import { editMessage, EDIT_KINDS, LANDSCAPES, isRecording, createFields, exportFileName } from "../js/sandbox.js";

test("each kind of edit becomes the message the server takes, with seats and lanes counted from 0", () => {
  assert.deepEqual(editMessage("give", { seat: "2", card: " Corn Dog " }), { edit: { kind: "give", seat: 1, card: "Corn Dog" } });
  assert.deepEqual(editMessage("put_creature", { seat: "1", lane: "3", card: "the-pig", damage: "2", exhausted: true }),
    { edit: { kind: "put", seat: 0, lane: 2, creature: { card: "the-pig", damage: 2, exhausted: true } } });
  assert.deepEqual(editMessage("put_creature", { seat: "1", lane: "1", card: "the-pig", damage: "" }), { edit: { kind: "put", seat: 0, lane: 0, creature: { card: "the-pig" } } });
  assert.deepEqual(editMessage("put_building", { seat: "2", lane: "4", card: "blood-fortress" }), { edit: { kind: "put", seat: 1, lane: 3, building: { card: "blood-fortress" } } });
  assert.deepEqual(editMessage("set_hp", { seat: "1", hp: "7" }), { edit: { kind: "set_hp", seat: 0, hp: 7 } });
  assert.deepEqual(editMessage("set_actions", { actions: "5" }), { edit: { kind: "set_actions", actions: 5 } });
  assert.deepEqual(editMessage("set_landscape", { seat: "2", lane: "2", landscape: "icy_lands", face_down: true }),
    { edit: { kind: "set_landscape", seat: 1, lane: 1, landscape: "icy_lands", face_down: true } });
  assert.equal(EDIT_KINDS.length, 6);
});

test("what is missing or out of range is named, not sent", () => {
  const err = (kind, f) => editMessage(kind, f).error;
  assert.equal(err("give", { seat: "1", card: "  " }).key, "sandbox.need_card");
  assert.deepEqual(err("give", { seat: "3", card: "x" }), { key: "sandbox.need_number", params: { field: "seat", min: 1, max: 2 } });
  assert.deepEqual(err("put_creature", { seat: "1", lane: "5", card: "x" }).params, { field: "lane", min: 1, max: 4 });
  assert.deepEqual(err("put_creature", { seat: "1", lane: "1", card: "x", damage: "-1" }).params, { field: "damage", min: 0, max: 9999 });
  assert.deepEqual(err("set_hp", { seat: "1", hp: "0" }).params, { field: "hp", min: 1, max: 999 });
  assert.deepEqual(err("set_hp", { seat: "1", hp: "12abc" }).params, { field: "hp", min: 1, max: 999 });
  assert.deepEqual(err("set_actions", { actions: "21" }).params, { field: "actions", min: 0, max: 20 });
  assert.equal(err("set_landscape", { seat: "1", lane: "1", landscape: "mud" }).key, "sandbox.need_landscape");
  assert.equal(LANDSCAPES.length, 7);
});

test("pasted JSON is a scenario or a recording, and a recording keeps its log and stamps", () => {
  const scenario = { version: 1, players: [] };
  assert.equal(isRecording(scenario), false);
  assert.deepEqual(createFields(scenario), { scenario });
  const rec = { version: 1, data_version: "abc", end: "def", scenario, log: [{ seat: 0, action: { kind: "end_main" } }] };
  assert.equal(isRecording(rec), true);
  assert.deepEqual(createFields(rec), { scenario, log: rec.log, data_version: "abc", end: "def" });
  assert.deepEqual(createFields({ scenario, log: [] }), { scenario, log: [] }, "an empty log is still a recording");
  assert.equal(isRecording({ scenario }), false);
  assert.equal(isRecording([]), false);
  assert.equal(isRecording(null), false);
});

test("a downloaded export is named for what it is and the room", () => {
  assert.equal(exportFileName("game", "ABCD"), "cardwars-game-ABCD.json");
  assert.equal(exportFileName("position", ""), "cardwars-position-sandbox.json");
});
