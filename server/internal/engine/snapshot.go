package engine

import (
	"encoding/json"
	"fmt"
	"sort"

	"cardwars/internal/problem"
)

// ErrSnapshotNotNow is a position asked for when the game is not at a clean point.
var ErrSnapshotNotNow = problem.New("snapshot_not_now", "a position can only be written in the main phase, with no question open, no card waiting to be played and no Fight being settled")

// Snapshot writes the game as it is now as a new scenario: what a regression case or a bug report starts from. It is
// the inverse of NewFromScenario, but not exact: a scenario has no place for what only matters within a turn (this
// turn's temporary bonuses, triggers already fired, offers) or for a few rare cross-turn states, so those are left out
// and listed in the second result, each with its path ("snapshot_dropped", params.path). Whatever a player can see of
// the position (cards in every zone and their order in the deck, Landscapes, damage, tokens, exhausted, the Actions
// left, whose turn) is written, and a property test checks that loading the result gives the same position.
//
// It only works at a clean point (ErrSnapshotNotNow otherwise). Both seats' hands and the deck order are written, so
// it is for a sandbox, where both seats are one person. The seed is the game's, so the shuffles that come after are
// not the ones the original game would have had; the position, not the future, is what is kept.
func (g *Game) Snapshot() (*Scenario, []*problem.Problem, error) {
	st := &g.State
	if st.Phase != PhaseMain || st.Choice != nil || len(st.Queue) > 0 || st.Pending != nil || st.Attacking != nil {
		return nil, nil, ErrSnapshotNotNow
	}
	var dropped []*problem.Problem
	drop := func(path, format string, args ...any) {
		dropped = append(dropped, problem.New("snapshot_dropped", path+": "+fmt.Sprintf(format, args...), "path", path))
	}
	actions := st.ActionsLeft
	if actions > maxActions {
		drop("actions", "%d Actions left is more than a scenario can say: written as %d", actions, maxActions)
		actions = maxActions
	}
	s := &Scenario{Version: ScenarioVersion, DataVersion: g.cfg.DataVersion, Seed: g.cfg.Seed, Active: st.Active, Actions: &actions}
	for p := range st.Players {
		s.Players = append(s.Players, g.snapshotSeat(PlayerID(p), fmt.Sprintf("players[%d]", p), drop))
	}

	// This turn's tallies and effects so far.
	t := ScenarioTurn{Spells: st.SpellsThisTurn, Played: st.Played, Drawn: st.Drawn, Entered: st.Entered, Returned: st.Returned,
		CreatureDiscount: st.CreatureDiscount, NoCombatDamage: st.NoCombatDamage, Lifesteal: st.Lifesteal, LeftBurn: st.LeftBurn}
	if st.FreeCostSet {
		c := st.FreeCost
		t.FreeCost = &c
	}
	if len(t.Played) > 200 {
		drop("turn.played", "%d cards played this turn is more than a scenario can say: the first 200 are written", len(t.Played))
		t.Played = t.Played[:200]
	}
	if st.Turn > 1 {
		t.Number = st.Turn // 1 is the default, so only a later turn is written
	}
	if !equalTurn(t, ScenarioTurn{}) {
		s.Turn = &t
	}
	if len(st.RainbowHand) > 0 {
		drop("turn", "the cards in a hand that are Rainbow this turn are not written")
	}
	return s, dropped, nil
}

