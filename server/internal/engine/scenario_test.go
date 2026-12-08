package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
		{`"exhausted":true,"exhausted_by":"exhaust",`, ``, Exhausted, Ready},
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

// The scenario on the /scenario page, and every scenario in scenarios/*.md (the first json block of each), must be positions
// the real game accepts, or the first thing someone tries fails.
func TestScenarioDocsLoad(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, data []byte) {
		t.Helper()
		s, err := DecodeScenario(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		g, err := NewFromScenario(cat, Config{}, s)
		if err != nil {
			t.Fatalf("%s is refused: %v", name, err)
		}
		if len(g.State.Players[0].Hand) == 0 {
			t.Errorf("%s: the first seat has nothing in hand", name)
		}
	}
	page, err := os.ReadFile("../../../web/scenario/example.json")
	if err != nil {
		t.Fatal(err)
	}
	check("web/scenario/example.json", page)

	files, _ := filepath.Glob("../../../scenarios/*.md")
	var docs []string
	for _, f := range files {
		if filepath.Base(f) != "README.md" {
			docs = append(docs, f)
		}
	}
	if len(docs) == 0 {
		t.Fatal("no scenarios in scenarios/")
	}
	index, _ := os.ReadFile("../../../scenarios/README.md")
	for _, f := range docs {
		md, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(md)
		if !strings.HasPrefix(text, "# ") {
			t.Errorf("%s does not start with a title", f)
		}
		start := strings.Index(text, "```json\n")
		if start < 0 {
			t.Errorf("%s has no ```json block with the scenario", f)
			continue
		}
		body := text[start+len("```json\n"):]
		end := strings.Index(body, "\n```")
		if end < 0 {
			t.Errorf("%s: the json block is not closed", f)
			continue
		}
		check(f, []byte(body[:end]))
		for _, need := range []string{"## What it tests", "## How to try it", "## What to look for"} {
			if !strings.Contains(text, need) {
				t.Errorf("%s has no %q section", f, need)
			}
		}
		if !strings.Contains(string(index), filepath.Base(f)) {
			t.Errorf("%s is not listed in scenarios/README.md", f)
		}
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

func TestUnderShieldedAndBurnLoad(t *testing.T) {
	doc := strings.Replace(scenarioJSON(), `{"type":"stat_mod","def":1}`, `{"type":"stat_mod","def":1},{"type":"under","cards":["Gulper"]},{"type":"shielded"}`, 1)
	doc = strings.Replace(doc, `"deck_list":[{"card":"Grunt","count":3},{"card":"Brute","count":2},{"card":"Pig","count":2},{"card":"Hut"},{"card":"Fizzle"},{"card":"Gulper","count":2}]`,
		`"burn":3,"deck_list":[{"card":"Grunt","count":3},{"card":"Brute","count":2},{"card":"Pig","count":2},{"card":"Hut"},{"card":"Fizzle"},{"card":"Gulper","count":3}]`, 1)
	g, err := load(doc)
	if err != nil {
		t.Fatal(err)
	}
	c := g.State.Players[0].Lanes[0].Creature
	if len(c.Under) != 1 || c.Under[0].CardID != "Gulper" || !c.Shielded || g.State.Players[0].Burn != 3 {
		t.Errorf("under %v shielded %v burn %d", c.Under, c.Shielded, g.State.Players[0].Burn)
	}
	refuses(t, "a Spell underneath", strings.Replace(doc, `{"type":"under","cards":["Gulper"]}`, `{"type":"under","cards":["Fizzle"]}`, 1), "scenario_wrong_type", "effects[4].cards[0]")
	refuses(t, "nothing underneath", strings.Replace(doc, `{"type":"under","cards":["Gulper"]}`, `{"type":"under","cards":[]}`, 1), "scenario_empty", "effects[4].cards")
	refuses(t, "burn out of range", strings.Replace(doc, `"burn":3`, `"burn":-1`, 1), "scenario_range", "players[0].burn")
}

func TestSnapshotWritesThePositionAndSaysWhatItLeftOut(t *testing.T) {
	g, err := load(scenarioJSON())
	if err != nil {
		t.Fatal(err)
	}
	c := g.State.Players[0].Lanes[0].Creature
	c.Under = []Instance{g.newInstance("Gulper", 0)}
	c.Shielded = true
	g.State.Players[0].Burn = 2
	g.State.Players[1].Lanes[2].Frozen = true

	// nothing temporary: nothing dropped
	s, dropped, err := g.Snapshot()
	if err != nil || len(dropped) != 0 {
		t.Fatalf("%v %v", err, dropped)
	}
	raw, _ := json.Marshal(s)
	g2, err := load(string(raw))
	if err != nil {
		t.Fatalf("the snapshot does not load: %v\n%s", err, raw)
	}
	if a, b := positionOf(g), positionOf(g2); a != b {
		t.Errorf("the loaded position differs:\n%s\n%s", a, b)
	}

	// per-turn and rare state is left out and listed, with where it was
	c.TempATK, c.Silenced = 2, true
	g.State.Players[0].Lanes[1].Extra = []*Building{{Instance: g.newInstance("Hut", 0)}}
	g.State.RainbowHand = []int{g.State.Players[0].Hand[0].UID}
	g.State.Players[0].HeroFired = []int{0}
	_, dropped, err = g.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, d := range dropped {
		if d.Code != "snapshot_dropped" || d.Params["path"] == nil {
			t.Errorf("a dropped note without a code or path: %+v", d)
		}
		paths[d.Params["path"].(string)] = true
	}
	for _, want := range []string{"players[0].lanes[0].creature", "players[0].lanes[1]", "players[0].hero", "turn"} {
		if !paths[want] {
			t.Errorf("nothing said about %s: %v", want, paths)
		}
	}

	// this turn's tallies are written, so a position taken mid-turn keeps them
	g3, _ := load(scenarioJSON())
	g3.State.SpellsThisTurn, g3.State.Drawn, g3.State.CreatureDiscount = 2, [2]int{1, 0}, 1
	g3.State.Played = []PlayedCard{{CardID: "Pig", Rainbow: true}, {CardID: "Grunt"}}
	g3.State.Entered[0][2], g3.State.FreeCost, g3.State.FreeCostSet = 1, 1, true
	g3.State.Lifesteal[1] = true
	s3, d3, err := g3.Snapshot()
	if err != nil || len(d3) != 0 {
		t.Fatalf("%v %v", err, d3)
	}
	raw3, _ := json.Marshal(s3)
	g4, err := load(string(raw3))
	if err != nil {
		t.Fatalf("%v\n%s", err, raw3)
	}
	a3, b3 := g3.State, g4.State
	if a3.SpellsThisTurn != b3.SpellsThisTurn || a3.Drawn != b3.Drawn || a3.CreatureDiscount != b3.CreatureDiscount || a3.Entered != b3.Entered ||
		a3.FreeCost != b3.FreeCost || a3.FreeCostSet != b3.FreeCostSet || a3.Lifesteal != b3.Lifesteal || len(b3.Played) != 2 || !b3.Played[0].Rainbow {
		t.Errorf("the turn was not kept:\n%+v\n%+v", a3, b3)
	}
	refuses(t, "an unknown card played", strings.Replace(scenarioJSON(), `"players":`, `"turn":{"played":[{"card":"Nope"}]},"players":`, 1), "scenario_unknown_card", "turn.played[0].card")
	refuses(t, "too many spells", strings.Replace(scenarioJSON(), `"players":`, `"turn":{"spells":500},"players":`, 1), "scenario_range", "turn.spells")

	// only at a clean point
	for name, mutate := range map[string]func(*State){
		"a question open":       func(s *State) { s.Choice = &Choice{Player: 0, Kind: ChoiceDiscard, Count: 1} },
		"the fight phase":       func(s *State) { s.Phase = PhaseFight },
		"a card waiting":        func(s *State) { s.Pending = &Pending{} },
		"the game over":         func(s *State) { s.Phase = PhaseOver },
		"a Fight being settled": func(s *State) { s.Attacking = &Attack{} },
	} {
		h, _ := load(scenarioJSON())
		mutate(&h.State)
		if _, _, err := h.Snapshot(); err != ErrSnapshotNotNow {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// positionOf is what a player could see of a game, in a form two games can be compared by: no uids, zones by card.
func positionOf(g *Game) string {
	type lane struct {
		Landscape string
		FaceDown  bool
		Frozen    bool
		Creature  string
		Building  string
	}
	type seat struct {
		HP, Burn         int
		Hero             string
		Hand, Deck, Disc []string
		Lanes            []lane
	}
	ids := func(l []Instance, sorted bool) []string {
		out := []string{}
		for _, in := range l {
			out = append(out, in.CardID)
		}
		if sorted {
			sort.Strings(out)
		}
		return out
	}
	var out struct {
		Active  PlayerID
		Actions int
		Seats   []seat
	}
	out.Active, out.Actions = g.State.Active, g.State.ActionsLeft
	for p := range g.State.Players {
		pl := &g.State.Players[p]
		s := seat{HP: pl.HP, Burn: pl.Burn, Hero: pl.Hero.CardID, Hand: ids(pl.Hand, true), Deck: ids(pl.Deck, false), Disc: ids(pl.Discard, true)}
		for i, l := range pl.Lanes {
			ln := lane{Landscape: string(l.Landscape), FaceDown: l.FaceDown, Frozen: l.Frozen}
			if c := l.Creature; c != nil {
				ln.Creature = fmt.Sprintf("%s d%d ex%v atk%d def%d burn%d tok%d gob%v under%v sh%v", c.CardID, c.Damage, c.Status != Ready,
					g.atk(pos{PlayerID(p), i}), g.def(pos{PlayerID(p), i}), c.Burn, c.Tokens, ids(c.Gobbled, true), ids(c.Under, true), c.Shielded)
			}
			if l.Building != nil {
				ln.Building = fmt.Sprintf("%s ex%v", l.Building.CardID, l.Building.Status != Ready)
			}
			s.Lanes = append(s.Lanes, ln)
		}
		out.Seats = append(out.Seats, s)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func warningCodes(g *Game) []string {
	var out []string
	for _, w := range g.Warnings() {
		out = append(out, w.Code)
	}
	return out
}

func TestAnOldCardIdLoadsWithAWarningAndStampsAreChecked(t *testing.T) {
	cat := scenarioCatalog()
	loadWith := func(doc string, cfg Config) *Game {
		t.Helper()
		s, err := DecodeScenario([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		g, err := NewFromScenario(cat, cfg, s)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	// an id the card used to have: loads, and says so once, however often it is used
	old := strings.ReplaceAll(scenarioJSON(), `"Grunt"`, `"OldGrunt"`)
	if _, err := load(old); err == nil {
		t.Fatal("an id nobody knows loaded without an alias")
	}
	g := loadWith(old, Config{Aliases: map[string]string{"OldGrunt": "Grunt"}})
	if codes := warningCodes(g); len(codes) != 1 || codes[0] != "scenario_alias" || g.State.Players[0].Hand[0].CardID != "Grunt" {
		t.Errorf("warnings %v, hand %v", codes, g.State.Players[0].Hand)
	}
	if w := g.Warnings()[0]; w.Params["old"] != "OldGrunt" || w.Params["card"] != "Grunt" {
		t.Errorf("params %v", w.Params)
	}
	// an alias that points nowhere is not followed
	if _, err := NewFromScenario(cat, Config{Aliases: map[string]string{"OldGrunt": "Gone"}}, func() *Scenario { s, _ := DecodeScenario([]byte(old)); return s }()); err == nil {
		t.Error("an alias to a missing card loaded")
	}

	// the card data a scenario was made with: a different version is a warning, never an error
	stamped := strings.Replace(scenarioJSON(), `"version":1,`, `"version":1,"data_version":"aaaaaaaaaaaa",`, 1)
	for name, c := range map[string]struct {
		doc  string
		cfg  Config
		want int
	}{
		"the same version":     {stamped, Config{DataVersion: "aaaaaaaaaaaa"}, 0},
		"another version":      {stamped, Config{DataVersion: "bbbbbbbbbbbb"}, 1},
		"no stamp":             {scenarioJSON(), Config{DataVersion: "bbbbbbbbbbbb"}, 0},
		"a server with no one": {stamped, Config{}, 0},
	} {
		if g := loadWith(c.doc, c.cfg); len(g.Warnings()) != c.want {
			t.Errorf("%s: %v", name, g.Warnings())
		}
	}
	if g := loadWith(stamped, Config{DataVersion: "bbbbbbbbbbbb"}); g.Warnings()[0].Code != "scenario_data_version" || g.Warnings()[0].Params["made"] != "aaaaaaaaaaaa" {
		t.Errorf("%+v", g.Warnings()[0])
	}
}

func TestFingerprintIsThePositionAndNotTheUids(t *testing.T) {
	a, _ := load(scenarioJSON())
	b, _ := load(scenarioJSON())
	b.State.NextUID += 50 // other uids, same position
	if a.Fingerprint() != b.Fingerprint() || len(a.Fingerprint()) != 12 {
		t.Errorf("%s %s", a.Fingerprint(), b.Fingerprint())
	}
	before := a.Fingerprint()
	for name, change := range map[string]func(*Game){
		"hp":         func(g *Game) { g.State.Players[1].HP-- },
		"damage":     func(g *Game) { g.State.Players[0].Lanes[0].Creature.Damage++ },
		"hand":       func(g *Game) { g.State.Players[0].Hand = g.State.Players[0].Hand[1:] },
		"deck order": func(g *Game) { d := g.State.Players[0].Deck; d[0], d[1] = d[1], d[0] },
		"actions":    func(g *Game) { g.State.ActionsLeft-- },
		"turn":       func(g *Game) { g.State.Active = 1 },
		"tokens":     func(g *Game) { g.State.Players[0].Lanes[0].Creature.Tokens++ },
	} {
		g, _ := load(scenarioJSON())
		change(g)
		if g.Fingerprint() == before {
			t.Errorf("a change of %s did not change the fingerprint", name)
		}
	}
}

func TestRecordingsSayWhenTheyMayNotReplayTheSame(t *testing.T) {
	cat := scenarioCatalog()
	cfg := Config{DataVersion: "now"}
	s, _ := DecodeScenario([]byte(scenarioJSON()))
	g, _ := NewFromScenario(cat, cfg, s)
	uid := g.uid(t, 0, "Grunt")
	log := []LogEntry{{Seat: 0, Action: &Action{Kind: ActPlayCard, Card: uid, Lane: 1}}}
	if err := g.ApplyEntry(log[0]); err != nil {
		t.Fatal(err)
	}
	rec := &Recording{Version: 1, DataVersion: "now", End: g.Fingerprint(), Scenario: json.RawMessage(scenarioJSON()), Log: log}

	if g2, _, err := rec.Play(cat, cfg); err != nil || len(g2.Warnings()) != 0 {
		t.Fatalf("a faithful replay: %v %v", err, g2.Warnings())
	}
	rec.End = "000000000000" // the rules changed: the log still applies, but ends elsewhere
	g2, _, err := rec.Play(cat, cfg)
	if err != nil || len(g2.Warnings()) != 1 || g2.Warnings()[0].Code != "recording_diverged" {
		t.Errorf("a replay that ends elsewhere: %v %v", err, g2.Warnings())
	}
	rec.End, rec.DataVersion = "", "then"
	if g3, _, _ := rec.Play(cat, cfg); len(g3.Warnings()) != 1 || g3.Warnings()[0].Code != "recording_data_version" {
		t.Errorf("other data: %v", g3.Warnings())
	}
	// an entry that no longer applies says it may be because the data changed
	rec.Log = append(rec.Log, LogEntry{Seat: 0, Action: &Action{Kind: ActPlayCard, Card: 9999}})
	_, _, err = rec.Play(cat, cfg)
	var re *ReplayError
	if !errors.As(err, &re) || !re.DataChanged || re.Index != 1 {
		t.Errorf("%v", err)
	}
	rec.DataVersion = "now"
	if _, _, err = rec.Play(cat, cfg); !errors.As(err, &re) || re.DataChanged {
		t.Errorf("with the same data it is not blamed on it: %v", err)
	}
}

func TestExhaustingByAnEffectIsNotFlooping(t *testing.T) {
	// the snapshot says how a Creature is exhausted, so a position written mid-game keeps it
	doc := strings.Replace(scenarioJSON(), `"damage":1,`, `"damage":1,"exhausted":true,"exhausted_by":"exhaust",`, 1)
	doc = strings.Replace(doc, `"exhausted":true,"exhausted":true`, `"exhausted":true`, 1)
	g, err := load(doc)
	if err != nil {
		t.Fatal(err)
	}
	c := g.State.Players[0].Lanes[0].Creature
	if c.Status != Exhausted {
		t.Fatalf("status %s", c.Status)
	}
	s, dropped, err := g.Snapshot()
	if err != nil || len(dropped) != 0 || s.Players[0].Lanes[0].Creature.ExhaustedBy != "exhaust" {
		t.Fatalf("snapshot: %v %v %+v", err, dropped, s.Players[0].Lanes[0].Creature)
	}
	raw, _ := json.Marshal(s)
	again, err := load(string(raw))
	if err != nil || again.State.Players[0].Lanes[0].Creature.Status != Exhausted {
		t.Errorf("written and read again: %v", err)
	}
	// it is exhausted (it cannot Fight) but not Flooped (nothing that counts Flooped Creatures counts it, and it can be replaced)
	if c.Status == Flooped || g.atk(pos{0, 0}) != 4+1+1 {
		t.Errorf("atk %d", g.atk(pos{0, 0}))
	}
}

func TestAScenarioSaysWhichTurnItIsSoAFloopCanBeTried(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	doc := func(turn string) string {
		return `{"version":1,"seed":1` + turn + `,"players":[
		 {"hero":"cake","deck_list":[{"card":"lumbercaddy"},{"card":"farmhouse"}],
		  "lanes":[{"landscape":"cornfield","creature":{"card":"lumbercaddy"}},{"landscape":"cornfield","building":{"card":"farmhouse"}},{"landscape":"cornfield"},{"landscape":"cornfield"}]},
		 {"hero":"finn","deck_list":[{"card":"wall-of-ears"}],"hand":["wall-of-ears"],"lanes":[{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]}]}`
	}
	build := func(turn string) *Game {
		s, err := DecodeScenario([]byte(doc(turn)))
		if err != nil {
			t.Fatal(err)
		}
		g, err := NewFromScenario(cat, Config{}, s)
		if err != nil {
			t.Fatalf("%s: %v", turn, err)
		}
		return g
	}
	floop := func(g *Game) bool {
		for _, a := range g.LegalActions(0) {
			if a.Kind == ActFloop {
				return true
			}
		}
		return false
	}
	if g := build(""); g.State.Turn != 1 || floop(g) {
		t.Errorf("on turn 1 (the default) nobody may Floop: turn %d", g.State.Turn)
	}
	for turn, first := range map[int]PlayerID{2: 1, 3: 0, 4: 1} {
		g := build(fmt.Sprintf(`,"turn":{"number":%d}`, turn))
		if g.State.Turn != turn || g.State.First != first || g.State.Active != 0 || !floop(g) {
			t.Errorf("turn %d: turn %d first %d active %d, a Floop is legal: %v", turn, g.State.Turn, g.State.First, g.State.Active, floop(g))
		}
	}
	refuses(t, "a negative turn", strings.Replace(scenarioJSON(), `"seed":7`, `"seed":7,"turn":{"number":-1}`, 1), "scenario_range", "turn.number")
	// a snapshot of a game on a later turn says which turn, and one on the first turn does not need to
	s3, _, err := build(`,"turn":{"number":3}`).Snapshot()
	if err != nil || s3.Turn == nil || s3.Turn.Number != 3 {
		t.Errorf("snapshot of turn 3: %v %+v", err, s3.Turn)
	}
	if s1, _, _ := build("").Snapshot(); s1.Turn != nil {
		t.Errorf("the first turn is the default and is left out: %+v", s1.Turn)
	}
}
