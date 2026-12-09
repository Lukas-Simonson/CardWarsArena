package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

// Scenario cases: a card interaction written as a file in testdata/scenarios/. A case is a starting position (a
// scenario, see docs/scenario.md), the actions to take and what should be true afterwards, run with the real rules and
// the real card data. See docs/scenario-tests.md for how to write one.

// caseFile is one file. Everything is strict: an unknown field is an error, so a typo cannot silently pass.
type caseFile struct {
	Name     string          `json:"name"`
	Note     string          `json:"note,omitempty"`
	Scenario json.RawMessage `json:"scenario"`
	Steps    []caseStep      `json:"steps,omitempty"`
	Expect   *caseExpect     `json:"expect,omitempty"` // checked after the last step
}

// caseStep is one action by one seat. Cards are named by id (or name) instead of uid, and found in that seat's hand.
type caseStep struct {
	Seat        PlayerID    `json:"seat,omitempty"`
	Do          ActionKind  `json:"do"`
	Card        string      `json:"card,omitempty"` // the card to play or discard, from the seat's hand
	Lane        int         `json:"lane,omitempty"`
	Source      string      `json:"source,omitempty"`
	Index       int         `json:"index,omitempty"`
	Option      *int        `json:"option,omitempty"` // the answer to an open question: the id of one of its options
	Via         string      `json:"via,omitempty"`
	Offer       bool        `json:"offer,omitempty"`
	Targets     [][]caseRef `json:"targets,omitempty"`
	CostTargets [][]caseRef `json:"cost_targets,omitempty"`
	// Fails is the code the action must be refused with (nothing then changes), instead of being applied.
	Fails  string      `json:"fails,omitempty"`
	Note   string      `json:"note,omitempty"`
	Expect *caseExpect `json:"expect,omitempty"` // checked straight after this step
}

// caseRef names a target. A card in a pile is named by id, like a step's card.
type caseRef struct {
	Kind   string   `json:"kind"`
	Player PlayerID `json:"player,omitempty"`
	Lane   int      `json:"lane,omitempty"`
	Card   string   `json:"card,omitempty"`
}

// caseExpect is what must be true. Only what is written is checked.
type caseExpect struct {
	Phase       string           `json:"phase,omitempty"`
	Active      *PlayerID        `json:"active,omitempty"`
	ActionsLeft *int             `json:"actions_left,omitempty"`
	Winner      *PlayerID        `json:"winner,omitempty"`
	Question    *string          `json:"question,omitempty"` // the text key of the open question, or "" for none
	Players     []caseSeatExpect `json:"players,omitempty"`  // by seat; {} checks nothing of a seat
}

type caseSeatExpect struct {
	HP        *int             `json:"hp,omitempty"`
	Hand      *[]string        `json:"hand,omitempty"`     // card ids, in any order
	Playable  *[]string        `json:"playable,omitempty"` // the cards in the hand that have a legal play right now (card ids, in any order)
	Discard   *[]string        `json:"discard,omitempty"`
	DeckCount *int             `json:"deck_count,omitempty"`
	Lanes     []caseLaneExpect `json:"lanes,omitempty"` // by lane; {} checks nothing of a lane
}

type caseLaneExpect struct {
	Landscape string          `json:"landscape,omitempty"`
	Frozen    *bool           `json:"frozen,omitempty"`
	FaceDown  *bool           `json:"face_down,omitempty"`
	Creature  json.RawMessage `json:"creature,omitempty"` // null: no Creature here; or a caseCreature
	Building  json.RawMessage `json:"building,omitempty"` // null: no Building here; or a caseBuilding
	Extra     *[]string       `json:"extra,omitempty"`    // the extra Buildings Burly Lumberjack allows in the Lane (card ids, in any order)
}

// caseCreature: ATK and DEF are the current values, as the game works them out.
type caseCreature struct {
	Card      string    `json:"card,omitempty"`
	Damage    *int      `json:"damage,omitempty"`
	ATK       *int      `json:"atk,omitempty"`
	DEF       *int      `json:"def,omitempty"`
	Exhausted *bool     `json:"exhausted,omitempty"`
	Status    string    `json:"status,omitempty"` // ready, flooped, fought or exhausted: how it is exhausted, when that matters
	Burn      *int      `json:"burn,omitempty"`
	Tokens    *int      `json:"tokens,omitempty"`
	Gobbled   *[]string `json:"gobbled,omitempty"` // card ids underneath, in any order
}