// snapshotSeat writes one seat: every card it owns in every zone becomes a copy in the deck list, so the zones add up.
func (g *Game) snapshotSeat(p PlayerID, path string, drop func(path, format string, args ...any)) ScenarioSeat {
	pl := &g.State.Players[p]
	seat := ScenarioSeat{Hero: pl.Hero.CardID, HP: pl.HP, Burn: pl.Burn}
	counts := map[string]int{}
	take := func(in Instance, where string) string {
		if in.Owner != p {
			drop(where, "%s belongs to seat %d's deck and is written as seat %d's", g.Card(in).Name, in.Owner, p)
		}
		counts[in.CardID]++
		return in.CardID
	}
	ids := func(list []Instance, where string) []string {
		out := make([]string, 0, len(list))
		for i, in := range list {
			out = append(out, take(in, fmt.Sprintf("%s[%d]", where, i)))
		}
		return out
	}
	seat.Hand = ids(pl.Hand, path+".hand")
	deck := ids(pl.Deck, path+".deck")
	seat.Deck = &deck
	seat.Discard = ids(pl.Discard, path+".discard")

	if len(pl.HeroFired) > 0 {
		drop(path+".hero", "the Hero ability used this turn is not written")
	}
	if len(pl.HeroUsed) > 0 {
		drop(path+".hero", "the Hero ability used once a game is not written: it can be used again")
	}

	for i := range pl.Lanes {
		l := &pl.Lanes[i]
		lp := fmt.Sprintf("%s.lanes[%d]", path, i)
		lane := ScenarioLane{Landscape: l.Landscape, FaceDown: l.FaceDown, Frozen: l.Frozen}
		if l.FlipBack != 0 || l.TypeBack != 0 || l.WasType != "" {
			drop(lp, "the Landscape goes back at the start of a turn: that is not written, so it stays as it is")
		}
		if l.ReplaceDiscount != 0 {
			drop(lp, "a discount on replacing the Creature here this turn is not written")
		}
		if len(l.Extra) > 0 {
			drop(lp, "%d more Buildings in this Lane are not written", len(l.Extra))
		}
		if b := l.Building; b != nil {
			if len(b.Fired) > 0 || len(b.Offered) > 0 {
				drop(lp+".building", "what it has done or offers this turn is not written")
			}
			lane.Building = &ScenarioBuilding{Card: take(b.Instance, lp+".building"), Exhausted: b.Status != Ready}
		}
		if c := l.Creature; c != nil {
			lane.Creature = g.snapshotCreature(c, lp+".creature", take, drop)
		}
		seat.Lanes = append(seat.Lanes, lane)
	}

	var list []string
	for id := range counts {
		list = append(list, id)
	}
	sort.Strings(list)
	for _, id := range list {
		seat.DeckList = append(seat.DeckList, ScenarioCopies{Card: id, Count: counts[id]})
	}
	return seat
}

// snapshotCreature writes a Creature in play, as its card, damage, exhaustion and the effects a scenario knows.
func (g *Game) snapshotCreature(c *Creature, path string, take func(Instance, string) string, drop func(path, format string, args ...any)) *ScenarioCreature {
	out := &ScenarioCreature{Card: take(c.Instance, path+".card"), Damage: c.Damage, Exhausted: c.Status != Ready}
	switch c.Status {
	case Fought:
		out.ExhaustedBy = "fight"
	case Exhausted:
		out.ExhaustedBy = "exhaust"
	}
	effect := func(e any) {
		raw, _ := json.Marshal(e)
		out.Effects = append(out.Effects, raw)
	}
	cards := func(list []Instance, what string) []string {
		ids := make([]string, 0, len(list))
		for i, in := range list {
			ids = append(ids, take(in, fmt.Sprintf("%s.%s[%d]", path, what, i)))
		}
		return ids
	}
	if c.Burn > 0 {
		effect(burnTokens{Type: "burn_token", Count: c.Burn})
	}
	if c.Tokens > 0 {
		effect(attackTokens{Type: "attack_token", Count: c.Tokens})
	}
	if len(c.Gobbled) > 0 {
		effect(gobbled{Type: "gobble", Cards: cards(c.Gobbled, "gobbled")})
	}
	if len(c.Under) > 0 {
		effect(underneath{Type: "under", Cards: cards(c.Under, "under")})
	}
	if c.PermATK != 0 || c.PermDEF != 0 {
		effect(statMod{Type: "stat_mod", ATK: c.PermATK, DEF: c.PermDEF})
	}
	if c.Shielded {
		effect(shielded{Type: "shielded"})
	}
	for _, what := range []struct {
		on   bool
		text string
	}{
		{c.TempATK != 0 || c.TempDEF != 0, "its ATK and DEF bonuses for this turn"},
		{c.ChangedLanes, "that it changed Lanes this turn"},
		{c.Silenced || c.Lent != "", "that it has lost its abilities this turn"},
		{c.Borrowed, "that it is borrowed until the end of the turn"},
		{len(c.Offered) > 0, "the abilities it offers"},
		{c.Rainbow, "that it is Rainbow this turn"},
		{len(c.Flipped) > 0, "the Landscapes it turned face down"},
		{len(c.Fired) > 0 || len(c.Used) > 0, "the triggers it has already used"},
		{c.Rage, "that it will draw a card if it defeats a Creature"},
	} {
		if what.on {
			drop(path, "%s is not written", what.text)
		}
	}
	return out
}

// equalTurn reports whether two turns say the same (ScenarioTurn has a slice and a pointer, so it is not comparable with ==).
func equalTurn(a, b ScenarioTurn) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
