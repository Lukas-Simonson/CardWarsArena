package stats

import (
	"context"
	"errors"
	"testing"
	"time"
)

// memStore is a Store in memory; fail makes writes fail.
type memStore struct {
	m    map[string]int64
	days map[string]map[string]int64
	fail bool
}

func (s *memStore) AddStats(_ context.Context, d map[string]int64, days map[string]map[string]int64) error {
	if s.fail {
		return errors.New("down")
	}
	for k, v := range d {
		s.m[k] += v
	}
	if s.days == nil {
		s.days = map[string]map[string]int64{}
	}
	for day, counters := range days {
		if s.days[day] == nil {
			s.days[day] = map[string]int64{}
		}
		for k, v := range counters {
			s.days[day][k] += v
		}
	}
	return nil
}
func (s *memStore) Stats(context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for k, v := range s.m {
		out[k] = v
	}
	return out, nil
}
func (s *memStore) DailyStats(_ context.Context, from, to string) (map[string]map[string]int64, error) {
	out := map[string]map[string]int64{}
	for day, counters := range s.days {
		if (from != "" && day < from) || (to != "" && day > to) {
			continue
		}
		out[day] = map[string]int64{}
		for k, v := range counters {
			out[day][k] = v
		}
	}
	return out, nil
}
func (s *memStore) FirstStatsDay(context.Context) (string, error) {
	first := ""
	for day := range s.days {
		if first == "" || day < first {
			first = day
		}
	}
	return first, nil
}

func TestCountingStartsFromTheStoreAndWritesOnlyTheDifference(t *testing.T) {
	st := &memStore{m: map[string]int64{"floops": 10}}
	c, _ := New(st, nil)
	c.Add("floops", 2)
	c.Add("fights", 1)
	if c.Totals()["floops"] != 12 {
		t.Errorf("totals %v", c.Totals())
	}
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st.m["floops"] != 12 || st.m["fights"] != 1 {
		t.Errorf("stored %v", st.m)
	}
	c.Add("floops", 1)
	c.Flush(context.Background())
	c.Flush(context.Background()) // nothing new: nothing written, nothing doubled
	if st.m["floops"] != 13 {
		t.Errorf("stored %v", st.m)
	}
}

func TestAFailedWriteIsKeptForTheNextOne(t *testing.T) {
	st := &memStore{m: map[string]int64{}}
	c, _ := New(st, nil)
	c.Add("fights", 3)
	st.fail = true
	if c.Flush(context.Background()) == nil {
		t.Fatal("expected the failure")
	}
	st.fail = false
	c.Add("fights", 1)
	c.Flush(context.Background())
	if st.m["fights"] != 4 {
		t.Errorf("stored %v", st.m)
	}
}

func TestWithoutAStoreTheTotalsAreInMemoryOnly(t *testing.T) {
	c, _ := New(nil, nil)
	c.Add("fights", 1)
	if c.Kept() || c.Totals()["fights"] != 1 || c.Flush(context.Background()) != nil {
		t.Error("memory only")
	}
}

func TestAnOffCounterDoesNothing(t *testing.T) {
	var c *Counters
	c.Add("fights", 1)
	if c.On() || c.Kept() || c.Totals() != nil || c.Flush(context.Background()) != nil {
		t.Error("a nil Counters is off")
	}
}

func TestDecksAreBucketedWithoutNamingAnyone(t *testing.T) {
	if DeckBucket("Finn Vs Jake", "finn", "x") != "finn" || DeckBucket("", "finn", "x") != "custom" || DeckBucket("Set", "", "Set Deck") != "Set Deck" {
		t.Error("buckets")
	}
}

