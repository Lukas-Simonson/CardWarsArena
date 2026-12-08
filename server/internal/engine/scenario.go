package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

// A Scenario is a position to start a game from, written as JSON: both seats' decks, hands, Lanes and Creatures, and
// whose turn it is. NewFromScenario turns it into a Game, or refuses it whole and says where it is wrong. The format
// is documented in docs/scenario.md; the decisions behind it are on issue #40.
//
// It is built to grow: a Creature is its card, its damage and whether it is exhausted, plus a list of typed effects
// (burn tokens, attack tokens, Gobbled cards...). A new mechanic is one more effect type, and every older scenario
// keeps loading.

// ScenarioVersion is the version of the format. It changes only when something is renamed or removed.
const ScenarioVersion = 1

// MaxScenarioBytes is the largest scenario DecodeScenario accepts.
const MaxScenarioBytes = 256 << 10

const (
	maxScenarioProblems = 20  // a refused scenario lists this many problems at most
	maxDeckList         = 200 // cards in one seat's deck list
	maxHP               = 999
	maxActions          = 20
	maxTokens           = 99
	maxStatMod          = 50
)

// Scenario is the document. Fields are strict: an unknown one is refused, so a typo is not silently ignored.
type Scenario struct {
	Version int `json:"version"`
	// DataVersion is the version of the card data the scenario was made with (card.Version). Loading it under other data
	// is a warning, not an error: the cards may behave differently. Omitted, it is not checked.
	DataVersion string `json:"data_version,omitempty"`
	Seed        uint64 `json:"seed,omitempty"` // shuffles and anything else random: the same scenario gives the same game
	// Active is the seat whose turn it is (0 or 1). The game starts in the main phase of that turn, with no draw or
	// start-of-turn effect run: what the scenario says is what is on the table.
	Active PlayerID `json:"active,omitempty"`
	// Actions is how many Actions the active seat has left. Omitted, it is the usual 2.
	Actions *int           `json:"actions,omitempty"`
	Players []ScenarioSeat `json:"players"` // exactly two
	// Turn is what has happened so far this turn, for a position written mid-turn: some cards care (+3 ATK if you played
	// a Rainbow card this turn). Omitted, nothing has: the start of the turn.
	Turn *ScenarioTurn   `json:"turn,omitempty"`
	Goal json.RawMessage `json:"goal,omitempty"` // reserved for puzzles; ignored for now
}

// ScenarioTurn is this turn's tallies and effects so far. Every field is what the engine counts as the turn goes; a scenario
// that does not say starts the turn with none of them.
type ScenarioTurn struct {
	// Number is which turn of the game it is (1 is the first turn, when the first player may not Floop or Fight). Omitted: 1. A position
	// where a Floop or a Fight is to be tried needs 2 or more.
	Number           int              `json:"number,omitempty"`
	Spells           int              `json:"spells,omitempty"`            // Spells the active seat has played
	Played           []PlayedCard     `json:"played,omitempty"`            // cards the active seat has played, in order
	Drawn            [2]int           `json:"drawn,omitempty"`             // cards each seat has drawn
	Entered          [2][NumLanes]int `json:"entered,omitempty"`           // Creatures that entered play, by seat and Lane
	Returned         [2]int           `json:"returned,omitempty"`          // Creatures each seat returned to their hand
	CreatureDiscount int              `json:"creature_discount,omitempty"` // Actions the next Creature costs less
	FreeCost         *int             `json:"free_cost,omitempty"`         // the cost of the next Creature that is free
	NoCombatDamage   [2]bool          `json:"no_combat_damage,omitempty"`  // a seat's Creatures take no combat damage
	Lifesteal        [2]bool          `json:"lifesteal,omitempty"`         // a seat's Creatures heal what they deal
	LeftBurn         int              `json:"left_burn,omitempty"`         // the burn tokens of the burning Creature that last left play
}

// ScenarioSeat is one player's side of the position.
type ScenarioSeat struct {
	Hero string `json:"hero,omitempty"`
	HP   int    `json:"hp,omitempty"` // omitted: 25
	// Burn is the burn tokens on the player: that much damage at the start of each of their turns.
	Burn int `json:"burn,omitempty"`
	// DeckList is the whole deck. Every card in every zone must come from it, and (with a given Deck) add up to it.
	DeckList []ScenarioCopies `json:"deck_list"`
	Hand     []string         `json:"hand,omitempty"`
	// Deck is the draw pile, top first. Omitted, it is filled with what is left of the deck list, shuffled by the seed.
	Deck *[]string `json:"deck,omitempty"`
	// Discard is the discard pile. Omitted, it is empty.
	Discard []string       `json:"discard,omitempty"`
	Lanes   []ScenarioLane `json:"lanes"` // exactly four
}