type caseBuilding struct {
	Card      string `json:"card,omitempty"`
	Exhausted *bool  `json:"exhausted,omitempty"`
}

func strict(data []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

// diffs collects what does not match, each as "where: got X, want Y".
type diffs []string

func (d *diffs) add(where string, got, want any) {
	*d = append(*d, fmt.Sprintf("%s: got %v, want %v", where, got, want))
}

func (d *diffs) num(where string, got int, want *int) {
	if want != nil && got != *want {
		d.add(where, got, *want)
	}
}

func (d *diffs) flag(where string, got bool, want *bool) {
	if want != nil && got != *want {
		d.add(where, got, *want)
	}
}

// ids compares card ids as multisets: the order of a hand or a stack is not the point.
func (d *diffs) ids(where string, got []Instance, want *[]string) {
	if want == nil {
		return
	}
	g := make([]string, len(got))
	for i, in := range got {
		g[i] = in.CardID
	}
	w := slices.Clone(*want)
	sort.Strings(g)
	sort.Strings(w)
	if !slices.Equal(g, w) {
		d.add(where, g, w)
	}
}

func (d *diffs) text(where, got, want string) {
	if want != "" && got != want {
		d.add(where, got, want)
	}
}

// check compares the game with what a case expects.
func (c *caseExpect) check(g *Game, cat card.Catalog) diffs {
	var d diffs
	st := &g.State
	d.text("phase", string(st.Phase), c.Phase)
	if c.Active != nil && st.Active != *c.Active {
		d.add("active", st.Active, *c.Active)
	}
	if c.Winner != nil && (st.Phase != PhaseOver || st.Winner != *c.Winner) {
		d.add("winner", fmt.Sprintf("%s, winner %d", st.Phase, st.Winner), *c.Winner)
	}
	d.num("actions_left", st.ActionsLeft, c.ActionsLeft)
	if c.Question != nil {
		got := ""
		if q, _ := g.DescribeChoice(); q != nil {
			got = q.Text.Key
		}
		if got != *c.Question {
			d.add("question", fmt.Sprintf("%q", got), fmt.Sprintf("%q", *c.Question))
		}
	}
	for p, se := range c.Players {
		if p >= len(st.Players) {
			d.add(fmt.Sprintf("players[%d]", p), "no such seat", "a seat")
			continue
		}
		pl, path := &st.Players[p], fmt.Sprintf("players[%d]", p)
		d.num(path+".hp", pl.HP, se.HP)
		d.ids(path+".hand", pl.Hand, se.Hand)
		if se.Playable != nil {
			legal := map[int]bool{}
			for _, a := range g.LegalActions(PlayerID(p)) {
				if a.Kind == ActPlayCard {
					legal[a.Card] = true
				}
			}
			var can []Instance
			for _, in := range pl.Hand {
				if legal[in.UID] {
					can = append(can, in)
				}
			}
			d.ids(path+".playable", can, se.Playable)
		}
		d.ids(path+".discard", pl.Discard, se.Discard)
		d.num(path+".deck_count", len(pl.Deck), se.DeckCount)
		for i, le := range se.Lanes {
			if i >= NumLanes {
				d.add(fmt.Sprintf("%s.lanes[%d]", path, i), "no such lane", "a lane")
				continue
			}
			le.check(g, PlayerID(p), i, fmt.Sprintf("%s.lanes[%d]", path, i), &d)
		}
	}
	return d
}

func (le *caseLaneExpect) check(g *Game, p PlayerID, i int, path string, d *diffs) {
	l := &g.State.Players[p].Lanes[i]
	d.text(path+".landscape", string(l.Landscape), le.Landscape)
	d.flag(path+".frozen", l.Frozen, le.Frozen)
	d.flag(path+".face_down", l.FaceDown, le.FaceDown)
	if le.Extra != nil {
		extra := make([]Instance, len(l.Extra))
		for i, x := range l.Extra {
			extra[i] = x.Instance
		}
		d.ids(path+".extra", extra, le.Extra)
	}
	if raw := le.Creature; len(raw) > 0 {
		if string(raw) == "null" {
			if l.Creature != nil {
				d.add(path+".creature", l.Creature.CardID, "none")
			}
		} else if l.Creature == nil {
			d.add(path+".creature", "none", string(raw))
		} else {
			var want caseCreature
			if err := strict(raw, &want); err != nil {
				d.add(path+".creature", "an expectation that does not read", err)
				return
			}
			cr, at := l.Creature, pos{p, i}
			d.text(path+".creature.card", cr.CardID, want.Card)
			d.num(path+".creature.damage", cr.Damage, want.Damage)
			d.num(path+".creature.atk", g.atk(at), want.ATK)
			d.num(path+".creature.def", g.def(at), want.DEF)
			d.flag(path+".creature.exhausted", cr.Status != Ready, want.Exhausted)
			d.text(path+".creature.status", string(cr.Status), want.Status)
			d.num(path+".creature.burn", cr.Burn, want.Burn)
			d.num(path+".creature.tokens", cr.Tokens, want.Tokens)
			d.ids(path+".creature.gobbled", cr.Gobbled, want.Gobbled)
		}
	}
	if raw := le.Building; len(raw) > 0 {
		if string(raw) == "null" {
			if l.Building != nil {
				d.add(path+".building", l.Building.CardID, "none")
			}
		} else if l.Building == nil {
			d.add(path+".building", "none", string(raw))
		} else {
			var want caseBuilding
			if err := strict(raw, &want); err != nil {
				d.add(path+".building", "an expectation that does not read", err)
				return
			}
			d.text(path+".building.card", l.Building.CardID, want.Card)
			d.flag(path+".building.exhausted", l.Building.Status != Ready, want.Exhausted)
		}
	}
}

// action turns a step into the engine's action, finding its cards in the seat's hand and piles.
func (s *caseStep) action(g *Game, l *loader) (Action, error) {
	a := Action{Kind: s.Do, Lane: s.Lane, Source: s.Source, Index: s.Index, Option: s.Option, Via: s.Via, Offer: s.Offer}
	if s.Card != "" {
		uid, err := findIn(g.State.Players[s.Seat].Hand, l, s.Card)
		if err != nil {
			return a, fmt.Errorf("card %q: not in seat %d's hand", s.Card, s.Seat)
		}
		a.Card = uid
	}
	var err error
	if a.Targets, err = refs(g, l, s.Targets); err != nil {
		return a, err
	}
	a.CostTargets, err = refs(g, l, s.CostTargets)
	return a, err
}

// findIn is the uid of the first card in a pile that is ref (an id or a name).
func findIn(pile []Instance, l *loader, ref string) (int, error) {
	id, _ := l.resolve(ref)
	for _, in := range pile {
		if in.CardID == id {
			return in.UID, nil
		}
	}
	return 0, errors.New("not found")
}

func refs(g *Game, l *loader, in [][]caseRef) ([][]TargetRef, error) {
	var out [][]TargetRef
	for _, slot := range in {
		row := []TargetRef{}
		for _, r := range slot {
			t := TargetRef{Kind: r.Kind, Player: r.Player, Lane: r.Lane}
			if r.Card != "" && r.Kind == "building" {
				// an extra Building in the Lane (Burly Lumberjack), by its card id: the first of that name
				found := false
				for _, x := range g.State.Players[r.Player].Lanes[r.Lane].Extra {
					if id, _ := l.resolve(r.Card); x.CardID == id && !found {
						t.Card, found = x.UID, true
					}
				}
				if !found {
					return nil, fmt.Errorf("target building %q: not an extra Building in seat %d's lane %d", r.Card, r.Player, r.Lane+1)
				}
			} else if r.Card != "" {
				pl := &g.State.Players[r.Player]
				pile := pl.Hand
				if r.Kind == "discard_card" {
					pile = pl.Discard
				}
				uid, err := findIn(pile, l, r.Card)
				if err != nil {
					return nil, fmt.Errorf("target %s %q: not in seat %d's %s", r.Kind, r.Card, r.Player, strings.TrimSuffix(r.Kind, "_card"))
				}
				t.Card = uid
			}
			row = append(row, t)
		}
		out = append(out, row)
	}
	return out, nil
}

func (s *caseStep) String() string {
	what := string(s.Do)
	switch {
	case s.Card != "":
		what += " " + s.Card
	case s.Option != nil:
		what += fmt.Sprintf(" option %d", *s.Option)
	}
	return fmt.Sprintf("seat %d %s", s.Seat, what)
}

func TestScenarioCases(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("testdata/scenarios/*.json")
	if len(files) == 0 {
		t.Fatal("no scenario cases in testdata/scenarios")
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) { runCase(t, cat, file) })
	}
}