// clock is a controllable time for counting by day.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestEachCountIsKeptByDayInUTCAndInTheTotal(t *testing.T) {
	ck := &clock{time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC)}
	c, _ := New(nil, nil)
	c.now = ck.now
	c.Add("floops", 2)
	ck.t = time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC) // a minute later, the next UTC day
	c.Add("floops", 3)
	// 23:30 in New York on 1 Dec is the 2nd in UTC: days are UTC, whatever the viewer's zone
	ny := time.FixedZone("EST", -5*3600)
	ck.t = time.Date(2026, 12, 1, 23, 30, 0, 0, ny)
	c.Add("fights", 1)

	if c.Totals()["floops"] != 5 {
		t.Errorf("totals %v", c.Totals())
	}
	days, err := c.Days(context.Background(), "", "")
	if err != nil || days["2026-12-01"]["floops"] != 2 || days["2026-12-02"]["floops"] != 3 || days["2026-12-02"]["fights"] != 1 || len(days) != 2 {
		t.Errorf("days %v %v", days, err)
	}
	// a range is inclusive at both ends
	if d, _ := c.Days(context.Background(), "2026-12-02", "2026-12-02"); len(d) != 1 || d["2026-12-02"]["floops"] != 3 {
		t.Errorf("one day: %v", d)
	}
	if d, _ := c.Days(context.Background(), "2026-12-03", ""); len(d) != 0 {
		t.Errorf("after the last day: %v", d)
	}
}

func TestDaysAreWrittenWithTheTotalsAndAReadSeesStoredAndPendingOnce(t *testing.T) {
	st := &memStore{m: map[string]int64{}}
	ck := &clock{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(st, nil)
	c.now = ck.now
	c.Add("floops", 2)
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st.days["2026-12-01"]["floops"] != 2 || st.m["floops"] != 2 {
		t.Fatalf("stored %v %v", st.m, st.days)
	}
	c.Add("floops", 1) // not written yet
	ck.t = ck.t.Add(24 * time.Hour)
	c.Add("floops", 4)
	days, _ := c.Days(context.Background(), "", "")
	if days["2026-12-01"]["floops"] != 3 || days["2026-12-02"]["floops"] != 4 {
		t.Errorf("a read must add what is stored and what is pending, once each: %v", days)
	}
	c.Flush(context.Background())
	c.Flush(context.Background()) // nothing new: nothing doubled
	days, _ = c.Days(context.Background(), "", "")
	if days["2026-12-01"]["floops"] != 3 || days["2026-12-02"]["floops"] != 4 || st.m["floops"] != 7 {
		t.Errorf("after the writes: %v %v", days, st.m)
	}
}

func TestAFailedWriteKeepsTheDaysForTheNextOne(t *testing.T) {
	st := &memStore{m: map[string]int64{}}
	ck := &clock{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	c, _ := New(st, nil)
	c.now = ck.now
	c.Add("fights", 3)
	st.fail = true
	if c.Flush(context.Background()) == nil {
		t.Fatal("expected the failure")
	}
	c.Add("fights", 1) // counted while the store is down, on the same day
	if d, _ := c.Days(context.Background(), "", ""); d["2026-12-01"]["fights"] != 4 {
		t.Errorf("nothing may be lost while the store is down: %v", d)
	}
	st.fail = false
	c.Flush(context.Background())
	if st.days["2026-12-01"]["fights"] != 4 || st.m["fights"] != 4 {
		t.Errorf("stored %v %v", st.m, st.days)
	}
}

func TestSinceIsWhenDailyCountingBegan(t *testing.T) {
	ctx := context.Background()
	ck := &clock{time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)}
	// without a store: when the server started, even before anything was counted
	c, _ := New(nil, nil)
	c.now = ck.now
	c.start = "2026-12-05"
	if s, _ := c.Since(ctx); s != "2026-12-05" {
		t.Errorf("no store: %q", s)
	}
	// with a store that has older days, the earliest of them
	st := &memStore{m: map[string]int64{"floops": 9}, days: map[string]map[string]int64{"2026-11-20": {"floops": 1}, "2026-12-01": {"floops": 1}}}
	d, _ := New(st, nil)
	d.now = ck.now
	if s, _ := d.Since(ctx); s != "2026-11-20" {
		t.Errorf("store: %q", s)
	}
	// a store with totals from before days existed and no days yet: today, once something is counted
	e, _ := New(&memStore{m: map[string]int64{"floops": 100}}, nil)
	e.now = ck.now
	e.Add("floops", 1)
	if s, _ := e.Since(ctx); s != "2026-12-05" {
		t.Errorf("first day: %q", s)
	}
	var off *Counters
	if s, err := off.Since(ctx); s != "" || err != nil {
		t.Errorf("off: %q %v", s, err)
	}
}
