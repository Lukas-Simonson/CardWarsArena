package stats

import (
	"sort"
	"strings"
	"time"
)

// Version is the version of the report's shape, sent as "v". It changes when a field is renamed or moved, or added.
// Version 3 added since, range and days (all optional), so a reader of version 2 keeps working.
const Version = 3

// Report is what GET /api/stats answers: the counters, grouped by topic so the shape explains them. The totals have a
// fixed shape (a counter that has not happened yet is 0), while what grows with the game (per bot, per deck, per
// card) is sparse. Adding a stat is one more counter name in events.go and one place here.
type Report struct {
	V    int  `json:"v"`
	Kept bool `json:"kept"` // whether the totals survive a restart (the server has a database)
	// Since is the first day that is counted by day (YYYY-MM-DD, UTC). The all-time totals also hold what came before, which has
	// no days, so a range that starts earlier only has what is counted from here.
	Since string `json:"since,omitempty"`
	// Range is set when the answer is for a range of days rather than all time: from and to, inclusive, in UTC.
	Range *Range `json:"range,omitempty"`
	// Days is the trend, one row for each day of the range (zero where nothing happened), asked for with daily=1.
	Days []Day `json:"days,omitempty"`

	Games struct {
		Started   Split `json:"started"`
		Completed Split `json:"completed"` // reached a winner
		Abandoned int64 `json:"abandoned"` // a player left, or the room closed, before a winner
	} `json:"games"`

	Results struct {
		PlayerWins int64 `json:"player_wins"` // games against the bot that the player won
		BotWins    struct {
			Total int64            `json:"total"`
			ByBot map[string]int64 `json:"by_bot"`
		} `json:"bot_wins"`
	} `json:"results"`

	Plays struct {
		Cards struct {
			Total  int64            `json:"total"`
			ByType map[string]int64 `json:"by_type"` // creature, spell, building
		} `json:"cards"`
		Floops        int64 `json:"floops"`
		Fights        int64 `json:"fights"`
		HeroAbilities int64 `json:"hero_abilities"`
	} `json:"plays"`

	Combat struct {
		DamageDealt        int64 `json:"damage_dealt"` // to Creatures and to players
		CreaturesDestroyed int64 `json:"creatures_destroyed"`
	} `json:"combat"`

	// Decks are by the starter deck's Hero, or "custom" for everything players built.
	Decks map[string]DeckResult `json:"decks"`

	// Cards grows with the card pool: only cards that have been played are listed.
	Cards CardDetail `json:"cards"`
}

// Split is a count in all and by kind of game.
type Split struct {
	Total  int64 `json:"total"`
	Bot    int64 `json:"bot"`
	Person int64 `json:"person"`
}

// DeckResult is how often a deck was played and won.
type DeckResult struct {
	Started int64 `json:"started"`
	Won     int64 `json:"won"`
}

// CardDetail is the per-card counts.
type CardDetail struct {
	Played map[string]int64 `json:"played"` // by card id
}

// BuildReport groups the counters into a Report.
func BuildReport(totals map[string]int64, kept bool) Report {
	var r Report
	r.V, r.Kept = Version, kept
	r.Results.BotWins.ByBot = map[string]int64{}
	r.Plays.Cards.ByType = map[string]int64{"creature": 0, "spell": 0, "building": 0}
	r.Decks = map[string]DeckResult{}
	r.Cards.Played = map[string]int64{}
	for name, n := range totals {
		base, rest, _ := strings.Cut(name, ".")
		switch base {
		case GamesStarted:
			r.Games.Started.add(rest, n)
		case GamesCompleted:
			r.Games.Completed.add(rest, n)
		case GamesAbandoned:
			r.Games.Abandoned = n
		case PlayerWins:
			r.Results.PlayerWins = n
		case BotWins:
			if rest == "" {
				r.Results.BotWins.Total = n
			} else {
				r.Results.BotWins.ByBot[rest] = n
			}
		case CardsPlayed:
			r.Plays.Cards.ByType[rest] = n
			r.Plays.Cards.Total += n
		case CardPlayed:
			r.Cards.Played[rest] = n
		case Floops:
			r.Plays.Floops = n
		case Fights:
			r.Plays.Fights = n
		case HeroAbilities:
			r.Plays.HeroAbilities = n
		case DamageDealt:
			r.Combat.DamageDealt = n
		case CreaturesDestroyed:
			r.Combat.CreaturesDestroyed = n
		case DeckStarted:
			d := r.Decks[rest]
			d.Started = n
			r.Decks[rest] = d
		case DeckWon:
			d := r.Decks[rest]
			d.Won = n
			r.Decks[rest] = d
		}
	}
	return r
}