// ScenarioCopies is a card and how many copies of it (omitted: 1).
type ScenarioCopies struct {
	Card  string `json:"card"`
	Count int    `json:"count,omitempty"`
}

// ScenarioLane is one Lane of a seat.
type ScenarioLane struct {
	Landscape card.Landscape    `json:"landscape"`
	FaceDown  bool              `json:"face_down,omitempty"`
	Frozen    bool              `json:"frozen,omitempty"`
	Creature  *ScenarioCreature `json:"creature,omitempty"`
	Building  *ScenarioBuilding `json:"building,omitempty"`
}

// ScenarioCreature is a Creature in play. Its ATK and DEF are never stored: they are worked out from the card.
type ScenarioCreature struct {
	Card   string `json:"card"`
	Damage int    `json:"damage,omitempty"`
	// Exhausted means it is not Ready. It is Flooped unless ExhaustedBy says how: "floop" (the default), "fight" (it Fought)
	// or "exhaust" (an effect exhausted it, as Deforestation does), because a few cards care which.
	Exhausted   bool              `json:"exhausted,omitempty"`
	ExhaustedBy string            `json:"exhausted_by,omitempty"`
	Effects     []json.RawMessage `json:"effects,omitempty"` // { "type": "...", ... }, see creatureEffects
}

// ScenarioBuilding is a Building in play.
type ScenarioBuilding struct {
	Card      string `json:"card"`
	Exhausted bool   `json:"exhausted,omitempty"` // a Building can only be Flooped
}

// ScenarioError is a scenario that was refused: every problem found, each with the path to it in the document.
type ScenarioError struct{ Problems []*problem.Problem }

func (e *ScenarioError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Text
	}
	return "scenario refused: " + strings.Join(parts, "; ")
}

// DecodeScenario reads a scenario from JSON, strictly: unknown fields, trailing data and anything over
// MaxScenarioBytes are refused. It does not check that the position is legal; NewFromScenario does.
func DecodeScenario(data []byte) (*Scenario, error) {
	if len(data) > MaxScenarioBytes {
		return nil, &ScenarioError{[]*problem.Problem{problem.Newf("scenario_too_big", "the scenario is %d bytes; the most is %d", []any{len(data), MaxScenarioBytes}, "n", len(data), "max", MaxScenarioBytes)}}
	}
	var s Scenario
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	err := d.Decode(&s)
	if err == nil {
		if _, more := d.Token(); more != io.EOF {
			err = fmt.Errorf("more than one JSON document")
		}
	}
	if err != nil {
		return nil, &ScenarioError{[]*problem.Problem{problem.Newf("scenario_bad_json", "the scenario is not valid: %v", []any{err}, "detail", err.Error())}}
	}
	return &s, nil
}

// ---- effects on a Creature: one type each, found by name

// creatureEffect is one entry of a Creature's `effects`. check reports what is wrong with it (at path) and apply puts
// it on the Creature (a refused scenario is thrown away, so apply need not undo anything). A new mechanic is a new type here.
type creatureEffect interface {
	check(l *loader, path string, host *ScenarioCreature, seat PlayerID)
	apply(l *loader, cr *Creature, seat PlayerID)
}

var creatureEffects = map[string]func() creatureEffect{
	"burn_token":   func() creatureEffect { return &burnTokens{} },
	"attack_token": func() creatureEffect { return &attackTokens{} },
	"gobble":       func() creatureEffect { return &gobbled{} },
	"stat_mod":     func() creatureEffect { return &statMod{} },
	"under":        func() creatureEffect { return &underneath{} },
	"shielded":     func() creatureEffect { return &shielded{} },
}

