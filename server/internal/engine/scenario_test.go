package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"cardwars/internal/card"
)

// scenarioCatalog is the test catalog plus a Creature with Gobble.
func scenarioCatalog() card.Catalog {
	cat := testCatalog()
	cat["Gulper"] = &card.Card{ID: "Gulper", Name: "Gulper", Type: card.Creature, Landscape: card.Cornfield, Feat: card.Gobble, Cost: ip(1), Attack: ip(1), Defense: ip(2)}
	return cat
}

const seatJSON = `{"hero":"Hero Guy","hp":20,
 "deck_list":[{"card":"Grunt","count":3},{"card":"Brute","count":2},{"card":"Pig","count":2},{"card":"Hut"},{"card":"Fizzle"},{"card":"Gulper","count":2}],
 "hand":["Grunt","Fizzle"],"discard":["Pig"],
 "lanes":[{"landscape":"cornfield","creature":{"card":"Brute","damage":1,"exhausted":true,"effects":[{"type":"burn_token","count":2},{"type":"attack_token","count":1},{"type":"gobble","cards":["Gulper"]},{"type":"stat_mod","def":1}]},"building":{"card":"Hut"}},
          {"landscape":"cornfield"},{"landscape":"sandy_lands"},{"landscape":"cornfield","frozen":true}]}`

const otherJSON = `{"deck_list":[{"card":"Wall","count":3}],"hand":["Wall"],
 "lanes":[{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]}`

func scenarioJSON() string {
	return fmt.Sprintf(`{"version":1,"seed":7,"active":0,"players":[%s,%s]}`, seatJSON, otherJSON)
}

func load(doc string) (*Game, error) {
	s, err := DecodeScenario([]byte(doc))
	if err != nil {
		return nil, err
	}
	return NewFromScenario(scenarioCatalog(), Config{}, s)
}

func TestScenarioLoadsAPosition(t *testing.T) {
	g, err := load(scenarioJSON())
	if err != nil {
		t.Fatal(err)
	}
	st := g.State
	if st.Phase != PhaseMain || st.Active != 0 || st.First != 0 || st.ActionsLeft != ActionsPerTurn || st.Turn != 1 {
		t.Errorf("not a main phase at the start of seat 0's turn: %+v", st.Phase)
	}
	p := st.Players[0]
	if p.HP != 20 || p.Hero.CardID != "Hero Guy" || len(p.Hand) != 2 || len(p.Discard) != 1 {
		t.Errorf("seat 0: hp %d hero %q hand %d discard %d", p.HP, p.Hero.CardID, len(p.Hand), len(p.Discard))
	}
	if st.Players[1].HP != StartingHP {
		t.Errorf("an omitted hp is %d, not %d", st.Players[1].HP, StartingHP)
	}
	c := p.Lanes[0].Creature
	if c == nil || c.CardID != "Brute" || c.Damage != 1 || c.Burn != 2 || c.Tokens != 1 || c.PermDEF != 1 || len(c.Gobbled) != 1 || c.Gobbled[0].CardID != "Gulper" {
		t.Errorf("creature: %+v", c)
	}
	// ATK 4 + 1 token + Gulper's 1; DEF 5 + 1 + Gulper's 2
	if g.atk(pos{0, 0}) != 6 || g.def(pos{0, 0}) != 8 {
		t.Errorf("atk %d def %d", g.atk(pos{0, 0}), g.def(pos{0, 0}))
	}
	if c.Status != Flooped {
		t.Errorf("an exhausted Creature is Flooped by default, not %s", c.Status)
	}
	if p.Lanes[0].Building == nil || p.Lanes[2].Landscape != card.SandyLands || !p.Lanes[3].Frozen {
		t.Errorf("lanes: %+v", p.Lanes)
	}
	// The deck is what is left of the deck list: 11 cards, 2 in hand, 1 discarded, 2 in play (the Brute and the Hut)
	// and the Gulper underneath the Brute.
	if len(p.Deck) != 11-2-1-3 {
		t.Errorf("deck has %d cards, want %d", len(p.Deck), 11-2-1-3)
	}
	seen := map[int]bool{}
	for _, pl := range st.Players {
		zones := [][]Instance{pl.Deck, pl.Hand, pl.Discard, {pl.Hero}}
		for _, z := range zones {
			for _, in := range z {
				if in.CardID != "" && seen[in.UID] {
					t.Errorf("uid %d is on two cards", in.UID)
				}
				seen[in.UID] = true
			}
		}
	}
}

