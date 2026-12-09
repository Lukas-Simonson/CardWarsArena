package engine

import (
	"fmt"
	"math/rand/v2"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

const (
	MinDeckSize = 40
	MaxCopies   = 3
)

// DeckSpec is one player's deck: four Landscapes plus the draw deck.
type DeckSpec struct {
	Landscapes [NumLanes]card.Landscape
	Cards      []string // card ids, one entry per copy
	Hero       string   // the Hero's card id; empty for none (tests)
}

// Config describes a new game.
type Config struct {
	Seed  uint64
	First PlayerID // who takes the first turn
	// AllowUnimplemented lets decks include cards whose rules text the engine
	// cannot play yet. Their text is ignored. For simulation and tests only.
	AllowUnimplemented bool
	// SkipDeckRules disables the 40-card minimum and 3-copy limit (tests).
	SkipDeckRules bool
	// Aliases lets a scenario use the id a card used to have (see card.Aliases), and DataVersion is the version of the
	// card data this game runs on (card.Version), which scenarios and recordings are stamped with and checked against.
	// Both are only used to load scenarios and recordings.
	Aliases     card.Aliases
	DataVersion string
}

// Game is a game in progress. Mutate it only through Apply.
type Game struct {
	State State

	cat card.Catalog
	rng rand.PCG
	cfg Config

	// warnings are things a scenario or recording loaded with that are not wrong but worth saying (see Warnings).
	warnings []*problem.Problem

	milledCost   int // the cost of the card last milled, for Green Merman
	milledSpells int // how many Spells the last mill discarded (Skeletal Hand)
	heroDamage   int // damage a Creature just dealt to a player (Snakemint)
	destroyed    int // how many Creatures the last destroy_creature op destroyed (Cute Overload)
	// destroyedOwners are the owners of the Creatures the last destroy_creature op destroyed (Sacred Scythe).
	destroyedOwners []PlayerID
	// heroOnly makes the Fight about to be resolved hit the opposing player (Flameingo Ignisbeak).
	heroOnly bool
	// victim is the Creature a trigger is about, while it runs: the one damaged in a Fight, or burned.
	victim *pos
	// drawnCost is the cost of the card the last draw with reveal showed (Hot Wheel).
	drawnCost int
	// fromHand is set while a card played from its controller's hand is entering play (Valiant Armourdillo).
	fromHand    bool
	bouncedCost int // the cost of the Creatures the last bounce op returned (Quick Pick Me Up)
	removedCost int // the cost of the card the last remove_card op took out of the game (Blood Transfusion)
}

// newPCG is the generator for a seed: the same seed always gives the same shuffles.
func newPCG(seed uint64) *rand.PCG { return rand.NewPCG(seed, seed^0x9e3779b97f4a7c15) }

// NewGame validates the decks, shuffles, deals opening hands and returns a
// Game in the mulligan phase.
func NewGame(cat card.Catalog, cfg Config, decks [2]DeckSpec) (*Game, error) {
	g := &Game{cat: cat, cfg: cfg, rng: *newPCG(cfg.Seed)}
	for p := range decks {
		if err := g.checkDeck(decks[p]); err != nil {
			return nil, fmt.Errorf("player %d deck: %w", p, err)
		}
	}
	g.State = State{First: cfg.First, Active: cfg.First, Phase: PhaseMulligan}
	for p := range decks {
		pl := &g.State.Players[p]
		pl.HP = StartingHP
		if id := decks[p].Hero; id != "" {
			pl.Hero = g.newInstance(id, PlayerID(p))
		}
		for i, ls := range decks[p].Landscapes {
			pl.Lanes[i].Landscape = ls
		}
		for _, id := range decks[p].Cards {
			pl.Deck = append(pl.Deck, g.newInstance(id, PlayerID(p)))
		}
		g.shuffle(pl.Deck)
		g.draw(PlayerID(p), StartingHand)
	}
	return g, nil
}

func (g *Game) checkDeck(d DeckSpec) error {
	if d.Hero != "" {
		h, ok := g.cat[d.Hero]
		switch {
		case !ok:
			return problem.Newf("unknown_hero", "unknown Hero %q", []any{d.Hero}, "card", d.Hero)
		case h.Type != card.Hero:
			return problem.Newf("not_a_hero", "%s is not a Hero", []any{h.Name}, "card", d.Hero)
		case !g.cfg.AllowUnimplemented && !h.Implemented():
			return problem.Newf("unmodelled", "%s has rules text the engine does not implement yet", []any{h.Name}, "card", d.Hero)
		}
	}
	for _, ls := range d.Landscapes {
		if ls == "" || ls == card.Rainbow {
			return problem.Newf("invalid_landscape", "invalid Landscape %q", []any{ls}, "landscape", string(ls))
		}
	}
	if !g.cfg.SkipDeckRules && len(d.Cards) < MinDeckSize {
		return problem.Newf("deck_too_small", "%d cards, minimum is %d", []any{len(d.Cards), MinDeckSize}, "n", len(d.Cards), "min", MinDeckSize)
	}
	copies := map[string]int{}
	for _, id := range d.Cards {
		c, ok := g.cat[id]
		if !ok {
			return problem.Newf("unknown_card", "unknown card %q", []any{id}, "card", id)
		}
		if c.Type == card.Hero {
			return problem.Newf("hero_in_deck", "%s is a Hero and cannot be in the deck", []any{c.Name}, "card", id)
		}
		if !g.cfg.AllowUnimplemented && !c.Implemented() {
			return problem.Newf("unmodelled", "%s has rules text the engine does not implement yet", []any{c.Name}, "card", id)
		}
		copies[id]++
		if !g.cfg.SkipDeckRules && copies[id] > MaxCopies {
			return problem.Newf("too_many_copies", "more than %d copies of %s", []any{MaxCopies, c.Name}, "max", MaxCopies, "card", id)
		}
	}
	return nil
}

// Clone returns an independent copy, for AI search and what-if checks.
func (g *Game) Clone() *Game {
	c := *g
	for p := range c.State.Players {
		src := &g.State.Players[p]
		dst := &c.State.Players[p]
		dst.HeroFired = append([]int(nil), src.HeroFired...)
		dst.HeroUsed = append([]int(nil), src.HeroUsed...)
		dst.Deck = append([]Instance(nil), src.Deck...)
		dst.Hand = append([]Instance(nil), src.Hand...)
		dst.Discard = append([]Instance(nil), src.Discard...)
		dst.Removed = append([]Instance(nil), src.Removed...)
		for i := range src.Lanes {
			if cr := src.Lanes[i].Creature; cr != nil {
				v := *cr
				v.Fired = append([]int(nil), cr.Fired...)
				v.Offered = append([]Offer(nil), cr.Offered...)
				v.Under = append([]Instance(nil), cr.Under...)
				v.Flipped = append([]Spot(nil), cr.Flipped...)
				v.Gobbled = append([]Instance(nil), cr.Gobbled...)
				v.Used = append([]int(nil), cr.Used...)
				dst.Lanes[i].Creature = &v
			}
			if b := src.Lanes[i].Building; b != nil {
				v := *b
				v.Fired = append([]int(nil), b.Fired...)
				v.Offered = append([]Offer(nil), b.Offered...)
				dst.Lanes[i].Building = &v
			}
			dst.Lanes[i].Extra = nil
			for _, b := range src.Lanes[i].Extra {
				v := *b
				dst.Lanes[i].Extra = append(dst.Lanes[i].Extra, &v)
			}
		}
	}
	if g.State.Choice != nil {
		ch := *g.State.Choice
		ch.Revealed = append([]Instance(nil), ch.Revealed...)
		ch.Lanes = append([]int(nil), ch.Lanes...)
		ch.Targets = append([]TargetRef(nil), ch.Targets...)
		ch.Options = append([]int(nil), ch.Options...)
		c.State.Choice = &ch
	}
	c.State.Queue = append([]Choice(nil), g.State.Queue...)
	for i := range c.State.Queue {
		c.State.Queue[i].Revealed = append([]Instance(nil), c.State.Queue[i].Revealed...)
		c.State.Queue[i].Lanes = append([]int(nil), c.State.Queue[i].Lanes...)
		c.State.Queue[i].Targets = append([]TargetRef(nil), c.State.Queue[i].Targets...)
		c.State.Queue[i].Options = append([]int(nil), c.State.Queue[i].Options...)
	}
	if g.State.Attacking != nil {
		at := *g.State.Attacking
		c.State.Attacking = &at
	}
	c.victim = nil
	c.destroyedOwners = append([]PlayerID(nil), g.destroyedOwners...)
	c.State.Played = append([]PlayedCard(nil), g.State.Played...)
	c.State.RainbowHand = append([]int(nil), g.State.RainbowHand...)
	return &c
}

// Card returns the catalog entry for an instance.
func (g *Game) Card(i Instance) *card.Card { return g.cat[i.CardID] }

func (g *Game) newInstance(id string, owner PlayerID) Instance {
	g.State.NextUID++
	return Instance{UID: g.State.NextUID, CardID: id, Owner: owner}
}

func (g *Game) shuffle(s []Instance) {
	rand.New(&g.rng).Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
}

// draw moves up to n cards from the top of p's deck to their hand and returns
// how many were drawn. An empty deck is not a loss.
func (g *Game) draw(p PlayerID, n int) []Instance {
	pl := &g.State.Players[p]
	if n > len(pl.Deck) {
		n = len(pl.Deck)
	}
	drawn := append([]Instance(nil), pl.Deck[:n]...)
	pl.Deck = pl.Deck[n:]
	pl.Hand = append(pl.Hand, drawn...)
	g.State.Drawn[p] += n
	return drawn
}

// Apply performs a player's action and returns what happened. The action is
// fully validated first, so an error leaves the game untouched.
func (g *Game) Apply(p PlayerID, a Action) ([]Event, error) {
	if err := g.Validate(p, a); err != nil {
		return nil, err
	}
	a, _ = g.resolveOption(p, a) // validated above
	// Anything else the player does lets the offers pass, except answering a question: that is still the start of
	// the turn (another trigger asked first), and the offers are waiting behind it.
	if !g.usesOffer(p, a) && a.Kind != ActChoose {
		g.clearOffers()
	}
	var ev []Event
	switch a.Kind {
	case ActKeepHand:
		g.State.Players[p].Kept = true
		ev = append(ev, Event{Kind: EvKeepHand, Player: p})
	case ActMulligan:
		ev = append(ev, g.mulligan(p)...)
	case ActPlayCard:
		ev = append(ev, g.doPlay(p, a)...)
	case ActDraw:
		ev = append(ev, g.doDraw(p)...)
	case ActEndMain:
		ev = append(ev, g.doEndMain(p)...)
	case ActAttack:
		ev = append(ev, g.doAttack(p, a)...)
	case ActFloop, ActActivate:
		ev = append(ev, g.doAbility(p, a)...)
	case ActPlayPending:
		ev = append(ev, g.doPending(p, a)...)
	case ActChoose:
		ev = append(ev, g.doChoice(p, a)...)
	case ActThaw:
		ev = append(ev, g.doThaw(p, a)...)
	}
	// State-based rules hold after every action, not just after combat.
	ev = append(ev, g.settle()...)
	// The Fight phase ends once nothing is left to Fight. A decision that was waiting (burning a Creature that was
	// the last one ready) may only have settled that now.
	if g.State.Phase == PhaseFight && g.State.Choice == nil && g.State.Pending == nil && g.State.Attacking == nil && !g.hasAttacker(g.State.Active) {
		ev = append(ev, g.endTurn(g.State.Active)...)
		ev = append(ev, g.settle()...)
	}
	if g.State.Phase == PhaseMulligan && g.State.Players[0].Kept && g.State.Players[1].Kept {
		ev = append(ev, g.startTurn(g.State.First)...)
	}
	return ev, nil
}

// Validate reports why p may not perform a, or nil if it is legal right now.
func (g *Game) Validate(p PlayerID, a Action) error {
	a, err := g.resolveOption(p, a)
	if err != nil {
		return err
	}
	st := &g.State
	if st.Phase == PhaseOver {
		return ErrGameOver
	}
	if p != 0 && p != 1 {
		return ErrNotYourTurn
	}
	if st.Choice != nil {
		if a.Kind != ActChoose {
			return ErrChoice
		}
		return g.validateChoice(p, a)
	}
	if a.Kind == ActChoose {
		return ErrNoChoice
	}
	if st.Pending != nil && a.Kind != ActPlayPending {
		return ErrPending
	}
	switch a.Kind {
	case ActKeepHand, ActMulligan:
		if st.Phase != PhaseMulligan {
			return ErrWrongPhase
		}
		pl := &st.Players[p]
		if pl.Kept {
			return ErrAlreadyDecided
		}
		if a.Kind == ActMulligan && pl.Mulliganed {
			return ErrNoMulligan
		}
		return nil
	case ActPlayCard:
		return g.validatePlay(p, a)
	case ActDraw:
		return g.validateDraw(p)
	case ActEndMain:
		return g.validateEndMain(p)
	case ActAttack:
		return g.validateAttack(p, a)
	case ActFloop, ActActivate:
		return g.validateAbility(p, a)
	case ActPlayPending:
		return g.validatePending(p, a)
	case ActThaw:
		return g.validateThaw(p, a)
	}
	return ErrUnknownAction
}

// mulligan returns p's hand to the deck, reshuffles all cards, and draws a new
// hand of five. It can be done once, and ends the player's decision.
func (g *Game) mulligan(p PlayerID) []Event {
	pl := &g.State.Players[p]
	pl.Deck = append(pl.Deck, pl.Hand...)
	pl.Hand = nil
	g.shuffle(pl.Deck)
	g.draw(p, StartingHand)
	pl.Mulliganed = true
	pl.Kept = true
	return []Event{{Kind: EvMulligan, Player: p}}
}

// startTurn begins p's turn: Ready all cards, draw a card, receive 2 Actions.
func (g *Game) startTurn(p PlayerID) []Event {
	st := &g.State
	g.clearOffers()
	st.Drawn = [2]int{}
	st.Turn++
	st.Active = p
	st.Phase = PhaseMain
	st.ActionsLeft = ActionsPerTurn
	pl := &st.Players[p]
	for i := range pl.Lanes {
		if c := pl.Lanes[i].Creature; c != nil {
			if !hasRestrict(g.effectsOf(c), card.RestrictNoReady) {
				c.Status = Ready // Fatigued Librarian stays exhausted until it changes Lanes
			}
			c.Shielded = false // "until the start of your next turn"
		}
		if b := pl.Lanes[i].Building; b != nil {
			b.Status = Ready
		}
	}
	ev := []Event{{Kind: EvTurnStart, Player: p}}
	ev = append(ev, g.restoreLanes(p)...)
	ev = append(ev, g.burnDamage(p)...)
	for _, c := range g.draw(p, 1) {
		ev = append(ev, Event{Kind: EvDraw, Player: p, Card: c.UID})
	}
	return append(ev, g.fireTurnStart(p)...)
}

// Awaiting lists the players who must make a decision now: both undecided
// players during the mulligan phase, otherwise the active player. It is empty
// when the game is over.
func (g *Game) Awaiting() []PlayerID {
	st := &g.State
	switch {
	case st.Phase == PhaseOver:
		return nil
	case st.Choice != nil:
		return []PlayerID{st.Choice.Player}
	case st.Phase == PhaseMulligan:
		var out []PlayerID
		for p := PlayerID(0); p < 2; p++ {
			if !st.Players[p].Kept {
				out = append(out, p)
			}
		}
		return out
	}
	return []PlayerID{st.Active}
}
