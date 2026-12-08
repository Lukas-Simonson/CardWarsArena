// Package stats keeps a few shared, anonymous totals for the whole site: how many games were played, how many cards,
// how many Floops. Nothing here knows who anyone is. A counter has a name and a number; there are no per-player,
// per-room or per-game records, and a game is never stored.
//
// Counting is in memory, and a Store (if there is one) is written the difference every few seconds, so a busy match
// does not cost a write per card.
package stats

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
)

// DayFormat is how a day is written: a date in UTC. Days are UTC so they mean the same to everyone.
const DayFormat = "2006-01-02"

// Store keeps the totals between runs. AddStats adds to what is stored, so two writes never overwrite each other: the
// totals, and each day's counters (day, then name), together or not at all.
type Store interface {
	AddStats(ctx context.Context, delta map[string]int64, days map[string]map[string]int64) error
	Stats(ctx context.Context) (map[string]int64, error)
	// DailyStats is the stored counters of every day from..to inclusive ("" leaves an end open), and FirstStatsDay the
	// earliest day there is any ("" for none).
	DailyStats(ctx context.Context, from, to string) (map[string]map[string]int64, error)
	FirstStatsDay(ctx context.Context) (string, error)
}

// Counters are the running totals, and the same counts by day. A nil *Counters is "stats are off": every method does nothing.
type Counters struct {
	// fm keeps a write and a read of the days apart, so a range never sees a batch both in the store and still in memory, or in neither.
	fm      sync.Mutex
	mu      sync.Mutex
	totals  map[string]int64
	pending map[string]int64 // counted since the last write
	// days holds what is counted by day: with a store, only what has not been written yet (the store has the rest); without
	// one, everything since the server started.
	days  map[string]map[string]int64
	start string // the day these counters began, which is when days start without a store
	store Store
	log   *slog.Logger
	now   func() time.Time
}

// New starts the totals from what the store has (st may be nil: they then start at zero and are lost on restart).
func New(st Store, log *slog.Logger) (*Counters, error) {
	c := &Counters{totals: map[string]int64{}, pending: map[string]int64{}, days: map[string]map[string]int64{}, store: st, log: log, now: time.Now}
	c.start = c.today()
	if st != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got, err := st.Stats(ctx)
		if err != nil {
			return nil, err
		}
		maps.Copy(c.totals, got)
	}
	return c, nil
}

func (c *Counters) today() string { return c.now().UTC().Format(DayFormat) }

// Add counts n more of the named thing, in the total and in today's.
func (c *Counters) Add(name string, n int64) {
	if c == nil || n == 0 {
		return
	}
	c.mu.Lock()
	day := c.today()
	c.totals[name] += n
	c.pending[name] += n
	if c.days[day] == nil {
		c.days[day] = map[string]int64{}
	}
	c.days[day][name] += n
	c.mu.Unlock()
}

// Totals is a copy of every total.
func (c *Counters) Totals() map[string]int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.totals)
}

// Days is the counters of every day from..to inclusive (day, then name; "" leaves an end open): what the store has plus what is
// counted and not yet written, or, without a store, what has been counted since the server started.
func (c *Counters) Days(ctx context.Context, from, to string) (map[string]map[string]int64, error) {
	if c == nil {
		return nil, nil
	}
	c.fm.Lock()
	defer c.fm.Unlock()
	out := map[string]map[string]int64{}
	if c.store != nil {
		stored, err := c.store.DailyStats(ctx, from, to)
		if err != nil {
			return nil, err
		}
		out = stored
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for day, counters := range c.days {
		if (from != "" && day < from) || (to != "" && day > to) {
			continue
		}
		if out[day] == nil {
			out[day] = map[string]int64{}
		}
		for name, n := range counters {
			out[day][name] += n
		}
	}
	return out, nil
}

// Since is the first day that is counted by day: the earliest day in the store or in memory, or, when nothing has been counted
// yet, today. Everything before it is only in the all-time totals.
func (c *Counters) Since(ctx context.Context) (string, error) {
	if c == nil {
		return "", nil
	}
	c.fm.Lock()
	defer c.fm.Unlock()
	first := ""
	if c.store != nil {
		var err error
		if first, err = c.store.FirstStatsDay(ctx); err != nil {
			return "", err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for day := range c.days {
		if first == "" || day < first {
			first = day
		}
	}
	if first == "" || (c.store == nil && c.start < first) {
		first = c.start // without a store, days begin when the server did, even before anything was counted
	}
	return first, nil
}

// Kept says whether the totals survive a restart.
func (c *Counters) Kept() bool { return c != nil && c.store != nil }

// On says whether anything is being counted.
func (c *Counters) On() bool { return c != nil }

// Flush writes what was counted since the last write. On failure it is kept to be written next time.
func (c *Counters) Flush(ctx context.Context) error {
	if c == nil || c.store == nil {
		return nil
	}
	c.fm.Lock()
	defer c.fm.Unlock()
	c.mu.Lock()
	delta, days := c.pending, c.days
	c.pending, c.days = map[string]int64{}, map[string]map[string]int64{}
	c.mu.Unlock()
	if len(delta) == 0 && len(days) == 0 {
		return nil
	}
	if err := c.store.AddStats(ctx, delta, days); err != nil {
		c.mu.Lock()
		for k, v := range delta {
			c.pending[k] += v
		}
		for day, counters := range days {
			if c.days[day] == nil {
				c.days[day] = map[string]int64{}
			}
			for k, v := range counters {
				c.days[day][k] += v
			}
		}
		c.mu.Unlock()
		return err
	}
	return nil
}

// Run writes the totals every so often, and once more when ctx ends.
func (c *Counters) Run(ctx context.Context, every time.Duration) {
	if c == nil || c.store == nil {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			wctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := c.Flush(wctx); err != nil && c.log != nil {
				c.log.Error("stats: final write", "err", err)
			}
			cancel()
			return
		case <-t.C:
			if err := c.Flush(ctx); err != nil && c.log != nil {
				c.log.Error("stats: write", "err", err)
			}
		}
	}
}