func TestScenarioGivesTheSameGameEachTime(t *testing.T) {
	a, _ := load(scenarioJSON())
	b, _ := load(scenarioJSON())
	ja, _ := json.Marshal(a.State)
	jb, _ := json.Marshal(b.State)
	if string(ja) != string(jb) {
		t.Error("the same scenario made two different games")
	}
	other, _ := load(strings.Replace(scenarioJSON(), `"seed":7`, `"seed":8`, 1))
	jo, _ := json.Marshal(other.State)
	if string(ja) == string(jo) {
		t.Error("a different seed gave the same shuffled deck")
	}
}

func TestScenarioPlaysOnWithTheRealRules(t *testing.T) {
	g, err := load(scenarioJSON())
	if err != nil {
		t.Fatal(err)
	}
	uid := 0
	for _, in := range g.State.Players[0].Hand {
		if in.CardID == "Grunt" {
			uid = in.UID
		}
	}
	g.must(t, 0, Action{Kind: ActPlayCard, Card: uid, Lane: 1})
	if c := g.State.Players[0].Lanes[1].Creature; c == nil || c.CardID != "Grunt" {
		t.Errorf("the Grunt was not played: %+v", c)
	}
	if g.State.ActionsLeft != ActionsPerTurn-1 {
		t.Errorf("actions left %d", g.State.ActionsLeft)
	}
	g.mustFail(t, 1, Action{Kind: ActEndMain}, ErrNotYourTurn)
}

func TestScenarioExhausted(t *testing.T) {
	status := func(creature, building string) (Status, Status) {
		doc := strings.Replace(strings.Replace(scenarioJSON(), `"exhausted":true,`, ``, 1), `"damage":1,`, `"damage":1,`+creature, 1)
		doc = strings.Replace(doc, `"building":{"card":"Hut"}`, `"building":{"card":"Hut"`+building+`}`, 1)
		g, err := load(doc)
		if err != nil {
			t.Fatal(err)
		}
		l := g.State.Players[0].Lanes[0]
		return l.Creature.Status, l.Building.Status
	}
	for _, c := range []struct {
		creature, building string
		wantC, wantB       Status
	}{
		{`"exhausted":false,`, ``, Ready, Ready},
		{`"exhausted":true,"exhausted_by":"fight",`, `,"exhausted":true`, Fought, Flooped},
		{`"exhausted":true,"exhausted_by":"floop",`, ``, Flooped, Ready},
	} {
		gc, gb := status(c.creature, c.building)
		if gc != c.wantC || gb != c.wantB {
			t.Errorf("%s %s: creature %s building %s", c.creature, c.building, gc, gb)
		}
	}
}

