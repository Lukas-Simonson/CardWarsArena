package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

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

// step has the seat that is awaited take a random legal action (or, now and then, make an edit), and both tabs read the update.
func sandboxStep(t *testing.T, tabs [2]*tc, rng *rand.Rand, n int) bool {
	t.Helper()
	v := tabs[0].last.View
	if v.Over {
		return false
	}
	seat := v.Awaiting[0]
	c := tabs[seat]
	if n%7 == 3 {
		e := &engine.Edit{Kind: engine.EditSetHP, Seat: engine.PlayerID(rng.IntN(2)), HP: 5 + rng.IntN(20)}
		if n%14 == 3 {
			e = &engine.Edit{Kind: engine.EditGive, Seat: engine.PlayerID(rng.IntN(2)), Card: "cool-dog"}
		}
		c.send(ClientMsg{Type: MsgEdit, Edit: e})
	} else {
		view := c.last.View
		if len(view.Legal) == 0 {
			return false
		}
		a := view.Legal[rng.IntN(len(view.Legal))]
		seq := c.last.Seq
		c.send(ClientMsg{Type: MsgAction, Action: &a, Seq: &seq})
	}
	for _, tab := range tabs {
		for {
			m := tab.next()
			if m.Type == MsgUpdate {
				break
			}
			if m.Type == MsgError && m.Code != ErrIllegal { // an edit refused as it was drawn from random is fine
				t.Fatalf("unexpected error %s %s", m.Code, m.Message)
			}
			if m.Type == MsgError {
				break
			}
		}
	}
	return true
}

func TestSandboxUndoStepsBackThroughEveryStateAndAReplayReproducesTheGame(t *testing.T) {
	data, err := os.ReadFile("../../../web/scenario/example.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	a, b := h.dial(), h.dial()
	h.createSandbox(a, string(data))
	lastUpdate(a)
	b.send(ClientMsg{Type: MsgJoinSandbox, Room: a.room})
	b.expect(MsgJoined)
	lastUpdate(b)
	lastUpdate(a) // the host is sent the position again when the other seat is taken
	room := h.srv.room(a.room)
	tabs := [2]*tc{a, b}

	// nothing has been done: there is nothing to undo, and the refusal changes nothing
	start := stateJSON(room)
	a.send(ClientMsg{Type: MsgUndo})
	if m := a.expect(MsgError); m.Code != ErrIllegal || m.Reason != "nothing_to_undo" {
		t.Fatalf("undo of nothing: %s %s", m.Code, m.Reason)
	}
	if stateJSON(room) != start {
		t.Fatal("a refused undo changed the game")
	}

	// play a game of random legal actions and edits, remembering the state after each one
	states := []string{start}
	rng := rand.New(rand.NewPCG(5, 7))
	for n := 0; n < 120; n++ {
		room.mu.Lock()
		logLen := len(room.log)
		room.mu.Unlock()
		if !sandboxStep(t, tabs, rng, n) {
			break
		}
		room.mu.Lock()
		grew := len(room.log) > logLen
		room.mu.Unlock()
		if grew {
			states = append(states, stateJSON(room))
		}
	}
	if len(states) < 20 {
		t.Fatalf("only %d steps were played: the test proves little", len(states))
	}
	t.Logf("played %d steps (turn %d)", len(states)-1, tabs[0].last.View.Turn)
	room.mu.Lock()
	if len(room.log) != len(states)-1 {
		t.Fatalf("log has %d entries for %d states", len(room.log), len(states))
	}
	log := append([]engine.LogEntry(nil), room.log...)
	room.mu.Unlock()

	// replaying the scenario and the log reproduces the final state exactly
	sc, _ := engine.DecodeScenario(data)
	g, err := engine.Replay(h.srv.cat, h.srv.sandboxConfig(), sc, log)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(g.State); string(b) != states[len(states)-1] {
		t.Error("replaying the log did not reproduce the game")
	}

	// undo back to the start: every state on the way is exactly the one that was there
	for k := len(states) - 1; k > 0; k-- {
		tab := tabs[k%2] // either seat may undo
		seq := tab.last.Seq
		tab.send(ClientMsg{Type: MsgUndo, Seq: &seq})
		u := tab.expect(MsgUpdate)
		if u.Log != k-1 || u.Seq != seq+1 {
			t.Fatalf("undo %d: log %d seq %d (was %d)", k, u.Log, u.Seq, seq)
		}
		if got := stateJSON(room); got != states[k-1] {
			t.Fatalf("after undoing to step %d the game is not the state it was in", k-1)
		}
		tabs[1-k%2].expect(MsgUpdate)
	}
	if stateJSON(room) != start {
		t.Error("undoing everything did not give back the scenario's position")
	}

	// and play goes on from there: undo leaves a game that takes actions
	if !sandboxStep(t, tabs, rng, 1) {
		t.Error("the game would not go on after undoing to the start")
	}
}

func TestSandboxUndoIsKeptToSandboxesAndStaleChecked(t *testing.T) {
	h := newHarness(t)
	a, b := h.dial(), h.dial()
	h.createSandbox(a, sandboxScenario)
	u := lastUpdate(a)
	h.createVsBot(b, "finn")
	b.send(ClientMsg{Type: MsgUndo})
	if m := b.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("undo of a normal room: %s", m.Code)
	}
	a.send(ClientMsg{Type: MsgEdit, Edit: &engine.Edit{Kind: engine.EditSetHP, HP: 9}})
	lastUpdate(a)
	stale := u.Seq
	a.send(ClientMsg{Type: MsgUndo, Seq: &stale})
	a.expectError(ErrStale)
	a.send(ClientMsg{Type: MsgUndo})
	if m := a.expect(MsgUpdate); m.Log != 0 || m.View.Players[0].HP != 25 {
		t.Errorf("undoing the edit: log %d hp %d", m.Log, m.View.Players[0].HP)
	}
}

