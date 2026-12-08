package server

import (
	"encoding/json"
	"net/http"
	"time"

	"cardwars/internal/stats"
)

// handleStats serves the shared totals, grouped by topic (see stats.Report), or 404 when stats are off. Public and
// read-only; served from memory.
//
// With no query it is the all-time totals. `from` and/or `to` (YYYY-MM-DD, UTC, inclusive) make it the totals of those days
// alone, and `daily=1` adds the per-day trend; see docs/protocol.md ("Statistics").
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	c := s.cfg.Stats
	if c == nil {
		writeError(w, http.StatusNotFound, "stats_off", "statistics are turned off on this server")
		return
	}
	q := r.URL.Query()
	since, err := c.Since(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_unavailable", "the statistics could not be read")
		return
	}
	rng, err := stats.ParseRange(q.Get("from"), q.Get("to"), time.Now().UTC().Format(stats.DayFormat), since)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_range", err.Error())
		return
	}
	var report stats.Report
	if rng == nil {
		report = stats.BuildReport(c.Totals(), c.Kept())
	} else {
		days, err := c.Days(r.Context(), rng.From, rng.To)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "stats_unavailable", "the statistics could not be read")
			return
		}
		report = stats.BuildReport(stats.SumDays(days), c.Kept())
		report.Range = rng
		if q.Get("daily") == "1" {
			report.Days = stats.ListDays(days, rng.From, rng.To)
		}
	}
	report.Since = since
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=5")
	json.NewEncoder(w).Encode(report)
}
