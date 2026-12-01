package engine

import (
	"slices"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

// An Edit changes a game in progress without paying for it, for a sandbox room (see docs/protocol.md, "Sandbox").
// It is not an action of the rules: no cost is paid, nothing is triggered, nothing is announced. What it builds is
// described exactly as a scenario describes it, so it is validated the same way, and an edit that cannot leave the
// game legal is refused and changes nothing. The deck-list rule of a scenario does not apply: an edit may bring in
// any card, which is the point of trying an idea.
type Edit struct {
	Kind EditKind `json:"kind"`
	Seat PlayerID `json:"seat,omitempty"`
	Lane int      `json:"lane,omitempty"`

	Card     string            `json:"card,omitempty"`     // give: the card to add to the hand
	Creature *ScenarioCreature `json:"creature,omitempty"` // put: a Creature, with its damage and effects
	Building *ScenarioBuilding `json:"building,omitempty"` // put: a Building instead

	HP       int            `json:"hp,omitempty"`        // set_hp
	Actions  int            `json:"actions,omitempty"`   // set_actions: the active seat's Actions left
	Land     card.Landscape `json:"landscape,omitempty"` // set_landscape: its type, with face_down and frozen as given
	FaceDown bool           `json:"face_down,omitempty"`
	Frozen   bool           `json:"frozen,omitempty"`
}

// EditKind is what an Edit does.
type EditKind string

const (
	EditGive         EditKind = "give"          // a new copy of Card goes into Seat's hand
	EditPut          EditKind = "put"           // a Creature or Building goes into Lane of Seat, replacing the one there
	EditSetHP        EditKind = "set_hp"        // Seat's Hit Points become HP
	EditSetActions   EditKind = "set_actions"   // the active seat has Actions left
	EditSetLandscape EditKind = "set_landscape" // the Landscape in Lane of Seat becomes Land
)

var (
	ErrEditNotNow = problem.New("edit_not_now", "the game cannot be edited while a question is open, a card is waiting to be played, a Fight is being settled, or after it is over")
	ErrEditBad    = problem.New("edit_bad", "the edit is not understood")
)

// Edit applies an edit, or returns why it cannot be: a *problem.Problem, or a *ScenarioError with a path when what it
// builds is wrong (an unknown card, a Creature that would be dead). Nothing changes when it fails.
func (g *Game) Edit(e Edit) error {
	st := &g.State
	if st.Phase == PhaseOver || st.Choice != nil || len(st.Queue) > 0 || st.Pending != nil || st.Attacking != nil {
		return ErrEditNotNow
	}
	if e.Seat != 0 && e.Seat != 1 {
		return problem.New("edit_bad", "seat is 0 or 1", "field", "seat")
	}
	l := newLoader(g)
	uid := st.NextUID
	pl := &st.Players[e.Seat]
	var undo func()

	switch e.Kind {
	case EditGive:
		id, c := l.place(e.Seat, e.Card, "card", "")
		if c != nil {
			pl.Hand = append(pl.Hand, g.newInstance(id, e.Seat))
			undo = func() { pl.Hand = pl.Hand[:len(pl.Hand)-1] }
		}
	case EditPut:
		if e.Lane < 0 || e.Lane >= NumLanes {
			return ErrBadLane
		}
		if (e.Creature == nil) == (e.Building == nil) {
			return problem.New("edit_bad", "put needs exactly one of creature and building", "field", "creature")
		}
		lane := &pl.Lanes[e.Lane]
		saved := *lane
		undo = func() { *lane = saved }
		if e.Creature != nil {
			if cr := l.creature(e.Seat, e.Creature, "creature"); cr != nil {
				lane.Creature = cr
				if cr.Damage >= g.def(pos{e.Seat, e.Lane}) {
					l.bad("creature.damage", "scenario_dead_creature", "%s has %d damage but only %d DEF: it would be destroyed at once", g.Card(cr.Instance).Name, cr.Damage, g.def(pos{e.Seat, e.Lane}), "card", cr.CardID)
				}
			}
		} else if id, c := l.place(e.Seat, e.Building.Card, "building.card", card.Building); c != nil {
			lane.Building = &Building{Instance: g.newInstance(id, e.Seat), Status: l.status("building", e.Building.Exhausted, "")}
		}
	case EditSetHP:
		l.count("hp", e.HP, 1, maxHP)
		old := pl.HP
		pl.HP, undo = e.HP, func() { pl.HP = old }
	case EditSetActions:
		l.count("actions", e.Actions, 0, maxActions)
		old := st.ActionsLeft
		st.ActionsLeft, undo = e.Actions, func() { st.ActionsLeft = old }
	case EditSetLandscape:
		if e.Lane < 0 || e.Lane >= NumLanes {
			return ErrBadLane
		}
		if !slices.Contains(card.Landscapes, e.Land) {
			l.bad("landscape", "scenario_landscape", "%q is not a Landscape type", string(e.Land), "value", string(e.Land))
		}
		lane := &pl.Lanes[e.Lane]
		saved := *lane
		lane.Landscape, lane.FaceDown, lane.Frozen = e.Land, e.FaceDown, e.Frozen
		undo = func() { *lane = saved }
	default:
		return problem.New("edit_bad", "unknown edit kind "+string(e.Kind), "field", "kind", "value", string(e.Kind))
	}

	if len(l.errs) > 0 {
		if undo != nil {
			undo()
		}
		st.NextUID = uid
		return l.refuse()
	}
	g.settle()
	return nil
}
