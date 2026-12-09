package engine

import (
	"testing"

	"cardwars/internal/card"
)

// A start-of-turn "may return to hand" offer (Grand Mummy) must survive another trigger asking a question first
// (Jinxed Parrotrooper's discard): answering is not "doing something else" (#169).
func TestOfferSurvivesAnsweringATurnStartChoice(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	sc := `{"version":1,"seed":1,"turn":{"number":3},"players":[
	 {"hero":"lemongrab","deck_list":[{"card":"grand-mummy"},{"card":"jinxed-parrotrooper"},{"card":"pony","count":3}],"hand":["pony"],
	  "lanes":[{"landscape":"sandy_lands"},{"landscape":"sandy_lands","creature":{"card":"grand-mummy","exhausted":true}},{"landscape":"sandy_lands","creature":{"card":"jinxed-parrotrooper","exhausted":true}},{"landscape":"sandy_lands"}]},
	 {"hero":"finn","deck_list":[{"card":"wall-of-ears","count":3}],"hand":[],"lanes":[{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]}]}`
	s, err := DecodeScenario([]byte(sc))
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewFromScenario(cat, Config{}, s)
	if err != nil {
		t.Fatal(err)
	}
	g.Apply(0, Action{Kind: ActEndMain})
	g.Apply(1, Action{Kind: ActEndMain})
	if g.State.Choice == nil {
		t.Fatal("the Parrotrooper should ask what to discard")
	}
	for _, a := range g.LegalActions(0) {
		if a.Kind == ActChoose {
			if _, err := g.Apply(0, a); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	offers := 0
	for _, a := range g.LegalActions(0) {
		if a.Kind == ActActivate && a.Offer && a.Lane == 1 {
			offers++
		}
	}
	if offers != 1 {
		t.Fatalf("Grand Mummy's offer after answering the discard: %d, want 1", offers)
	}
	// ...and doing anything else still lets it pass.
	g.Apply(0, Action{Kind: ActDraw})
	if n := len(g.State.Players[0].Lanes[1].Creature.Offered); n != 0 {
		t.Fatalf("the offer should lapse after another action, %d left", n)
	}
}
