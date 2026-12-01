package engine

import (
	"errors"
	"fmt"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

// A LogEntry is one thing that happened to a sandbox game after its scenario: an action by a seat, or an edit. The
// scenario, its seed and the log together reproduce the game exactly, because the engine is deterministic: the same
// entries applied in the same order always give the same state. Only entries that succeeded are logged. See
// docs/protocol.md ("Sandbox") and issue #40.
type LogEntry struct {
	Seat   PlayerID `json:"seat,omitempty"`
	Action *Action  `json:"action,omitempty"` // an action of the rules, taken by Seat
	Edit   *Edit    `json:"edit,omitempty"`   // or an edit (which has no seat of its own to act as)
}

// ErrBadLogEntry is a log entry that is neither an action nor an edit, or is both.
var ErrBadLogEntry = problem.New("bad_log_entry", "a log entry is an action or an edit, not neither and not both")

// ApplyEntry applies one log entry to the game, as it was applied the first time.
func (g *Game) ApplyEntry(e LogEntry) error {
	switch {
	case (e.Action == nil) == (e.Edit == nil):
		return ErrBadLogEntry
	case e.Action != nil:
		_, err := g.Apply(e.Seat, *e.Action)
		return err
	}
	return g.Edit(*e.Edit)
}

// ReplayError says which entry of a log could not be applied, and why. The entries before it were applied.
type ReplayError struct {
	Index int // 0-based position in the log
	Err   error
	// DataChanged is set (by Recording.Play) when the recording was made on other card data: a likely reason for the failure.
	DataChanged bool
}

func (e *ReplayError) Error() string {
	return fmt.Sprintf("log entry %d could not be applied: %v", e.Index+1, e.Err)
}
func (e *ReplayError) Unwrap() error { return e.Err }

// Replay builds the game of a scenario and applies the log to it. It returns a *ReplayError naming the first entry that
// fails (the game is nil then), and the *ScenarioError of NewFromScenario when the scenario itself is refused.
func Replay(cat card.Catalog, cfg Config, s *Scenario, log []LogEntry) (*Game, error) {
	g, err := NewFromScenario(cat, cfg, s)
	if err != nil {
		return nil, err
	}
	for i, e := range log {
		if err := g.ApplyEntry(e); err != nil {
			return nil, &ReplayError{Index: i, Err: err}
		}
	}
	return g, nil
}

// IsReplayError reports whether err is a *ReplayError, and which entry it names.
func IsReplayError(err error) (int, bool) {
	var re *ReplayError
	if errors.As(err, &re) {
		return re.Index, true
	}
	return 0, false
}