func runCase(t *testing.T, cat card.Catalog, file string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var cf caseFile
	if err := strict(data, &cf); err != nil {
		t.Fatalf("%s does not read: %v", file, err)
	}
	if cf.Name == "" {
		t.Fatalf("%s has no name", file)
	}
	sc, err := DecodeScenario(cf.Scenario)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	g, err := NewFromScenario(cat, Config{}, sc)
	if err != nil {
		t.Fatalf("%s: the starting position is refused: %v", file, err)
	}
	l := newLoader(g)
	for i := range cf.Steps {
		s := &cf.Steps[i]
		where := fmt.Sprintf("%s: step %d (%s)", file, i+1, s)
		a, err := s.action(g, l)
		if err != nil {
			t.Fatalf("%s: %v", where, err)
		}
		before := g.String()
		_, err = g.Apply(s.Seat, a)
		var pe *problem.Problem
		switch {
		case s.Fails != "" && err == nil:
			t.Fatalf("%s: should have been refused with %q, but it was applied", where, s.Fails)
		case s.Fails != "" && (!errors.As(err, &pe) || pe.Code != s.Fails):
			t.Fatalf("%s: refused with %v, want code %q", where, err, s.Fails)
		case s.Fails != "" && g.String() != before:
			t.Fatalf("%s: a refused action changed the game", where)
		case s.Fails == "" && err != nil:
			t.Fatalf("%s: %v", where, err)
		}
		if s.Expect != nil {
			if d := s.Expect.check(g, cat); len(d) > 0 {
				t.Errorf("%s: after it:\n  %s", where, strings.Join(d, "\n  "))
			}
		}
	}
	if cf.Expect != nil {
		if d := cf.Expect.check(g, cat); len(d) > 0 {
			t.Errorf("%s: at the end:\n  %s", file, strings.Join(d, "\n  "))
		}
	}
}

