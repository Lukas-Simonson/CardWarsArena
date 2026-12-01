package engine

import "cardwars/internal/problem"

// Warnings are what a game built from a scenario or a recording has to say that is not an error: a card id that has been
// renamed, card data that is not the version the scenario was made with, a replay that does not end where it was
// recorded. Each is a problem with a code beginning "scenario_" or "recording_" and its params. Empty for a game made any
// other way.
func (g *Game) Warnings() []*problem.Problem { return g.warnings }

func (g *Game) warn(p *problem.Problem) { g.warnings = append(g.warnings, p) }