// playSandbox plays up to n random steps in a sandbox room with two tabs, returning the state after each logged step
// (the first is the starting state).
func playSandbox(t *testing.T, h *harness, tabs [2]*tc, room *Room, n int) []string {
	t.Helper()
	states := []string{stateJSON(room)}
	rng := rand.New(rand.NewPCG(11, 3))
	for i := 0; i < n && len(states) <= n; i++ {
		room.mu.Lock()
		logLen := len(room.log)
		room.mu.Unlock()
		if !sandboxStep(t, tabs, rng, i) {
			break
		}
		room.mu.Lock()
		grew := len(room.log) > logLen
		room.mu.Unlock()
		if grew {
			states = append(states, stateJSON(room))
		}
	}
	return states
}

func TestSandboxExportForkAndImport(t *testing.T) {
	data, err := os.ReadFile("../../../web/scenario/example.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(cfg *Config) { cfg.MaxSandboxesPerAddr = 20 })
	a, b := h.dial(), h.dial()
	h.createSandbox(a, string(data))
	lastUpdate(a)
	b.send(ClientMsg{Type: MsgJoinSandbox, Room: a.room})
	b.expect(MsgJoined)
	lastUpdate(b)
	lastUpdate(a) // the host is sent the position again when the other seat is taken
	room := h.srv.room(a.room)
	states := playSandbox(t, h, [2]*tc{a, b}, room, 30)
	if len(states) < 20 {
		t.Fatalf("only %d steps were played", len(states))
	}

	// an export is the scenario as it was given and the whole log
	a.send(ClientMsg{Type: MsgExport})
	rec := a.expect(MsgExported).Export
	if rec == nil || rec.Version != engine.RecordingVersion || len(rec.Log) != len(states)-1 {
		t.Fatalf("export: %+v", rec)
	}
	var sent, got bytes.Buffer
	_ = json.Compact(&sent, data)
	_ = json.Compact(&got, rec.Scenario)
	if sent.String() != got.String() {
		t.Error("the exported scenario is not the one that was given")
	}

	// importing it (a scenario and its log) gives the same game
	c := h.dial()
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: rec.Scenario, Log: rec.Log})
	c.expect(MsgJoined)
	if u := lastUpdate(c); u.Log != len(rec.Log) {
		t.Errorf("an imported game's log has %d entries, want %d", u.Log, len(rec.Log))
	}
	if got := stateJSON(h.srv.room(c.room)); got != states[len(states)-1] {
		t.Error("an imported game is not the game that was exported")
	}

	// a fork starts from any point of the log: the first k entries
	for _, k := range []int{0, 1, 7, len(states) / 2} {
		a.send(ClientMsg{Type: MsgExport, At: &k})
		part := a.expect(MsgExported).Export
		if len(part.Log) != k {
			t.Fatalf("export at %d has %d entries", k, len(part.Log))
		}
		f := h.dial()
		f.send(ClientMsg{Type: MsgCreateSandbox, Scenario: part.Scenario, Log: part.Log})
		f.expect(MsgJoined)
		lastUpdate(f)
		if got := stateJSON(h.srv.room(f.room)); got != states[k] {
			t.Errorf("a fork at %d is not the state the game was in", k)
		}
	}
	// the fork carries its history, so it can be undone, and the original is untouched
	k := 7
	a.send(ClientMsg{Type: MsgExport, At: &k})
	part := a.expect(MsgExported).Export
	f := h.dial()
	f.send(ClientMsg{Type: MsgCreateSandbox, Scenario: part.Scenario, Log: part.Log})
	f.expect(MsgJoined)
	lastUpdate(f)
	f.send(ClientMsg{Type: MsgUndo})
	if u := f.expect(MsgUpdate); u.Log != k-1 || stateJSON(h.srv.room(f.room)) != states[k-1] {
		t.Errorf("undo in a fork: log %d", u.Log)
	}
	if stateJSON(room) != states[len(states)-1] {
		t.Error("forking changed the original game")
	}
}

