package engine

import (
	"bytes"
	"encoding/json"
	"errors"

	"cardwars/internal/card"
	"cardwars/internal/problem"
)

// RecordingVersion is the version of the recording format. It changes only when something is renamed or removed.
const RecordingVersion = 1

// A Recording is a sandbox game written down: the scenario it started from, exactly as it was given, and the log of
// everything done since. Replaying it reproduces the game (see Replay). It is what a bug report can attach, what a
// fork starts from, and what an export hands out. The scenario is kept as the JSON it came as, so an export does not
// reword it.
type Recording struct {
	Version int `json:"version"`
	// DataVersion is the card data the game was played on, and End the Fingerprint of where it ended. Replaying under other
	// data is a warning, and so is ending somewhere else: the rules may have changed since. Both are omitted when not known.
	DataVersion string          `json:"data_version,omitempty"`
	End         string          `json:"end,omitempty"`
	Scenario    json.RawMessage `json:"scenario"`
	Log         []LogEntry      `json:"log"`
}

// DecodeRecording reads a recording from JSON, strictly (unknown fields, trailing data and anything over
// MaxScenarioBytes are refused). It does not replay it.
func DecodeRecording(data []byte) (*Recording, error) {
	if len(data) > MaxScenarioBytes {
		return nil, &ScenarioError{[]*problem.Problem{problem.Newf("scenario_too_big", "the recording is %d bytes; the most is %d", []any{len(data), MaxScenarioBytes}, "n", len(data), "max", MaxScenarioBytes)}}
	}
	var r Recording
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return nil, &ScenarioError{[]*problem.Problem{problem.Newf("scenario_bad_json", "the recording is not valid: %v", []any{err}, "detail", err.Error())}}
	}
	if r.Version != RecordingVersion {
		return nil, &ScenarioError{[]*problem.Problem{problem.Newf("scenario_version", "the recording is version %d; this server reads version %d", []any{r.Version, RecordingVersion}, "value", r.Version, "supported", RecordingVersion)}}
	}
	return &r, nil
}

// Upto is the recording as it was after its first n log entries: a fork point. n outside 0..len(Log) is an error.
func (r *Recording) Upto(n int) (*Recording, error) {
	if n < 0 || n > len(r.Log) {
		return nil, problem.Newf("bad_at", "the log has %d entries, so there is no point %d", []any{len(r.Log), n}, "n", n, "entries", len(r.Log))
	}
	// End is not carried over: it is where the whole log ended, not where this part does (a caller that knows says so).
	return &Recording{Version: r.Version, DataVersion: r.DataVersion, Scenario: r.Scenario, Log: append([]LogEntry(nil), r.Log[:n]...)}, nil
}

// Play builds the game a recording describes: its scenario, then its log. It also returns the decoded scenario, which
// a room keeps to replay from. A refused scenario is a *ScenarioError and an entry that cannot be applied a *ReplayError
// naming it (with DataChanged set when the recording was made on other card data, the likely reason). The game's
// Warnings say when the recording was made on other card data, or does not end where it was recorded.
func (r *Recording) Play(cat card.Catalog, cfg Config) (*Game, *Scenario, error) {
	sc, err := DecodeScenario(r.Scenario)
	if err != nil {
		return nil, nil, err
	}
	changed := r.DataVersion != "" && cfg.DataVersion != "" && r.DataVersion != cfg.DataVersion
	g, err := Replay(cat, cfg, sc, r.Log)
	if err != nil {
		var re *ReplayError
		if errors.As(err, &re) {
			re.DataChanged = changed
		}
		return nil, nil, err
	}
	if changed {
		g.warn(problem.Newf("recording_data_version", "this recording was made with card data version %s and this server has %s: it may not play out the same", []any{r.DataVersion, cfg.DataVersion}, "made", r.DataVersion, "now", cfg.DataVersion))
	}
	if r.End != "" {
		if got := g.Fingerprint(); got != r.End {
			g.warn(problem.Newf("recording_diverged", "replaying this recording does not end where it was recorded (%s, not %s): the rules or card data have changed since, so this is not the game that was played", []any{got, r.End}, "got", got, "recorded", r.End))
		}
	}
	return g, sc, nil
}
