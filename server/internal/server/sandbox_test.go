package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cardwars/internal/engine"
)

// A position with real cards: seat 0 has Corn Dog in hand and The Pig in Lane 1; seat 1 has an empty board.
const sandboxScenario = `{"version":1,"seed":3,"players":[
  {"hero":"finn","deck_list":[{"card":"corn-dog","count":3},{"card":"the-pig","count":2}],
   "hand":["corn-dog"],
   "lanes":[{"landscape":"cornfield","creature":{"card":"the-pig"}},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]},
  {"deck_list":[{"card":"the-pig","count":3}],
   "lanes":[{"landscape":"blue_plains"},{"landscape":"blue_plains"},{"landscape":"blue_plains"},{"landscape":"blue_plains"}]}]}`

func (h *harness) createSandbox(c *tc, scenario string) ServerMsg {
	h.t.Helper()
	c.send(ClientMsg{Type: MsgCreateSandbox, Name: "Tester", Scenario: json.RawMessage(scenario)})
	return c.expect(MsgJoined)
}

func lastUpdate(c *tc) *ServerMsg {
	c.t.Helper()
	return ptr(c.expect(MsgUpdate))
}

func TestSandboxIsPlayedFromTwoTabsWithTheRealRules(t *testing.T) {
	h := newHarness(t)
	a, b := h.dial(), h.dial()
	if m := h.createSandbox(a, sandboxScenario); !m.Sandbox || *m.Seat != 0 {
		t.Fatalf("joined: %+v", m)
	}
	u := lastUpdate(a)
	if u.View.Phase != engine.PhaseMain || u.View.Turn != 1 || len(u.View.Players[0].Hand) != 1 || u.View.Players[0].Lanes[0].Creature == nil {
		t.Fatalf("the game does not start from the scenario: %+v", u.View)
	}

	b.send(ClientMsg{Type: MsgJoinSandbox, Room: strings.ToLower(a.room), Name: "Other"})
	if m := b.expect(MsgJoined); !m.Sandbox || *m.Seat != 1 {
		t.Fatalf("second tab: %+v", m)
	}
	if m := a.expect(MsgOpponent); m.Connected == nil || !*m.Connected || m.Name != "Other" {
		t.Errorf("the host was not told: %+v", m)
	}
	ub := lastUpdate(b)
	if ub.View.You != 1 || len(ub.View.Players[0].Hand) != 0 || ub.View.Players[0].HandCount != 1 {
		t.Errorf("seat 1 sees seat 0's hand: %+v", ub.View.Players[0])
	}

	// Seat 0 plays Corn Dog: the real rules apply, and both tabs are told.
	ua := lastUpdate(a)
	var play *engine.Action
	for i, la := range ua.View.Legal {
		if la.Kind == engine.ActPlayCard && la.Lane == 1 {
			play = &ua.View.Legal[i]
			break
		}
	}
	if play == nil {
		t.Fatal("playing Corn Dog into Lane 2 is not legal")
	}
	seq := ua.Seq
	a.send(ClientMsg{Type: MsgAction, Action: play, Seq: &seq})
	if u := lastUpdate(b); u.View.Players[0].Lanes[1].Creature == nil || u.View.ActionsLeft != 1 {
		t.Errorf("seat 1 was not shown the play: %+v", u.View.Players[0].Lanes[1])
	}
	// and it is still seat 0's turn, so seat 1's end_main is refused by the rules
	b.send(ClientMsg{Type: MsgAction, Action: &engine.Action{Kind: engine.ActEndMain}})
	b.expectError(ErrIllegal)
}

func TestSandboxRefusesABadScenarioWithEveryProblemAndCreatesNothing(t *testing.T) {
	h := newHarness(t)
	c := h.dial()
	bad := strings.Replace(strings.Replace(sandboxScenario, `"hand":["corn-dog"]`, `"hand":["nope"]`, 1), `"seed":3`, `"seed":3,"typo":1`, 1)
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(bad)})
	m := c.expect(MsgError)
	if m.Code != ErrBadScenario || m.Reason != "scenario_bad_json" {
		t.Errorf("an unknown field: %s %s", m.Code, m.Reason)
	}
	bad = strings.Replace(sandboxScenario, `"hand":["corn-dog"]`, `"hand":["nope","nada"]`, 1)
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(bad)})
	m = c.expect(MsgError)
	problems, _ := m.Params["problems"].([]any)
	if m.Code != ErrBadScenario || m.Reason != "scenario_unknown_card" || len(problems) != 2 || m.Params["path"] != "players[0].hand[0]" {
		t.Errorf("code %s reason %s path %v problems %d", m.Code, m.Reason, m.Params["path"], len(problems))
	}
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(`"not a scenario"`)})
	c.expectError(ErrBadScenario)
	if n := h.srv.RoomCount(); n != 0 {
		t.Errorf("%d rooms exist after refused scenarios", n)
	}
}