func TestSandboxExportRefusesWhatItCannotDoAndImportNamesTheFailingEntry(t *testing.T) {
	data, _ := os.ReadFile("../../../web/scenario/example.json")
	h := newHarness(t)
	a, b := h.dial(), h.dial()
	h.createSandbox(a, string(data))
	lastUpdate(a)

	// a point that is not in the log
	for _, at := range []int{-1, 1} {
		a.send(ClientMsg{Type: MsgExport, At: &at})
		if m := a.expect(MsgError); m.Code != ErrIllegal || m.Reason != "bad_at" {
			t.Errorf("export at %d: %s %s", at, m.Code, m.Reason)
		}
	}
	// a normal room cannot be exported
	h.createVsBot(b, "finn")
	b.send(ClientMsg{Type: MsgExport})
	if m := b.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("export of a normal room: %s", m.Code)
	}
	// an empty log exports and imports: the scenario's own position
	a.send(ClientMsg{Type: MsgExport})
	rec := a.expect(MsgExported).Export
	if len(rec.Log) != 0 {
		t.Fatalf("log: %v", rec.Log)
	}
	raw, _ := json.Marshal(rec)
	if !strings.Contains(string(raw), `"log":[]`) {
		t.Errorf("an empty log is [] not null: %s", raw)
	}

	// a log with an entry that cannot be applied is refused, naming it, and no room is made
	rooms := h.srv.RoomCount()
	log := []engine.LogEntry{
		{Seat: 0, Action: &engine.Action{Kind: engine.ActEndMain}},
		{Seat: 0, Action: &engine.Action{Kind: engine.ActPlayCard, Card: 99999}},
	}
	c := h.dial()
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: rec.Scenario, Log: log})
	m := c.expect(MsgError)
	if m.Code != ErrBadLog || m.Params["index"] != float64(1) {
		t.Errorf("bad log: %s %v", m.Code, m.Params)
	}
	if h.srv.RoomCount() != rooms {
		t.Error("a refused import made a room")
	}
}