// The checks themselves must notice a difference, or a case could pass without testing anything.
func TestScenarioCaseExpectationsNoticeDifferences(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := DecodeScenario([]byte(`{"version":1,"players":[
	  {"deck_list":[{"card":"pony","count":2}],"hand":["pony"],"lanes":[{"landscape":"cornfield","creature":{"card":"pony","damage":1}},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]},
	  {"deck_list":[{"card":"pony"}],"lanes":[{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"},{"landscape":"cornfield"}]}]}`))
	game, err := NewFromScenario(cat, Config{}, s)
	if err != nil {
		t.Fatal(err)
	}
	ok := `{"phase":"main","actions_left":2,"question":"","players":[{"hp":25,"hand":["pony"],"deck_count":0,"lanes":[{"landscape":"cornfield","creature":{"card":"pony","damage":1,"atk":1,"def":5,"exhausted":false}},{"creature":null,"building":null}]},{}]}`
	wrong := `{"phase":"fight","actions_left":1,"question":"question.target","winner":1,"players":[{"hp":24,"hand":[],"deck_count":3,"lanes":[{"landscape":"icy_lands","creature":{"card":"wall-of-ears","damage":0,"atk":9,"def":1,"exhausted":true,"burn":1,"tokens":1,"gobbled":["pony"]}},{"creature":{"card":"pony"}}]}]}`
	var exp caseExpect
	if err := strict([]byte(ok), &exp); err != nil {
		t.Fatal(err)
	}
	if d := exp.check(game, cat); len(d) != 0 {
		t.Errorf("a true expectation was reported as different: %v", d)
	}
	exp = caseExpect{}
	if err := strict([]byte(wrong), &exp); err != nil {
		t.Fatal(err)
	}
	// phase, actions, question, winner, hp, hand, deck_count, landscape, 9 creature fields, and the empty lane
	if d := exp.check(game, cat); len(d) < 15 {
		t.Errorf("only %d differences noticed: %v", len(d), d)
	}
}