// add puts n in the total, or in the kind of game the name ends with.
func (s *Split) add(kind string, n int64) {
	switch kind {
	case "":
		s.Total = n
	case "bot":
		s.Bot = n
	case "person":
		s.Person = n
	}
}

// Range is a span of days, inclusive, as YYYY-MM-DD in UTC.
type Range struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Day is one day of the trend: the figures worth drawing as a line, not the whole report.
type Day struct {
	Day       string `json:"day"`
	Started   int64  `json:"games_started"`
	Completed int64  `json:"games_completed"`
	Abandoned int64  `json:"games_abandoned"`
	Cards     int64  `json:"cards_played"`
	Floops    int64  `json:"floops"`
	Fights    int64  `json:"fights"`
	Damage    int64  `json:"damage_dealt"`
	Destroyed int64  `json:"creatures_destroyed"`
}

// MaxRangeDays is the longest range that can be asked for.
const MaxRangeDays = 3660

// SumDays adds every day's counters together: the totals of a range, in the form BuildReport takes.
func SumDays(days map[string]map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for _, counters := range days {
		for name, n := range counters {
			out[name] += n
		}
	}
	return out
}

// ListDays is the trend for from..to inclusive, one row per day in order, zero where there are no counters. from and to must be
// valid days with from not after to (see ParseRange); at most MaxRangeDays are listed.
func ListDays(days map[string]map[string]int64, from, to string) []Day {
	start, _ := time.Parse(DayFormat, from)
	end, _ := time.Parse(DayFormat, to)
	var out []Day
	for d := start; !d.After(end) && len(out) < MaxRangeDays; d = d.AddDate(0, 0, 1) {
		key := d.Format(DayFormat)
		r := BuildReport(days[key], false)
		out = append(out, Day{Day: key, Started: r.Games.Started.Total, Completed: r.Games.Completed.Total, Abandoned: r.Games.Abandoned,
			Cards: r.Plays.Cards.Total, Floops: r.Plays.Floops, Fights: r.Plays.Fights, Damage: r.Combat.DamageDealt, Destroyed: r.Combat.CreaturesDestroyed})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// ParseRange reads the from and to of a request (either may be empty). Both empty is all time (nil). From alone runs to today,
// and to alone from since (or to itself when there is no since). It refuses a date that is not YYYY-MM-DD, a from after the to,
// and a range longer than MaxRangeDays, with a message for whoever asked.
func ParseRange(from, to, today, since string) (*Range, error) {
	if from == "" && to == "" {
		return nil, nil
	}
	if to == "" {
		to = today
	}
	if from == "" {
		from = since
		if from == "" || from > to {
			from = to
		}
	}
	f, err := time.Parse(DayFormat, from)
	if err != nil {
		return nil, errBadDay("from", from)
	}
	t, err := time.Parse(DayFormat, to)
	if err != nil {
		return nil, errBadDay("to", to)
	}
	if f.After(t) {
		return nil, rangeError("from is after to")
	}
	if t.Sub(f) > time.Duration(MaxRangeDays-1)*24*time.Hour {
		return nil, rangeError("the range is longer than 3660 days")
	}
	return &Range{From: f.Format(DayFormat), To: t.Format(DayFormat)}, nil
}

type rangeError string

func (e rangeError) Error() string { return string(e) }
func errBadDay(name, v string) error {
	return rangeError(name + " is not a date like 2026-12-31: " + v)
}