func TestSandboxAndNormalRoomsAreKeptApart(t *testing.T) {
	h := newHarness(t)
	a, b, c := h.dial(), h.dial(), h.dial()
	h.createSandbox(a, sandboxScenario)
	h.createVsBot(b, "finn")

	// a normal join cannot take a seat in a sandbox
	c.send(ClientMsg{Type: MsgJoin, Room: a.room, Deck: "jake"})
	if m := c.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("join of a sandbox: %s", m.Code)
	}
	// a sandbox join cannot take a seat in a normal room
	c.send(ClientMsg{Type: MsgJoinSandbox, Room: b.room})
	if m := c.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("join_sandbox of a normal room: %s", m.Code)
	}
	// and a normal room refuses edits
	b.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditSetHP, HP: 3}})
	if m := b.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("edit of a normal room: %s", m.Code)
	}
}

func TestSandboxEditsChangeTheGameAndBadOnesAreRefused(t *testing.T) {
	h := newHarness(t)
	a := h.dial()
	h.createSandbox(a, sandboxScenario)
	u := lastUpdate(a)

	a.send(ClientMsg{Type: MsgEdit, Seq: &u.Seq, Edit: &engine.Edit{Kind: engine.EditGive, Card: "the-pig"}})
	u2 := lastUpdate(a)
	if u2.Seq != u.Seq+1 || len(u2.View.Players[0].Hand) != 2 {
		t.Fatalf("give: seq %d hand %d", u2.Seq, len(u2.View.Players[0].Hand))
	}
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditSetHP, Seat: 1, HP: 7}})
	if u3 := lastUpdate(a); u3.View.Players[1].HP != 7 {
		t.Errorf("hp: %d", u3.View.Players[1].HP)
	}
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditPut, Lane: 2, Creature: &engine.ScenarioCreature{Card: "corn-dog", Damage: 1, Exhausted: true}}})
	if u4 := lastUpdate(a); u4.View.Players[0].Lanes[2].Creature == nil || u4.View.Players[0].Lanes[2].Creature.Status == "ready" {
		t.Errorf("put: %+v", u4.View.Players[0].Lanes[2].Creature)
	}

	// a bad edit is refused with its path, and the game is as it was
	before := stateJSON(h.srv.room(a.room))
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditGive, Card: "nope"}})
	if m := a.expect(MsgError); m.Code != ErrBadScenario || m.Params["path"] != "card" {
		t.Errorf("bad give: %s %v", m.Code, m.Params)
	}
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditSetHP, HP: 0}})
	a.expectError(ErrBadScenario)
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: "explode"}})
	a.expectError(ErrIllegal)
	if stateJSON(h.srv.room(a.room)) != before {
		t.Error("a refused edit changed the game")
	}

	// an edit made from a position that has since changed is stale, like an action
	a.send(ClientMsg{Type: MsgEdit, Seq: &u.Seq, Edit: &engine.Edit{Kind: engine.EditSetActions, Actions: 5}})
	a.expectError(ErrStale)
}

func TestSandboxGamesAreNotCounted(t *testing.T) {
	h, c := statsHarness(t)
	a := h.dial()
	h.createSandbox(a, sandboxScenario)
	u := lastUpdate(a)
	for _, la := range u.View.Legal {
		if la.Kind == engine.ActPlayCard {
			act := la
			a.send(ClientMsg{Type: MsgAction, Action: &act})
			break
		}
	}
	lastUpdate(a)
	a.send(ClientMsg{Type: MsgLeave})
	time.Sleep(50 * time.Millisecond)
	if n := len(c.Totals()); n != 0 {
		t.Errorf("a sandbox was counted: %v", c.Totals())
	}
}

func TestSandboxLimits(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.MaxSandboxesPerAddr, cfg.MaxSandboxes = 1, 2 })
	a, b := h.dial(), h.dial()
	h.createSandbox(a, sandboxScenario)
	b.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(sandboxScenario)})
	b.expectError(ErrRateLimited) // the same address
	// closing the room frees the place
	a.send(ClientMsg{Type: MsgLeave})
	deadline := time.Now().Add(2 * time.Second)
	for h.srv.RoomCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	h.createSandbox(b, sandboxScenario)

	// a server can turn sandboxes off
	off := newHarness(t, func(cfg *Config) { cfg.DisableSandbox = true })
	c := off.dial()
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(sandboxScenario)})
	c.expectError(ErrSandboxOff)
}

func TestSandboxAddressComesFromTheProxyHeader(t *testing.T) {
	r := httptestRequest("10.0.0.5:1234", "203.0.113.9, 10.0.0.5")
	if got := clientAddr(r); got != "203.0.113.9" {
		t.Errorf("behind a proxy: %s", got)
	}
	if got := clientAddr(httptestRequest("192.0.2.1:5555", "")); got != "192.0.2.1" {
		t.Errorf("direct: %s", got)
	}
}

func httptestRequest(remote, forwarded string) *http.Request {
	r := httptest.NewRequest("GET", "/ws", nil)
	r.RemoteAddr = remote
	if forwarded != "" {
		r.Header.Set("X-Forwarded-For", forwarded)
	}
	return r
}
