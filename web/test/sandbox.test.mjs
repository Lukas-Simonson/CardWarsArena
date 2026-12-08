import { test } from "node:test";
import assert from "node:assert/strict";
import { sandboxCode, joinSandbox, seatLink, gameLink, onConnectMessage } from "../js/sandbox.js";

test("a sandbox code is read from the link, upper-cased, and only if it can be a room code", () => {
  assert.equal(sandboxCode("?sandbox=abcd"), "ABCD");
  assert.equal(sandboxCode("?x=1&sandbox=%20K7mq "), "K7MQ");
  // a browser that adds a "/" after what was pasted
  for (const slashed of ["?sandbox=ABCD/", "?sandbox=/abcd", "?sandbox=abcd/&server=http%3A%2F%2Fx", "?sandbox=%20ABCD%2F "]) assert.equal(sandboxCode(slashed), "ABCD", slashed);
  for (const bad of ["", "?sandbox=", "?sandbox=ABC", "?sandbox=ABCDE", "?sandbox=AB0D", "?sandbox=ABIO", "?sandbox=<b>", "?room=ABCD"]) {
    assert.equal(sandboxCode(bad), "", bad);
  }
});

test("joining a sandbox says only the room and the name", () => {
  assert.deepEqual(joinSandbox("ABCD", "Finn"), { type: "join_sandbox", room: "ABCD", name: "Finn" });
});

test("the link for the other seat names the room, and the server only when it is not the page's own", () => {
  assert.equal(seatLink("https://cards.example.com/scenario/", "ABCD"), "https://cards.example.com/?sandbox=ABCD");
  assert.equal(seatLink("https://cards.example.com", "ABCD", "https://cards.example.com"), "https://cards.example.com/?sandbox=ABCD");
  assert.equal(seatLink("http://localhost:5173", "ABCD", "http://localhost:8080"), "http://localhost:5173/?sandbox=ABCD&server=http%3A%2F%2Flocalhost%3A8080");
});

test("the tab that made the room carries on at the game page, on the same server", () => {
  assert.equal(gameLink("https://cards.example.com", "https://cards.example.com"), "https://cards.example.com/");
  assert.equal(gameLink("http://localhost:5173", "http://localhost:8080"), "http://localhost:5173/?server=http%3A%2F%2Flocalhost%3A8080");
});

test("a sandbox link wins over a saved session, which would otherwise keep the tab in its old seat or room", () => {
  const saved = { server: "http://s", room: "WXYZ", token: "tok" };
  assert.deepEqual(onConnectMessage({ saved, server: "http://s", sandbox: "ABCD", name: "Finn" }), { type: "join_sandbox", room: "ABCD", name: "Finn" });
  assert.deepEqual(onConnectMessage({ saved: null, server: "http://s", sandbox: "ABCD", name: "Finn" }), { type: "join_sandbox", room: "ABCD", name: "Finn" });
});

test("with no link, a tab rejoins its saved session for this server, and only that", () => {
  const saved = { server: "http://s", room: "WXYZ", token: "tok" };
  assert.deepEqual(onConnectMessage({ saved, server: "http://s", sandbox: "", name: "Finn" }), { type: "rejoin", room: "WXYZ", token: "tok" });
  assert.equal(onConnectMessage({ saved, server: "http://other", sandbox: "", name: "Finn" }), null);
  assert.equal(onConnectMessage({ saved: null, server: "http://s", sandbox: "", name: "Finn" }), null);
});
