package stats

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReportGroupsTheCountersAndKeepsTheTotalsFixed(t *testing.T) {
	r := BuildReport(map[string]int64{
		"games_started": 5, "games_started.bot": 3, "games_started.person": 2,
		"games_completed": 4, "games_completed.bot": 3, "games_completed.person": 1,
		"games_abandoned": 1, "bot_wins": 2, "bot_wins.heuristic": 1, "bot_wins.random": 1, "player_wins": 1,
		"cards_played.creature": 10, "cards_played.spell": 4, "card_played.corn-dog": 3, "card_played.hot-shot": 1,
		"floops": 7, "fights": 8, "damage_dealt": 90, "creatures_destroyed": 12, "hero_abilities": 2,
		"deck_started.finn": 3, "deck_won.finn": 2, "deck_started.custom": 1,
	}, true)
	if r.V != Version || !r.Kept {
		t.Errorf("v %d kept %v", r.V, r.Kept)
	}
	if r.Games.Started != (Split{5, 3, 2}) || r.Games.Completed != (Split{4, 3, 1}) || r.Games.Abandoned != 1 {
		t.Errorf("games %+v", r.Games)
	}
	if r.Results.PlayerWins != 1 || r.Results.BotWins.Total != 2 || r.Results.BotWins.ByBot["random"] != 1 {
		t.Errorf("results %+v", r.Results)
	}
	if r.Plays.Cards.Total != 14 || r.Plays.Cards.ByType["building"] != 0 || len(r.Plays.Cards.ByType) != 3 || r.Plays.Floops != 7 || r.Plays.Fights != 8 || r.Plays.HeroAbilities != 2 {
		t.Errorf("plays %+v", r.Plays)
	}
	if r.Combat.DamageDealt != 90 || r.Combat.CreaturesDestroyed != 12 {
		t.Errorf("combat %+v", r.Combat)
	}
	if r.Decks["finn"] != (DeckResult{3, 2}) || r.Decks["custom"] != (DeckResult{1, 0}) {
		t.Errorf("decks %+v", r.Decks)
	}
	if r.Cards.Played["corn-dog"] != 3 || r.Cards.Played["hot-shot"] != 1 || len(r.Cards.Played) != 2 {
		t.Errorf("cards %+v", r.Cards)
	}
}

func TestAnEmptyReportHasItsWholeShape(t *testing.T) {
	b, _ := json.Marshal(BuildReport(nil, false))
	for _, want := range []string{`"v":3`, `"started":{"total":0,"bot":0,"person":0}`, `"by_bot":{}`, `"by_type":{"building":0,"creature":0,"spell":0}`, `"decks":{}`, `"damage_dealt":0`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s is missing from %s", want, b)
		}
	}
	if !strings.Contains(string(b), `"cards":{"played":{}}`) {
		t.Errorf("an empty list of cards is missing from %s", b)
	}
}

func TestParseRangeReadsDatesAndRefusesTheRest(t *testing.T) {
	const today, since = "2026-12-08", "2026-12-01"
	ok := map[[2]string]*Range{
		{"", ""}:                     nil, // all time
		{"2026-12-03", "2026-12-05"}: {"2026-12-03", "2026-12-05"},
		{"2026-12-03", ""}:           {"2026-12-03", today}, // from alone runs to today
		{"", "2026-12-05"}:           {since, "2026-12-05"}, // to alone starts when counting began
		{"", "2026-11-20"}:           {"2026-11-20", "2026-11-20"},
		{"2026-12-08", "2026-12-08"}: {"2026-12-08", "2026-12-08"},
	}
	for in, want := range ok {
		got, err := ParseRange(in[0], in[1], today, since)
		if err != nil || (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%v: %v %v, want %v", in, got, err, want)
		}
	}
	for _, in := range [][2]string{{"x", ""}, {"2026-02-30", ""}, {"", "12/05/2026"}, {"2026-12-05", "2026-12-04"}, {"2000-01-01", "2026-12-08"}} {
		if _, err := ParseRange(in[0], in[1], today, since); err == nil {
			t.Errorf("%v was accepted", in)
		}
	}
	// the longest range is allowed, one day more is not
	if _, err := ParseRange("2016-12-08", "2026-12-08", today, since); err != nil {
		t.Errorf("a range of %d days: %v", MaxRangeDays, err)
	}
}

func TestListDaysFillsEveryDayOfTheRangeInOrder(t *testing.T) {
	days := map[string]map[string]int64{
		"2026-12-02": {GamesStarted: 3, GamesStarted + ".bot": 3, GamesCompleted: 2, CardsPlayed + ".creature": 10, Floops: 4},
		"2026-12-04": {GamesStarted: 1, GamesAbandoned: 1, DamageDealt: 50},
		"2026-11-01": {GamesStarted: 99}, // outside the range
	}
	got := ListDays(days, "2026-12-01", "2026-12-05")
	if len(got) != 5 || got[0].Day != "2026-12-01" || got[4].Day != "2026-12-05" {
		t.Fatalf("%+v", got)
	}
	if got[1].Started != 3 || got[1].Completed != 2 || got[1].Cards != 10 || got[1].Floops != 4 || got[3].Started != 1 || got[3].Abandoned != 1 || got[3].Damage != 50 {
		t.Errorf("%+v", got)
	}
	if got[0] != (Day{Day: "2026-12-01"}) || got[2] != (Day{Day: "2026-12-03"}) || got[4] != (Day{Day: "2026-12-05"}) {
		t.Errorf("a day with nothing is all zeros: %+v", got)
	}
	if sum := SumDays(days); sum[GamesStarted] != 103 {
		t.Errorf("sum %v", sum)
	}
}
