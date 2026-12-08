package engine_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"testing"

	"cardwars/internal/card"
	"cardwars/internal/decks"
	"cardwars/internal/engine"
)

// seen is what a player could see of a game, one string per thing, so two games can be compared. It leaves out uids and
// the order of anything that is not ordered in play. A lane that a snapshot said it could not write exactly is left out,
// and so are ATK and DEF when it said the turn's tallies were not written (stats false).
func seen(g *engine.Game, skip map[string]bool, stats bool) []string {
	st := &g.State
	played := make([]string, len(st.Played))
	for i, pc := range st.Played {
		played[i] = fmt.Sprintf("%s/%v", pc.CardID, pc.Rainbow)
	}
	free := -1 // the cost of the free Creature, when there is one (the engine leaves the number behind when it is not set)
	if st.FreeCostSet {
		free = st.FreeCost
	}
	out := []string{
		fmt.Sprintf("turn %d first %d active %d actions %d", st.Turn, st.First, st.Active, st.ActionsLeft),
		fmt.Sprintf("turn spells %d played %v drawn %v entered %v returned %v discount %d free %d nocombat %v lifesteal %v leftburn %d",
			st.SpellsThisTurn, played, st.Drawn, st.Entered, st.Returned, st.CreatureDiscount, free, st.NoCombatDamage, st.Lifesteal, st.LeftBurn),
	}
	ids := func(l []engine.Instance, sorted bool) string {
		s := make([]string, len(l))
		for i, in := range l {
			s[i] = in.CardID
		}
		if sorted {
			sort.Strings(s)
		}
		return strings.Join(s, ",")
	}
	for p := range st.Players {
		pl := &st.Players[p]
		out = append(out, fmt.Sprintf("seat %d hp %d burn %d hero %s hand %s deck %s discard %s", p, pl.HP, pl.Burn, pl.Hero.CardID, ids(pl.Hand, true), ids(pl.Deck, false), ids(pl.Discard, true)))
		for i, l := range pl.Lanes {
			if skip[fmt.Sprintf("players[%d].lanes[%d]", p, i)] {
				continue
			}
			line := fmt.Sprintf("seat %d lane %d %s down %v frozen %v", p, i, l.Landscape, l.FaceDown, l.Frozen)
			if b := l.Building; b != nil {
				line += fmt.Sprintf(" building %s ex %v", b.CardID, b.Status != engine.Ready)
			}
			if c := l.Creature; c != nil {
				line += fmt.Sprintf(" creature %s dmg %d status %s burn %d tokens %d gobbled %s under %s shielded %v",
					c.CardID, c.Damage, c.Status, c.Burn, c.Tokens, ids(c.Gobbled, true), ids(c.Under, true), c.Shielded)
				if stats { // some cards' ATK or DEF depends on this turn's tallies, which a snapshot says it did not write
					line += fmt.Sprintf(" atk %d def %d", g.Attack(engine.PlayerID(p), i), g.Defense(engine.PlayerID(p), i))
				}
			}
			out = append(out, line)
		}
	}
	return out
}

// Whatever a random game has on the table, a snapshot of it loads to the same position, and where a snapshot could not
// write something exactly it says so (the lane is then left out of the comparison).
func TestSnapshotsOfRandomGamesLoadToTheSamePosition(t *testing.T) {
	cat, err := card.Load("../../data")
	if err != nil {
		t.Fatal(err)
	}
	var infos []decks.Info
	for _, d := range decks.Find(cat) {
		if d.Playable() {
			infos = append(infos, d)
		}
	}
	if len(infos) < 4 {
		t.Fatalf("only %d playable decks", len(infos))
	}
	seeds := 6
	if testing.Short() {
		seeds = 2
	}
	var checked, clean int
	effects := map[string]int{}
	notes := map[string]int{}
	for i, a := range infos {
		b := infos[(i+3)%len(infos)]
		for seed := uint64(1); seed <= uint64(seeds); seed++ {
			g, err := engine.NewGame(cat, engine.Config{Seed: seed*31 + uint64(i), First: engine.PlayerID(seed % 2)}, [2]engine.DeckSpec{a.Spec(), b.Spec()})
			if err != nil {
				t.Fatalf("%s vs %s: %v", a.Key(), b.Key(), err)
			}
			rng := rand.New(rand.NewPCG(seed, uint64(i)+1))
			for n := 0; n < 4000 && g.State.Phase != engine.PhaseOver; n++ {
				p := g.State.Active
				legal := g.LegalActions(p)
				if len(legal) == 0 {
					p = p.Opp()
					legal = g.LegalActions(p)
				}
				if len(legal) == 0 {
					t.Fatalf("no legal action in %s", g.State.Phase)
				}
				if _, err := g.Apply(p, legal[rng.IntN(len(legal))]); err != nil {
					t.Fatal(err)
				}
				if g.State.Phase != engine.PhaseMain || rng.IntN(5) != 0 {
					continue
				}
				s, dropped, err := g.Snapshot()
				if err == engine.ErrSnapshotNotNow {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(s)
				sc, err := engine.DecodeScenario(raw)
				if err != nil {
					t.Fatalf("%s vs %s, turn %d: the snapshot does not read: %v\n%s", a.Key(), b.Key(), g.State.Turn, err, raw)
				}
				loaded, err := engine.NewFromScenario(cat, engine.Config{SkipDeckRules: true}, sc)
				if err != nil {
					t.Fatalf("%s vs %s, turn %d: the snapshot is refused: %v\n%s", a.Key(), b.Key(), g.State.Turn, err, raw)
				}
				skip, stats := map[string]bool{}, true
				for _, d := range dropped {
					path, _ := d.Params["path"].(string)
					stats = stats && path != "turn"
					if k := strings.Index(path, ".lanes["); k >= 0 {
						skip[path[:strings.Index(path[k:], "]")+k+1]] = true
					}
					notes[strings.SplitN(d.Text, ": ", 2)[1]]++
				}
				want, got := seen(g, skip, stats), seen(loaded, skip, stats)
				if strings.Join(want, "\n") != strings.Join(got, "\n") {
					t.Fatalf("%s vs %s, turn %d: the snapshot loads to another position\nwas:\n%s\nloaded:\n%s\nsnapshot:\n%s", a.Key(), b.Key(), g.State.Turn, strings.Join(want, "\n"), strings.Join(got, "\n"), raw)
				}
				checked++
				if len(dropped) == 0 {
					clean++
				}
				for _, pl := range s.Players {
					for _, l := range pl.Lanes {
						if l.Creature != nil {
							for _, e := range l.Creature.Effects {
								var head struct{ Type string }
								_ = json.Unmarshal(e, &head)
								effects[head.Type]++
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d snapshots checked, %d with nothing left out; effects written: %v", checked, clean, effects)
	var kinds []string
	for k, n := range notes {
		kinds = append(kinds, fmt.Sprintf("%s (%d)", k, n))
	}
	sort.Strings(kinds)
	t.Logf("what snapshots said they left out: %v", kinds)
	if checked < 200 {
		t.Errorf("only %d snapshots checked: the test proves little", checked)
	}
	if clean*2 < checked {
		t.Errorf("only %d of %d snapshots were exact: too much is left out", clean, checked)
	}
	for _, e := range []string{"attack_token", "burn_token", "gobble"} {
		if effects[e] == 0 && !testing.Short() {
			t.Errorf("no snapshot carried %s: that part of the format is untested", e)
		}
	}
}
