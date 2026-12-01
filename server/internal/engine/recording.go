package engine

import (
	"bytes"
	"encoding/json"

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
	Version  int             `json:"version"`
	Scenario json.RawMessage `json:"scenario"`
	Log      []LogEntry      `json:"log"`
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
	return &Recording{Version: r.Version, Scenario: r.Scenario, Log: append([]LogEntry(nil), r.Log[:n]...)}, nil
}

// Play builds the game a recording describes: its scenario, then its log. It also returns the decoded scenario, which
// a room keeps to replay from. A refused scenario is a *ScenarioError and an entry that cannot be applied a *ReplayError
// naming it.
func (r *Recording) Play(cat card.Catalog, cfg Config) (*Game, *Scenario, error) {
	sc, err := DecodeScenario(r.Scenario)
	if err != nil {
		return nil, nil, err
	}
	g, err := Replay(cat, cfg, sc, r.Log)
	if err != nil {
		return nil, nil, err
	}
	return g, sc, nil
}