func TestSandboxExportPositionWritesTheGameNowAndRefusesAtAMessyPoint(t *testing.T) {
	data, _ := os.ReadFile("../../../web/scenario/example.json")
	h := newHarness(t, func(cfg *Config) { cfg.MaxSandboxesPerAddr = 20 })
	a, b := h.dial(), h.dial()
	h.createSandbox(a, string(data))
	lastUpdate(a)
	b.send(ClientMsg{Type: MsgJoinSandbox, Room: a.room})
	b.expect(MsgJoined)
	lastUpdate(b)
	lastUpdate(a)
	room := h.srv.room(a.room)
	tabs := [2]*tc{a, b}

	// at the start the position is the scenario's own, with nothing left out
	a.send(ClientMsg{Type: MsgExportPosition})
	m := a.expect(MsgPosition)
	if m.Position == nil || len(m.Dropped) != 0 || len(m.Position.Players) != 2 {
		t.Fatalf("position: %+v dropped %v", m.Position, m.Dropped)
	}

	// after play, a position taken at a clean point loads again to a game with the same cards in the same places
	rng := rand.New(rand.NewPCG(2, 9))
	taken := 0
	for n := 0; n < 40 && taken < 3; n++ {
		if !sandboxStep(t, tabs, rng, n) {
			break
		}
		a.send(ClientMsg{Type: MsgExportPosition})
		var got ServerMsg
		for {
			got = a.next()
			if got.Type == MsgPosition || got.Type == MsgError {
				break
			}
		}
		if got.Type == MsgError {
			if got.Code != ErrIllegal || got.Reason != "snapshot_not_now" {
				t.Fatalf("a refusal: %s %s", got.Code, got.Reason)
			}
			continue
		}
		raw, _ := json.Marshal(got.Position)
		c := h.dial()
		c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: raw})
		c.expect(MsgJoined)
		u := lastUpdate(c)
		room.mu.Lock()
		want := room.g.State
		room.mu.Unlock()
		for p := range want.Players {
			if u.View.Players[p].HP != want.Players[p].HP || u.View.Players[p].DeckCount != len(want.Players[p].Deck) || u.View.Players[p].HandCount != len(want.Players[p].Hand) || len(u.View.Players[p].Discard) != len(want.Players[p].Discard) {
				t.Errorf("seat %d of the position is not the game it was taken from", p)
			}
		}
		if u.View.Active != int(want.Active) || u.View.ActionsLeft != want.ActionsLeft {
			t.Errorf("turn %d/%d, actions %d/%d", u.View.Active, want.Active, u.View.ActionsLeft, want.ActionsLeft)
		}
		taken++
	}
	if taken == 0 {
		t.Error("no position was taken at a clean point")
	}

	// a normal room cannot be asked
	d := h.dial()
	h.createVsBot(d, "finn")
	d.send(ClientMsg{Type: MsgExportPosition})
	if m := d.expect(MsgError); m.Code != ErrWrongRoomKind {
		t.Errorf("position of a normal room: %s", m.Code)
	}
}