func effectTypes() string {
	var names []string
	for n := range creatureEffects {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// burnTokens puts burn tokens on the Creature.
type burnTokens struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

func (e *burnTokens) check(l *loader, path string, _ *ScenarioCreature, _ PlayerID) {
	l.count(path+".count", e.Count, 1, maxTokens)
}
func (e *burnTokens) apply(_ *loader, cr *Creature, _ PlayerID) { cr.Burn = e.Count }

// attackTokens puts attack tokens (+1 ATK each) on the Creature.
type attackTokens struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

func (e *attackTokens) check(l *loader, path string, _ *ScenarioCreature, _ PlayerID) {
	l.count(path+".count", e.Count, 1, maxTokens)
}
func (e *attackTokens) apply(_ *loader, cr *Creature, _ PlayerID) { cr.Tokens = e.Count }

// gobbled puts Gobble Creatures underneath it: it has their ATK and DEF as well as its own.
type gobbled struct {
	Type  string   `json:"type"`
	Cards []string `json:"cards"`
	ids   []string
}

func (e *gobbled) check(l *loader, path string, _ *ScenarioCreature, seat PlayerID) {
	if len(e.Cards) == 0 {
		l.bad(path+".cards", "scenario_empty", "gobble needs at least one card")
	}
	e.ids = nil
	for i, ref := range e.Cards {
		p := fmt.Sprintf("%s.cards[%d]", path, i)
		id, c := l.place(seat, ref, p, card.Creature)
		if c != nil && c.Feat != card.Gobble {
			l.bad(p, "scenario_not_gobble", "%s does not have Gobble, so it cannot be underneath another Creature", c.Name, "card", id)
		}
		e.ids = append(e.ids, id)
	}
}
func (e *gobbled) apply(l *loader, cr *Creature, seat PlayerID) {
	for _, id := range e.ids {
		cr.Gobbled = append(cr.Gobbled, l.g.newInstance(id, seat))
	}
}

// underneath puts Creatures underneath it (Carmel Camel): they are discarded when it leaves play.
type underneath struct {
	Type  string   `json:"type"`
	Cards []string `json:"cards"`
	ids   []string
}

func (e *underneath) check(l *loader, path string, _ *ScenarioCreature, seat PlayerID) {
	if len(e.Cards) == 0 {
		l.bad(path+".cards", "scenario_empty", "under needs at least one card")
	}
	e.ids = nil
	for i, ref := range e.Cards {
		id, _ := l.place(seat, ref, fmt.Sprintf("%s.cards[%d]", path, i), card.Creature)
		e.ids = append(e.ids, id)
	}
}
func (e *underneath) apply(l *loader, cr *Creature, seat PlayerID) {
	for _, id := range e.ids {
		cr.Under = append(cr.Under, l.g.newInstance(id, seat))
	}
}

// shielded means it cannot be targeted by the opponent or attacked until its controller's next turn starts.
type shielded struct {
	Type string `json:"type"`
}

func (e *shielded) check(*loader, string, *ScenarioCreature, PlayerID) {}
func (e *shielded) apply(_ *loader, cr *Creature, _ PlayerID)          { cr.Shielded = true }

// statMod is a bonus (or penalty) to ATK and DEF that lasts while the Creature is in play.
type statMod struct {
	Type string `json:"type"`
	ATK  int    `json:"atk,omitempty"`
	DEF  int    `json:"def,omitempty"`
}

func (e *statMod) check(l *loader, path string, _ *ScenarioCreature, _ PlayerID) {
	l.count(path+".atk", e.ATK, -maxStatMod, maxStatMod)
	l.count(path+".def", e.DEF, -maxStatMod, maxStatMod)
	if e.ATK == 0 && e.DEF == 0 {
		l.bad(path, "scenario_empty", "stat_mod changes neither atk nor def")
	}
}
func (e *statMod) apply(_ *loader, cr *Creature, _ PlayerID) { cr.PermATK, cr.PermDEF = e.ATK, e.DEF }

// ---- the loader

// loader is one NewFromScenario run: the problems found so far and what each seat has used of its deck list.
type loader struct {
	g       *Game
	errs    []*problem.Problem
	byName  map[string][]string // lower-case card name -> ids
	listed  [2]map[string]int   // the deck list: copies of each card
	placed  [2]map[string]int   // cards put in a zone so far
	effects map[*ScenarioCreature][]creatureEffect
	aliased map[string]bool // aliases already warned about
}

// newLoader is a loader for g, which knows the catalogue's names.
func newLoader(g *Game) *loader {
	l := &loader{g: g, byName: map[string][]string{}, effects: map[*ScenarioCreature][]creatureEffect{}, aliased: map[string]bool{}}
	for id, c := range g.cat {
		k := strings.ToLower(c.Name)
		l.byName[k] = append(l.byName[k], id)
	}
	l.listed = [2]map[string]int{{}, {}}
	l.placed = [2]map[string]int{{}, {}}
	return l
}

func (l *loader) bad(path, code, format string, args ...any) {
	if len(l.errs) >= maxScenarioProblems {
		return
	}
	// Any trailing name, value pairs are params; the format's own arguments come first.
	var fargs, params []any
	n := strings.Count(strings.ReplaceAll(format, "%%", ""), "%")
	if n <= len(args) {
		fargs, params = args[:n], args[n:]
	}
	text := path + ": " + fmt.Sprintf(format, fargs...)
	l.errs = append(l.errs, problem.New(code, text, append([]any{"path", path}, params...)...))
}

// count refuses n outside lo..hi.
func (l *loader) count(path string, n, lo, hi int) {
	if n < lo || n > hi {
		l.bad(path, "scenario_range", "%d is not between %d and %d", n, lo, hi, "value", n, "min", lo, "max", hi)
	}
}

// resolve finds a card by id, or failing that by an id it used to have (card.Aliases, which is said once as a warning),
// or failing that by its name (when exactly one card has it).
func (l *loader) resolve(ref string) (string, *card.Card) {
	if c, ok := l.g.cat[ref]; ok {
		return ref, c
	}
	if now, ok := l.g.cfg.Aliases[ref]; ok {
		if c, ok := l.g.cat[now]; ok {
			if !l.aliased[ref] {
				l.aliased[ref] = true
				l.g.warn(problem.Newf("scenario_alias", "the card id %q is now %q: update the scenario", []any{ref, now}, "old", ref, "card", now))
			}
			return now, c
		}
	}
	if ids := l.byName[strings.ToLower(strings.TrimSpace(ref))]; len(ids) == 1 {
		return ids[0], l.g.cat[ids[0]]
	}
	return ref, nil
}

// place resolves a card for a zone of seat, checks it can be there (a known, modelled card of the wanted type: any
// type but a Hero when want is empty) and counts it against the seat's deck list. It returns nil when it cannot.
func (l *loader) place(seat PlayerID, ref, path string, want card.Type) (string, *card.Card) {
	id, c := l.resolve(ref)
	switch {
	case c == nil:
		l.bad(path, "scenario_unknown_card", "unknown card %q", ref, "card", ref)
		return id, nil
	case c.Type == card.Hero:
		l.bad(path, "scenario_hero_in_zone", "%s is a Hero: it is set with hero, not placed", c.Name, "card", id)
		return id, nil
	case want != "" && c.Type != want:
		l.bad(path, "scenario_wrong_type", "%s is a %s, but a %s goes here", c.Name, c.Type, want, "card", id, "want", string(want))
		return id, nil
	case !l.g.cfg.AllowUnimplemented && !c.Implemented():
		l.bad(path, "scenario_unmodelled", "%s has rules text the engine does not implement yet", c.Name, "card", id)
		return id, nil
	}
	l.placed[seat][id]++
	return id, c
}

// zone resolves a list of cards (a hand, a deck, a discard pile) into instances.
func (l *loader) zone(seat PlayerID, refs []string, path string) []Instance {
	var out []Instance
	for i, ref := range refs {
		if id, c := l.place(seat, ref, fmt.Sprintf("%s[%d]", path, i), ""); c != nil {
			out = append(out, l.g.newInstance(id, seat))
		}
	}
	return out
}

// NewFromScenario builds a Game from a scenario, or returns a *ScenarioError listing everything that is wrong with
// it; nothing is partly loaded. The game starts in the main phase of the active seat's turn. cfg supplies the rules
// switches (AllowUnimplemented, SkipDeckRules); its Seed and First are replaced by the scenario's.
func NewFromScenario(cat card.Catalog, cfg Config, s *Scenario) (*Game, error) {
	cfg.Seed, cfg.First = s.Seed, s.Active
	g := &Game{cat: cat, cfg: cfg, rng: *newPCG(cfg.Seed)}
	l := newLoader(g)

	if s.Version != ScenarioVersion {
		l.bad("version", "scenario_version", "version is %d; this server reads version %d", s.Version, ScenarioVersion, "value", s.Version, "supported", ScenarioVersion)
	}
	if s.Active != 0 && s.Active != 1 {
		l.bad("active", "scenario_range", "active is the seat whose turn it is, 0 or 1", "value", int(s.Active))
	}
	actions := ActionsPerTurn
	if s.Actions != nil {
		actions = *s.Actions
		l.count("actions", actions, 0, maxActions)
	}
	if len(s.Players) != 2 {
		l.bad("players", "scenario_players", "there must be exactly 2 players, not %d", len(s.Players), "n", len(s.Players))
		return nil, l.refuse()
	}

	g.State = State{First: s.Active, Active: s.Active, Phase: PhaseMain, Turn: 1, ActionsLeft: actions}
	for p := range s.Players {
		l.seat(PlayerID(p), &s.Players[p], fmt.Sprintf("players[%d]", p))
	}
	if len(l.errs) == 0 {
		l.checkBoard()
	}
	if s.Turn != nil {
		l.turn(s.Turn)
	}
	if len(l.errs) > 0 {
		return nil, l.refuse()
	}
	if s.DataVersion != "" && cfg.DataVersion != "" && s.DataVersion != cfg.DataVersion {
		g.warn(problem.Newf("scenario_data_version", "this scenario was made with card data version %s and this server has %s: cards may behave differently", []any{s.DataVersion, cfg.DataVersion}, "made", s.DataVersion, "now", cfg.DataVersion))
	}
	return g, nil
}

// turn sets this turn's tallies.
func (l *loader) turn(t *ScenarioTurn) {
	st := &l.g.State
	l.count("turn.number", t.Number, 0, 9999)
	l.count("turn.spells", t.Spells, 0, 99)
	l.count("turn.creature_discount", t.CreatureDiscount, 0, 99)
	l.count("turn.left_burn", t.LeftBurn, 0, maxTokens)
	for p := range t.Drawn {
		l.count(fmt.Sprintf("turn.drawn[%d]", p), t.Drawn[p], 0, 999)
		l.count(fmt.Sprintf("turn.returned[%d]", p), t.Returned[p], 0, 999)
		for i := range t.Entered[p] {
			l.count(fmt.Sprintf("turn.entered[%d][%d]", p, i), t.Entered[p][i], 0, 99)
		}
	}
	if t.FreeCost != nil {
		l.count("turn.free_cost", *t.FreeCost, 0, 99)
	}
	if len(t.Played) > 200 {
		l.bad("turn.played", "scenario_range", "%d cards played this turn is more than a scenario can say", len(t.Played), "value", len(t.Played), "max", 200)
		return
	}
	played := make([]PlayedCard, 0, len(t.Played))
	for i, pc := range t.Played {
		id, c := l.resolve(pc.CardID)
		if c == nil {
			l.bad(fmt.Sprintf("turn.played[%d].card", i), "scenario_unknown_card", "unknown card %q", pc.CardID, "card", pc.CardID)
			continue
		}
		played = append(played, PlayedCard{CardID: id, Rainbow: pc.Rainbow})
	}
	if len(l.errs) > 0 {
		return
	}
	if t.Number != 0 {
		st.Turn = t.Number
		if t.Number%2 == 0 { // the turns alternate, so who took the first one follows
			st.First = st.Active.Opp()
		}
	}
	st.SpellsThisTurn, st.Played, st.Drawn, st.Entered, st.Returned = t.Spells, played, t.Drawn, t.Entered, t.Returned
	st.CreatureDiscount, st.NoCombatDamage, st.Lifesteal, st.LeftBurn = t.CreatureDiscount, t.NoCombatDamage, t.Lifesteal, t.LeftBurn
	if t.FreeCost != nil {
		st.FreeCost, st.FreeCostSet = *t.FreeCost, true
	}
}

func (l *loader) refuse() error { return &ScenarioError{Problems: l.errs} }

// seat loads one seat: the deck list, Hero, HP, zones and Lanes, then checks the zones against the deck list.
func (l *loader) seat(p PlayerID, s *ScenarioSeat, path string) {
	g, pl := l.g, &l.g.State.Players[p]

	pl.Burn = s.Burn
	l.count(path+".burn", s.Burn, 0, maxHP)
	pl.HP = StartingHP
	if s.HP != 0 {
		pl.HP = s.HP
		l.count(path+".hp", s.HP, 1, maxHP)
	}
	if s.Hero != "" {
		id, c := l.resolve(s.Hero)
		switch {
		case c == nil:
			l.bad(path+".hero", "scenario_unknown_card", "unknown Hero %q", s.Hero, "card", s.Hero)
		case c.Type != card.Hero:
			l.bad(path+".hero", "scenario_wrong_type", "%s is not a Hero", c.Name, "card", id)
		case !g.cfg.AllowUnimplemented && !c.Implemented():
			l.bad(path+".hero", "scenario_unmodelled", "%s has rules text the engine does not implement yet", c.Name, "card", id)
		default:
			pl.Hero = g.newInstance(id, p)
		}
	}

	total := 0
	for i, e := range s.DeckList {
		ep := fmt.Sprintf("%s.deck_list[%d]", path, i)
		id, c := l.resolve(e.Card)
		n := max(e.Count, 1)
		total += n
		switch {
		case c == nil:
			l.bad(ep+".card", "scenario_unknown_card", "unknown card %q", e.Card, "card", e.Card)
			continue
		case c.Type == card.Hero:
			l.bad(ep+".card", "scenario_hero_in_zone", "%s is a Hero: it is set with hero, not in the deck list", c.Name, "card", id)
			continue
		case !g.cfg.AllowUnimplemented && !c.Implemented():
			l.bad(ep+".card", "scenario_unmodelled", "%s has rules text the engine does not implement yet", c.Name, "card", id)
			continue
		}
		l.count(ep+".count", e.Count, 0, MaxCopies*100)
		l.listed[p][id] += n
		if !g.cfg.SkipDeckRules && l.listed[p][id] > MaxCopies {
			l.bad(ep+".count", "scenario_too_many_copies", "more than %d copies of %s", MaxCopies, c.Name, "card", id, "max", MaxCopies)
		}
	}
	if total > maxDeckList {
		l.bad(path+".deck_list", "scenario_range", "%d cards in the deck list; the most is %d", total, maxDeckList, "value", total, "max", maxDeckList)
		return // the rest would only repeat the problem
	}
	if total == 0 {
		l.bad(path+".deck_list", "scenario_empty", "the deck list is empty")
	}

	pl.Hand = l.zone(p, s.Hand, path+".hand")
	pl.Discard = l.zone(p, s.Discard, path+".discard")
	if s.Deck != nil {
		pl.Deck = l.zone(p, *s.Deck, path+".deck")
	}

	if len(s.Lanes) != NumLanes {
		l.bad(path+".lanes", "scenario_lanes", "there must be exactly %d lanes, not %d", NumLanes, len(s.Lanes), "n", len(s.Lanes))
	} else {
		for i := range s.Lanes {
			l.lane(p, i, &s.Lanes[i], fmt.Sprintf("%s.lanes[%d]", path, i))
		}
	}

	l.reconcile(p, s, path)
}

// lane loads one Lane and what is on it.
func (l *loader) lane(p PlayerID, i int, s *ScenarioLane, path string) {
	g, dst := l.g, &l.g.State.Players[p].Lanes[i]
	if !slices.Contains(card.Landscapes, s.Landscape) {
		l.bad(path+".landscape", "scenario_landscape", "%q is not a Landscape type", string(s.Landscape), "value", string(s.Landscape))
	}
	dst.Landscape, dst.FaceDown, dst.Frozen = s.Landscape, s.FaceDown, s.Frozen

	if b := s.Building; b != nil {
		if id, c := l.place(p, b.Card, path+".building.card", card.Building); c != nil {
			dst.Building = &Building{Instance: g.newInstance(id, p), Status: l.status(path+".building", b.Exhausted, "")}
		}
	}
	if cr := s.Creature; cr != nil {
		dst.Creature = l.creature(p, cr, path+".creature")
	}
}

// creature builds a Creature in play from its description, or returns nil (after recording why) when it cannot be.
func (l *loader) creature(p PlayerID, cr *ScenarioCreature, cp string) *Creature {
	g := l.g
	id, c := l.place(p, cr.Card, cp+".card", card.Creature)
	if c == nil {
		return nil
	}
	l.count(cp+".damage", cr.Damage, 0, 9999)
	creature := &Creature{Instance: g.newInstance(id, p), Damage: cr.Damage, Status: l.status(cp, cr.Exhausted, cr.ExhaustedBy)}

	seen := map[string]bool{}
	for k, raw := range cr.Effects {
		ep := fmt.Sprintf("%s.effects[%d]", cp, k)
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &head); err != nil || head.Type == "" {
			l.bad(ep, "scenario_effect", "an effect is an object with a type: one of %s", effectTypes())
			continue
		}
		mk, ok := creatureEffects[head.Type]
		if !ok {
			l.bad(ep+".type", "scenario_effect", "unknown effect type %q: use one of %s", head.Type, effectTypes(), "value", head.Type)
			continue
		}
		if seen[head.Type] {
			l.bad(ep+".type", "scenario_effect", "%s is given twice: put it in one effect", head.Type, "value", head.Type)
			continue
		}
		seen[head.Type] = true
		e := mk()
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(e); err != nil {
			l.bad(ep, "scenario_effect", "%s: %v", head.Type, err, "detail", err.Error())
			continue
		}
		e.check(l, ep, cr, p)
		e.apply(l, creature, p)
	}
	return creature
}

// status is the Status a card starts in: Ready, or exhausted (Flooped, or Fought when by says "fight"; a Building has no
// by, since it can only be Flooped). by without exhausted is an error, since it would be ignored.
func (l *loader) status(path string, exhausted bool, by string) Status {
	switch {
	case !exhausted && by != "":
		l.bad(path+".exhausted_by", "scenario_exhausted", "exhausted_by is only for an exhausted card: set exhausted to true")
	case by != "" && by != "floop" && by != "fight" && by != "exhaust":
		l.bad(path+".exhausted_by", "scenario_exhausted", "exhausted_by is \"floop\", \"fight\" or \"exhaust\", not %q", by, "value", by)
	case !exhausted:
		return Ready
	case by == "fight":
		return Fought
	case by == "exhaust":
		return Exhausted
	}
	return Flooped
}

// reconcile checks every card of seat p against the deck list, and fills an omitted deck with what is left. The
// deck list is the source of truth: no card may be in more places than it has copies, a card not in it is refused,
// and a given deck makes the total equal the list.
func (l *loader) reconcile(p PlayerID, s *ScenarioSeat, path string) {
	if len(l.errs) > 0 {
		return // the counts would only repeat the problems above
	}
	g, pl := l.g, &l.g.State.Players[p]
	var ids []string
	for id := range l.listed[p] {
		ids = append(ids, id)
	}
	for id := range l.placed[p] {
		if _, ok := l.listed[p][id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	var left []string
	for _, id := range ids {
		name, listed, placed := g.cat[id].Name, l.listed[p][id], l.placed[p][id]
		switch {
		case listed == 0:
			l.bad(path+".deck_list", "scenario_not_in_deck", "%s is in play but is not in the deck list: add it to the list", name, "card", id)
		case placed > listed:
			l.bad(path+".deck_list", "scenario_over_deck", "%s is in %d places but the deck list has %d", name, placed, listed, "card", id, "placed", placed, "listed", listed)
		case placed < listed && s.Deck != nil:
			l.bad(path+".deck", "scenario_under_deck", "the deck list has %d of %s but only %d are placed: list the rest in deck, or leave deck out to fill it", listed, name, placed, "card", id, "placed", placed, "listed", listed)
		default:
			for i := placed; i < listed; i++ {
				left = append(left, id)
			}
		}
	}
	if s.Deck == nil && len(l.errs) == 0 {
		for _, id := range left {
			pl.Deck = append(pl.Deck, g.newInstance(id, p))
		}
		g.shuffle(pl.Deck)
	}
}

// checkBoard checks what only shows once both seats are built: no Creature may already be dead.
func (l *loader) checkBoard() {
	g := l.g
	for p := range g.State.Players {
		for i := range g.State.Players[p].Lanes {
			at := pos{PlayerID(p), i}
			if c := g.creatureAt(at); c != nil && c.Damage >= g.def(at) {
				l.bad(fmt.Sprintf("players[%d].lanes[%d].creature.damage", p, i), "scenario_dead_creature",
					"%s has %d damage but only %d DEF: it would be destroyed as the game starts", g.Card(c.Instance).Name, c.Damage, g.def(at), "card", c.CardID)
			}
		}
	}
}