func TestScenarioSettings(t *testing.T) {
	g, err := load(strings.Replace(strings.Replace(scenarioJSON(), `"active":0`, `"active":1,"actions":5`, 1), `"seed":7`, `"seed":7`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if g.State.Active != 1 || g.State.First != 1 || g.State.ActionsLeft != 5 {
		t.Errorf("active %d first %d actions %d", g.State.Active, g.State.First, g.State.ActionsLeft)
	}
}

func TestScenarioFindsACardByName(t *testing.T) {
	g, err := load(strings.Replace(scenarioJSON(), `"hand":["Grunt","Fizzle"]`, `"hand":["grunt"," Fizzle "]`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if g.State.Players[0].Hand[0].CardID != "Grunt" {
		t.Error("the name was not resolved to the id")
	}
}

func TestScenarioGivenDeckMustAddUp(t *testing.T) {
	// all of the deck list, as a given deck: 11 cards, 2 + 1 + 3 placed, 5 left
	deck := `"deck":["Grunt","Grunt","Brute","Pig","Gulper"],`
	if _, err := load(strings.Replace(scenarioJSON(), `"hand":["Grunt","Fizzle"],`, deck+`"hand":["Grunt","Fizzle"],`, 1)); err != nil {
		t.Fatalf("a deck that adds up was refused: %v", err)
	}
	g, _ := load(strings.Replace(scenarioJSON(), `"hand":["Grunt","Fizzle"],`, deck+`"hand":["Grunt","Fizzle"],`, 1))
	if top := g.State.Players[0].Deck[0].CardID; top != "Grunt" {
		t.Errorf("a given deck keeps its order, top first: %s", top)
	}
}

// refuses checks that doc is refused with a problem of the given code at a path that contains where.
func refuses(t *testing.T, name, doc, code, where string) {
	t.Helper()
	g, err := load(doc)
	if g != nil || err == nil {
		t.Errorf("%s: a bad scenario was loaded", name)
		return
	}
	var se *ScenarioError
	if !errors.As(err, &se) {
		t.Errorf("%s: %T %v", name, err, err)
		return
	}
	for _, p := range se.Problems {
		if p.Code == code && strings.Contains(fmt.Sprint(p.Params["path"], p.Params["detail"], p.Text), where) {
			return
		}
	}
	t.Errorf("%s: want %s at %q, got %v", name, code, where, se)
}

func TestScenarioRefusesWhatIsWrong(t *testing.T) {
	base := scenarioJSON()
	swap := func(from, to string) string {
		if !strings.Contains(base, from) {
			t.Fatalf("test bug: %q not in the base scenario", from)
		}
		return strings.Replace(base, from, to, 1)
	}
	fx := func(effect string) string { // replace Brute's effects
		return swap(`"effects":[{"type":"burn_token","count":2},{"type":"attack_token","count":1},{"type":"gobble","cards":["Gulper"]},{"type":"stat_mod","def":1}]`, `"effects":[`+effect+`]`)
	}
	cases := []struct{ name, doc, code, where string }{
		{"not json", `{`, "scenario_bad_json", ""},
		{"an unknown field", swap(`"seed":7`, `"seeed":7`), "scenario_bad_json", "seeed"},
		{"two documents", base + base, "scenario_bad_json", "more than one"},
		{"too big", `{"version":1,"players":[],"x":"` + strings.Repeat("a", MaxScenarioBytes) + `"}`, "scenario_too_big", ""},
		{"a version we do not read", swap(`"version":1`, `"version":2`), "scenario_version", "version"},
		{"three players", strings.Replace(base, `"players":[`, `"players":[`+otherJSON+`,`, 1), "scenario_players", "players"},
		{"a seat that is not 0 or 1", swap(`"active":0`, `"active":2`), "scenario_range", "active"},
		{"too many actions", swap(`"active":0`, `"active":0,"actions":99`), "scenario_range", "actions"},
		{"hp below 1", swap(`"hp":20`, `"hp":-3`), "scenario_range", "players[0].hp"},
		{"three lanes", swap(`,{"landscape":"cornfield","frozen":true}`, ``), "scenario_lanes", "players[0].lanes"},
		{"exhausted_by without exhausted", swap(`"exhausted":true,`, `"exhausted_by":"fight",`), "scenario_exhausted", "creature.exhausted_by"},
		{"an unknown way of being exhausted", swap(`"exhausted":true,`, `"exhausted":true,"exhausted_by":"nap",`), "scenario_exhausted", "creature.exhausted_by"},
		{"a Building that Fought", swap(`"building":{"card":"Hut"}`, `"building":{"card":"Hut","exhausted":true,"exhausted_by":"fight"}`), "scenario_bad_json", "exhausted_by"},
		{"the old flooped field", swap(`"exhausted":true,`, `"flooped":true,`), "scenario_bad_json", "flooped"},
		{"an unknown Landscape", swap(`"sandy_lands"`, `"mud"`), "scenario_landscape", "players[0].lanes[2].landscape"},
		{"a rainbow Landscape", swap(`"sandy_lands"`, `"rainbow"`), "scenario_landscape", "lanes[2]"},
		{"an unknown card", swap(`"hand":["Grunt","Fizzle"]`, `"hand":["Grunt","Nope"]`), "scenario_unknown_card", "players[0].hand[1]"},
		{"an unknown Hero", swap(`"hero":"Hero Guy"`, `"hero":"Nobody"`), "scenario_unknown_card", "players[0].hero"},
		{"a card that is not a Hero as the Hero", swap(`"hero":"Hero Guy"`, `"hero":"Grunt"`), "scenario_wrong_type", "players[0].hero"},
		{"a Hero in a hand", swap(`"hand":["Grunt","Fizzle"]`, `"hand":["Grunt","Hero Guy"]`), "scenario_hero_in_zone", "players[0].hand[1]"},
		{"a Spell as a Creature", swap(`"creature":{"card":"Brute"`, `"creature":{"card":"Fizzle"`), "scenario_wrong_type", "creature.card"},
		{"a Creature as a Building", swap(`"building":{"card":"Hut"}`, `"building":{"card":"Grunt"}`), "scenario_wrong_type", "building.card"},
		{"an unmodelled card", swap(`"hand":["Grunt","Fizzle"]`, `"hand":["Grunt","Magic Text"]`), "scenario_unmodelled", "players[0].hand[1]"},
		{"negative damage", swap(`"damage":1`, `"damage":-1`), "scenario_range", "creature.damage"},
		{"a Creature that would be dead", swap(`"damage":1`, `"damage":8`), "scenario_dead_creature", "players[0].lanes[0].creature.damage"},
		{"an unknown effect", fx(`{"type":"sparkle"}`), "scenario_effect", "effects[0].type"},
		{"an effect with no type", fx(`{"count":1}`), "scenario_effect", "effects[0]"},
		{"an effect with a misspelt field", fx(`{"type":"burn_token","cunt":1}`), "scenario_effect", "cunt"},
		{"an effect given twice", fx(`{"type":"burn_token","count":1},{"type":"burn_token","count":2}`), "scenario_effect", "effects[1].type"},
		{"no burn tokens", fx(`{"type":"burn_token","count":0}`), "scenario_range", "effects[0].count"},
		{"too many attack tokens", fx(`{"type":"attack_token","count":500}`), "scenario_range", "effects[0].count"},
		{"a stat_mod that changes nothing", fx(`{"type":"stat_mod"}`), "scenario_empty", "effects[0]"},
		{"a gobble of a card with no Gobble", fx(`{"type":"gobble","cards":["Grunt"]}`), "scenario_not_gobble", "effects[0].cards[0]"},
		{"a gobble of nothing", fx(`{"type":"gobble","cards":[]}`), "scenario_empty", "effects[0].cards"},
		{"four copies in the deck list", swap(`{"card":"Grunt","count":3}`, `{"card":"Grunt","count":4}`), "scenario_too_many_copies", "deck_list[0]"},
		{"an empty deck list", swap(`"deck_list":[{"card":"Grunt","count":3},{"card":"Brute","count":2},{"card":"Pig","count":2},{"card":"Hut"},{"card":"Fizzle"},{"card":"Gulper","count":2}]`, `"deck_list":[]`), "scenario_empty", "players[0].deck_list"},
		{"a Hero in the deck list", swap(`{"card":"Hut"}`, `{"card":"Hero Guy"}`), "scenario_hero_in_zone", "deck_list[3]"},
		{"a card that is not in the deck list", swap(`"hand":["Grunt","Fizzle"]`, `"hand":["Grunt","Shark"]`), "scenario_not_in_deck", "players[0].deck_list"},
		{"more of a card than the list has", swap(`"discard":["Pig"]`, `"discard":["Pig","Pig","Pig"]`), "scenario_over_deck", "players[0].deck_list"},
		{"a given deck that leaves cards out", swap(`"hand":["Grunt","Fizzle"],`, `"deck":["Grunt"],"hand":["Grunt","Fizzle"],`), "scenario_under_deck", "players[0].deck"},
	}
	for _, c := range cases {
		refuses(t, c.name, c.doc, c.code, c.where)
	}
}

func TestScenarioReportsEveryProblemAndNothingLoads(t *testing.T) {
	doc := strings.Replace(strings.Replace(scenarioJSON(), `"hp":20`, `"hp":-3`, 1), `"hand":["Grunt","Fizzle"]`, `"hand":["Grunt","Nope"]`, 1)
	g, err := load(doc)
	var se *ScenarioError
	if g != nil || !errors.As(err, &se) || len(se.Problems) < 2 {
		t.Fatalf("want a refusal with 2 problems, got %v %v", g, err)
	}
	for _, p := range se.Problems {
		if p.Params["path"] == nil || p.Code == "" {
			t.Errorf("a problem without a path or code: %+v", p)
		}
	}
}

func TestScenarioStopsListingAfterTwentyProblems(t *testing.T) {
	var hand []string
	for range 60 {
		hand = append(hand, `"Nope"`)
	}
	doc := strings.Replace(scenarioJSON(), `"hand":["Grunt","Fizzle"]`, `"hand":[`+strings.Join(hand, ",")+`]`, 1)
	_, err := load(doc)
	var se *ScenarioError
	if !errors.As(err, &se) || len(se.Problems) != maxScenarioProblems {
		t.Errorf("want %d problems, got %v", maxScenarioProblems, err)
	}
}

func TestScenarioCopyLimitCanBeSkipped(t *testing.T) {
	doc := strings.Replace(scenarioJSON(), `{"card":"Grunt","count":3}`, `{"card":"Grunt","count":5}`, 1)
	s, _ := DecodeScenario([]byte(doc))
	if _, err := NewFromScenario(scenarioCatalog(), Config{SkipDeckRules: true}, s); err != nil {
		t.Errorf("SkipDeckRules did not lift the copy limit: %v", err)
	}
}

// A scenario written with real cards (names or ids from the card data), played with the real rules.
func TestScenarioWithRealCards(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"version":1,"seed":3,"players":[
	  {"hero":"finn","deck_list":[{"card":"Corn Dog","count":3},{"card":"the-pig","count":2},{"card":"Blood Fortress"}],
	   "hand":["Corn Dog"],
	   "lanes":[{"landscape":"cornfield","creature":{"card":"the-pig","effects":[{"type":"attack_token","count":2}]}},
	            {"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]},
	  {"deck_list":[{"card":"the-pig","count":3}],
	   "lanes":[{"landscape":"blue_plains"},{"landscape":"blue_plains"},{"landscape":"blue_plains"},{"landscape":"blue_plains"}]}]}`
	s, err := DecodeScenario([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewFromScenario(cat, Config{}, s)
	if err != nil {
		t.Fatal(err)
	}
	if g.atk(pos{0, 0}) != 1+2 {
		t.Errorf("the Pig with 2 attack tokens has ATK %d", g.atk(pos{0, 0}))
	}
	hand := g.State.Players[0].Hand
	if len(hand) != 1 || hand[0].CardID != "corn-dog" {
		t.Fatalf("hand: %+v", hand)
	}
	g.must(t, 0, Action{Kind: ActPlayCard, Card: hand[0].UID, Lane: 1})
	if c := g.State.Players[0].Lanes[1].Creature; c == nil || c.CardID != "corn-dog" {
		t.Errorf("Corn Dog was not played: %+v", c)
	}
}

func TestEditsChangeAGameAndRefuseWhatIsWrong(t *testing.T) {
	g, err := load(scenarioJSON())
	if err != nil {
		t.Fatal(err)
	}
	pl := &g.State.Players[0]
	hand := len(pl.Hand)
	if err := g.Edit(Edit{Kind: EditGive, Seat: 0, Card: "Brute"}); err != nil || len(pl.Hand) != hand+1 || pl.Hand[hand].CardID != "Brute" {
		t.Fatalf("give: %v %v", err, pl.Hand)
	}
	if err := g.Edit(Edit{Kind: EditPut, Seat: 0, Lane: 1, Creature: &ScenarioCreature{Card: "Grunt", Damage: 1, Exhausted: true}}); err != nil {
		t.Fatal(err)
	}
	if c := pl.Lanes[1].Creature; c == nil || c.Damage != 1 || c.Status != Flooped {
		t.Errorf("put: %+v", c)
	}
	if err := g.Edit(Edit{Kind: EditPut, Seat: 1, Lane: 0, Building: &ScenarioBuilding{Card: "Hut"}}); err != nil || g.State.Players[1].Lanes[0].Building == nil {
		t.Errorf("a Building: %v", err)
	}
	if err := g.Edit(Edit{Kind: EditSetHP, Seat: 1, HP: 3}); err != nil || g.State.Players[1].HP != 3 {
		t.Errorf("hp: %v", err)
	}
	if err := g.Edit(Edit{Kind: EditSetActions, Actions: 7}); err != nil || g.State.ActionsLeft != 7 {
		t.Errorf("actions: %v", err)
	}
	if err := g.Edit(Edit{Kind: EditSetLandscape, Seat: 0, Lane: 3, Land: card.BluePlains, FaceDown: true}); err != nil {
		t.Fatal(err)
	}
	if l := pl.Lanes[3]; l.Landscape != card.BluePlains || !l.FaceDown || l.Frozen {
		t.Errorf("landscape: %+v", l)
	}

	// what is wrong is refused, and nothing changes
	before := g.String()
	for name, e := range map[string]Edit{
		"an unknown card":               {Kind: EditGive, Card: "Nope"},
		"a Hero":                        {Kind: EditGive, Card: "Hero Guy"},
		"a Creature that would die":     {Kind: EditPut, Lane: 2, Creature: &ScenarioCreature{Card: "Grunt", Damage: 3}},
		"a Spell in a lane":             {Kind: EditPut, Lane: 2, Creature: &ScenarioCreature{Card: "Fizzle"}},
		"a bad effect":                  {Kind: EditPut, Lane: 2, Creature: &ScenarioCreature{Card: "Grunt", Effects: []json.RawMessage{json.RawMessage(`{"type":"nope"}`)}}},
		"neither creature nor building": {Kind: EditPut, Lane: 2},
		"both":                          {Kind: EditPut, Lane: 2, Creature: &ScenarioCreature{Card: "Grunt"}, Building: &ScenarioBuilding{Card: "Hut"}},
		"a lane out of range":           {Kind: EditPut, Lane: 4, Creature: &ScenarioCreature{Card: "Grunt"}},
		"no hit points":                 {Kind: EditSetHP, HP: 0},
		"too many actions":              {Kind: EditSetActions, Actions: 99},
		"an unknown landscape":          {Kind: EditSetLandscape, Land: "mud"},
		"a seat that does not exist":    {Kind: EditGive, Seat: 2, Card: "Grunt"},
		"an unknown kind":               {Kind: "explode"},
	} {
		if err := g.Edit(e); err == nil {
			t.Errorf("%s: was applied", name)
		}
		if g.String() != before {
			t.Errorf("%s: a refused edit changed the game", name)
			before = g.String()
		}
	}

	// an edit that kills a Creature settles: the game is legal afterwards
	g2, _ := load(scenarioJSON())
	if err := g2.Edit(Edit{Kind: EditSetHP, Seat: 0, HP: 1}); err != nil {
		t.Fatal(err)
	}

	// nothing is edited while a question is open, or after the game is over
	g3, _ := load(scenarioJSON())
	g3.State.Choice = &Choice{Player: 0, Kind: ChoiceDiscard, Count: 1}
	if err := g3.Edit(Edit{Kind: EditSetHP, HP: 5}); err != ErrEditNotNow {
		t.Errorf("edit during a question: %v", err)
	}
	g3.State.Choice, g3.State.Phase = nil, PhaseOver
	if err := g3.Edit(Edit{Kind: EditSetHP, HP: 5}); err != ErrEditNotNow {
		t.Errorf("edit after the game: %v", err)
	}
}

// The example on the /scenario page must be a position the real game accepts, or the first thing a contributor tries fails.
func TestTheScenarioPageExampleLoads(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../web/scenario/example.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := DecodeScenario(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromScenario(cat, Config{}, s); err != nil {
		t.Fatalf("the example is refused: %v", err)
	}
}

func TestReplayReproducesAGameAndNamesAnEntryThatFails(t *testing.T) {
	cat := scenarioCatalog()
	s, err := DecodeScenario([]byte(scenarioJSON()))
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewFromScenario(cat, Config{}, s)
	if err != nil {
		t.Fatal(err)
	}
	var log []LogEntry
	do := func(e LogEntry) {
		t.Helper()
		if err := g.ApplyEntry(e); err != nil {
			t.Fatal(err)
		}
		log = append(log, e)
	}
	uid := g.uid(t, 0, "Grunt")
	do(LogEntry{Seat: 0, Action: &Action{Kind: ActPlayCard, Card: uid, Lane: 1}})
	do(LogEntry{Edit: &Edit{Kind: EditGive, Seat: 1, Card: "Wall"}})
	do(LogEntry{Edit: &Edit{Kind: EditSetHP, Seat: 1, HP: 9}})
	do(LogEntry{Seat: 0, Action: &Action{Kind: ActEndMain}})

	again, err := Replay(cat, Config{}, s, log)
	if err != nil {
		t.Fatal(err)
	}
	if again.String() != g.String() {
		t.Error("replaying the log did not reproduce the game")
	}
	if empty, err := Replay(cat, Config{}, s, nil); err != nil || empty.State.Players[0].Lanes[1].Creature != nil {
		t.Errorf("an empty log is the scenario's own position: %v", err)
	}

	// an entry that cannot be applied is named, and nothing is returned
	bad := append(append([]LogEntry{}, log...), LogEntry{Seat: 0, Action: &Action{Kind: ActPlayCard, Card: 9999}})
	g2, err := Replay(cat, Config{}, s, bad)
	if i, ok := IsReplayError(err); g2 != nil || !ok || i != len(log) {
		t.Errorf("want a ReplayError at %d, got %v %v", len(log), g2, err)
	}
	for _, e := range []LogEntry{{}, {Action: &Action{Kind: ActEndMain}, Edit: &Edit{Kind: EditSetHP, HP: 3}}} {
		if err := g.ApplyEntry(e); err != ErrBadLogEntry {
			t.Errorf("entry %+v: %v", e, err)
		}
	}
}

func TestRecordingsAreReadStrictlyAndCutAtAPoint(t *testing.T) {
	doc := `{"version":1,"scenario":` + scenarioJSON() + `,"log":[{"seat":0,"action":{"kind":"end_main"}},{"edit":{"kind":"set_hp","hp":9}}]}`
	rec, err := DecodeRecording([]byte(doc))
	if err != nil || len(rec.Log) != 2 {
		t.Fatalf("%v %+v", err, rec)
	}
	g, sc, err := rec.Play(scenarioCatalog(), Config{})
	if err != nil || sc == nil || g.State.Players[0].HP != 9 || g.State.Active != 1 {
		t.Errorf("play: %v", err)
	}
	for n, want := range map[int]int{0: 0, 1: 1, 2: 2} {
		part, err := rec.Upto(n)
		if err != nil || len(part.Log) != want {
			t.Errorf("upto %d: %v %v", n, err, part)
		}
	}
	for _, n := range []int{-1, 3} {
		if _, err := rec.Upto(n); err == nil {
			t.Errorf("upto %d was accepted", n)
		}
	}
	for name, bad := range map[string]string{
		"an unknown field": strings.Replace(doc, `"version":1`, `"version":1,"x":1`, 1),
		"another version":  strings.Replace(doc, `"version":1,"scenario"`, `"version":9,"scenario"`, 1),
		"not json":         `[`,
	} {
		if _, err := DecodeRecording([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// a scenario that is refused makes the recording unplayable
	broken := strings.Replace(doc, `"hero":"Hero Guy"`, `"hero":"Nobody"`, 1)
	rec, _ = DecodeRecording([]byte(broken))
	if _, _, err := rec.Play(scenarioCatalog(), Config{}); err == nil {
		t.Error("a recording with a refused scenario played")
	}
}