func TestExportsAreStampedAndImportsSayWhatIsOff(t *testing.T) {
	data, _ := os.ReadFile("../../../web/scenario/example.json")
	h := newHarness(t, func(cfg *Config) { cfg.MaxSandboxesPerAddr = 20 })
	if v := h.srv.dataVersion; len(v) != 12 {
		t.Fatalf("data version %q", v)
	}
	a, b := h.dial(), h.dial()
	h.createSandbox(a, string(data))
	lastUpdate(a)
	b.send(ClientMsg{Type: MsgJoinSandbox, Room: a.room})
	b.expect(MsgJoined)
	lastUpdate(b)
	lastUpdate(a)
	room := h.srv.room(a.room)
	states := playSandbox(t, h, [2]*tc{a, b}, room, 12)

	// an export carries the data version and where it ends, also at a point in the middle
	a.send(ClientMsg{Type: MsgExport})
	rec := a.expect(MsgExported).Export
	if rec.DataVersion != h.srv.dataVersion || len(rec.End) != 12 {
		t.Fatalf("stamps: %q %q", rec.DataVersion, rec.End)
	}
	k := len(states) / 2
	a.send(ClientMsg{Type: MsgExport, At: &k})
	mid := a.expect(MsgExported).Export
	if mid.End == rec.End || len(mid.End) != 12 {
		t.Errorf("the middle of the game ends where the end does: %q", mid.End)
	}

	// importing a faithful recording says nothing; tampered stamps are warnings, and the game is still made
	imp := func(mutate func(*ClientMsg)) ServerMsg {
		c := h.dial()
		m := ClientMsg{Type: MsgCreateSandbox, Scenario: rec.Scenario, Log: rec.Log, DataVersion: rec.DataVersion, End: rec.End}
		mutate(&m)
		c.send(m)
		return c.expect(MsgJoined)
	}
	if j := imp(func(*ClientMsg) {}); len(j.Warnings) != 0 {
		t.Errorf("a faithful import has warnings: %v", j.Warnings)
	}
	if j := imp(func(m *ClientMsg) { m.End = "000000000000" }); len(j.Warnings) != 1 || j.Warnings[0].Code != "recording_diverged" {
		t.Errorf("a recording that ends elsewhere: %v", j.Warnings)
	}
	if j := imp(func(m *ClientMsg) { m.DataVersion = "aaaaaaaaaaaa" }); len(j.Warnings) != 1 || j.Warnings[0].Code != "recording_data_version" {
		t.Errorf("other card data: %v", j.Warnings)
	}
	// a half recording (a fork point) is stamped with where it ends, so it is faithful too
	c := h.dial()
	c.send(ClientMsg{Type: MsgCreateSandbox, Scenario: mid.Scenario, Log: mid.Log, DataVersion: mid.DataVersion, End: mid.End})
	if j := c.expect(MsgJoined); len(j.Warnings) != 0 {
		t.Errorf("a fork at %d has warnings: %v", k, j.Warnings)
	}
	// an entry that fails on other card data says so
	bad := append(append([]engine.LogEntry{}, rec.Log...), engine.LogEntry{Seat: 0, Action: &engine.Action{Kind: engine.ActPlayCard, Card: 99999}})
	d := h.dial()
	d.send(ClientMsg{Type: MsgCreateSandbox, Scenario: rec.Scenario, Log: bad, DataVersion: "aaaaaaaaaaaa"})
	if m := d.expect(MsgError); m.Code != ErrBadLog || m.Params["data_changed"] != true {
		t.Errorf("bad log on other data: %s %v", m.Code, m.Params)
	}

	// a position carries the data version, so a scenario made from it is checked the same way
	a.send(ClientMsg{Type: MsgExportPosition})
	var pos ServerMsg
	for pos.Type != MsgPosition {
		if pos = a.next(); pos.Type == MsgError {
			break // not at a clean point: the stamp is tested by the engine
		}
	}
	if pos.Type == MsgPosition && pos.Position.DataVersion != h.srv.dataVersion {
		t.Errorf("position stamp %q", pos.Position.DataVersion)
	}
}

func TestHelloSaysTheDataVersionAndAnAliasLoads(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.Aliases = map[string]string{"old-corn-dog": "corn-dog"} })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.ts.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	_, first, err := ws.Read(ctx)
	if err != nil || !strings.Contains(string(first), `"data_version":"`+h.srv.dataVersion+`"`) {
		t.Errorf("hello: %s %v", first, err)
	}
	old := strings.Replace(sandboxScenario, `"hand":["corn-dog"]`, `"hand":["old-corn-dog"]`, 1)
	a := h.dial()
	a.send(ClientMsg{Type: MsgCreateSandbox, Scenario: json.RawMessage(old)})
	j := a.expect(MsgJoined)
	if len(j.Warnings) != 1 || j.Warnings[0].Code != "scenario_alias" {
		t.Fatalf("warnings: %v", j.Warnings)
	}
	if u := lastUpdate(a); u.View.Players[0].Hand[0].CardID != "corn-dog" {
		t.Errorf("hand: %v", u.View.Players[0].Hand)
	}
}
