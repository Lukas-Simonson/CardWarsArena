package store

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
	"time"
)

var ctx = context.Background()

func open(t *testing.T) (*SQLite, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cardwars.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func user(t *testing.T, s Store, subject string) User {
	t.Helper()
	u, err := s.CreateUser(ctx, "github", subject, "Player "+subject, "")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestMigrationsRunOnceAndKeepData(t *testing.T) {
	s, path := open(t)
	u := user(t, s, "1")
	s.Close()
	again, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got, err := again.UserByIdentity(ctx, "github", "1")
	if err != nil || got.ID != u.ID {
		t.Fatalf("after reopening: %+v, %v", got, err)
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	var n int
	if err := again.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(files) {
		t.Errorf("%d migrations recorded (%v), want %d, one for each file", n, err, len(files))
	}
}

func TestUsers(t *testing.T) {
	s, _ := open(t)
	u := user(t, s, "42")
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(u.ID) {
		t.Errorf("id %q is not a version 4 UUID", u.ID)
	}
	if _, err := s.CreateUser(ctx, "github", "42", "Again", ""); !errors.Is(err, ErrExists) {
		t.Errorf("same identity twice: %v, want ErrExists", err)
	}
	if other, err := s.CreateUser(ctx, "discord", "42", "Other", ""); err != nil || other.ID == u.ID {
		t.Errorf("the same subject at another provider is another account: %+v, %v", other, err)
	}
	byID, err := s.User(ctx, u.ID)
	if err != nil || byID.DisplayName != "Player 42" || byID.Provider != "github" || byID.Subject != "42" {
		t.Errorf("User = %+v, %v", byID, err)
	}
	if _, err := s.UserByIdentity(ctx, "github", "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown identity: %v", err)
	}
	if err := s.SetDisplayName(ctx, u.ID, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.User(ctx, u.ID); got.DisplayName != "Renamed" {
		t.Errorf("display name %q", got.DisplayName)
	}
	if err := s.SetDisplayName(ctx, "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("renaming nobody: %v", err)
	}
}

func TestSessionsExpireAndCanBeDeleted(t *testing.T) {
	s, _ := open(t)
	u := user(t, s, "1")
	now := time.Now()
	live, dead := []byte("live-hash"), []byte("dead-hash")
	if err := s.CreateSession(ctx, u.ID, live, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, u.ID, dead, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if id, err := s.Session(ctx, live, now); err != nil || id != u.ID {
		t.Errorf("live session: %q, %v", id, err)
	}
	if _, err := s.Session(ctx, dead, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired session: %v", err)
	}
	if _, err := s.Session(ctx, []byte("unknown"), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown session: %v", err)
	}
	if n, err := s.DeleteExpiredSessions(ctx, now); err != nil || n != 1 {
		t.Errorf("purged %d (%v), want 1", n, err)
	}
	if err := s.DeleteSession(ctx, live); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, live, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted session still works: %v", err)
	}
}

func TestDecksBelongToTheirOwner(t *testing.T) {
	s, _ := open(t)
	a, b := user(t, s, "a"), user(t, s, "b")
	cards := []string{"pony", "pony", "husker-champion"}
	d, err := s.SaveDeck(ctx, Deck{Owner: a.ID, Name: "Ponies", Hero: "finn", Cards: cards})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == "" || d.Created.IsZero() || d.Updated.IsZero() {
		t.Fatalf("saved deck lacks id or times: %+v", d)
	}
	got, err := s.Deck(ctx, a.ID, d.ID)
	if err != nil || got.Name != "Ponies" || got.Hero != "finn" || !reflect.DeepEqual(got.Cards, cards) {
		t.Errorf("Deck = %+v, %v", got, err)
	}
	if _, err := s.Deck(ctx, b.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another player read the deck: %v", err)
	}
	if _, err := s.SaveDeck(ctx, Deck{ID: d.ID, Owner: b.ID, Name: "Stolen", Hero: "jake", Cards: cards}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another player overwrote the deck: %v", err)
	}
	if err := s.DeleteDeck(ctx, b.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another player deleted the deck: %v", err)
	}

	if got.Landscapes == nil || len(got.Landscapes) != 0 {
		t.Errorf("a deck with no chosen Landscapes has %#v, want an empty list", got.Landscapes)
	}
	chosen, err := s.SaveDeck(ctx, Deck{Owner: a.ID, Name: "Chosen", Hero: "finn", Cards: cards, Landscapes: []string{"icy_lands", "icy_lands", "cornfield", "cornfield"}})
	if err != nil {
		t.Fatal(err)
	}
	if back, err := s.Deck(ctx, a.ID, chosen.ID); err != nil || !reflect.DeepEqual(back.Landscapes, chosen.Landscapes) {
		t.Errorf("chosen Landscapes came back as %v (%v)", back.Landscapes, err)
	}
	if err := s.DeleteDeck(ctx, a.ID, chosen.ID); err != nil {
		t.Fatal(err)
	}

	d.Name, d.Cards = "Fewer ponies", []string{"pony"}
	updated, err := s.SaveDeck(ctx, d)
	if err != nil || updated.ID != d.ID || updated.Name != "Fewer ponies" || !reflect.DeepEqual(updated.Cards, []string{"pony"}) || updated.Updated.Before(updated.Created) {
		t.Errorf("update = %+v, %v", updated, err)
	}
	if _, err := s.SaveDeck(ctx, Deck{Owner: a.ID, Name: "Second", Hero: "jake", Cards: []string{}}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Decks(ctx, a.ID); err != nil || len(list) != 2 {
		t.Errorf("Decks = %d (%v), want 2", len(list), err)
	}
	if list, err := s.Decks(ctx, b.ID); err != nil || len(list) != 0 {
		t.Errorf("the other player's decks = %d (%v), want 0", len(list), err)
	}
	if err := s.DeleteDeck(ctx, a.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deck(ctx, a.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted deck: %v", err)
	}
}

func TestADeckNeedsARealOwner(t *testing.T) {
	s, _ := open(t)
	if _, err := s.SaveDeck(ctx, Deck{Owner: "nobody", Name: "x", Hero: "finn"}); err == nil {
		t.Error("a deck was saved for an unknown owner")
	}
}

func TestAnAvatarIsKeptAndCanBeRefreshed(t *testing.T) {
	s, _ := open(t)
	u, err := s.CreateUser(ctx, "github", "7", "Ada", "https://avatars.githubusercontent.com/u/7?v=4")
	if err != nil || u.AvatarURL != "https://avatars.githubusercontent.com/u/7?v=4" {
		t.Fatalf("CreateUser = %+v, %v", u, err)
	}
	if got, _ := s.UserByIdentity(ctx, "github", "7"); got.AvatarURL != u.AvatarURL {
		t.Errorf("read back %q", got.AvatarURL)
	}
	if err := s.SetAvatar(ctx, u.ID, "https://avatars.githubusercontent.com/u/7?v=5"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.User(ctx, u.ID); got.AvatarURL != "https://avatars.githubusercontent.com/u/7?v=5" {
		t.Errorf("after refresh %q", got.AvatarURL)
	}
	if err := s.SetAvatar(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.User(ctx, u.ID); got.AvatarURL != "" {
		t.Errorf("a person who removed their avatar still has %q", got.AvatarURL)
	}
	if err := s.SetAvatar(ctx, "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("setting the avatar of nobody: %v", err)
	}
}

func TestMigrationTwoKeepsExistingAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	u := user(t, s, "1")
	// Go back to a database as version 1 left it: no avatar column, and the second migration not recorded.
	if _, err := s.db.Exec(`ALTER TABLE profiles DROP COLUMN avatar_url`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM schema_migrations WHERE version = 2`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	again, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got, err := again.User(ctx, u.ID)
	if err != nil || got.DisplayName != u.DisplayName || got.AvatarURL != "" {
		t.Errorf("after migrating: %+v, %v", got, err)
	}
}

func TestStatsAddUpAndSurviveAReopen(t *testing.T) {
	s, path := open(t)
	if err := s.AddStats(ctx, map[string]int64{"floops": 5, "fights": 1}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddStats(ctx, map[string]int64{"floops": 2}, nil); err != nil {
		t.Fatal(err)
	}
	s.Close()
	again, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got, err := again.Stats(ctx)
	if err != nil || got["floops"] != 7 || got["fights"] != 1 || len(got) != 2 {
		t.Errorf("stats %v, %v", got, err)
	}
}

func TestTheStatsTableHoldsOnlyNamesAndNumbers(t *testing.T) {
	s, _ := open(t)
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info('stats')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		cols = append(cols, n)
	}
	if !reflect.DeepEqual(cols, []string{"name", "value"}) {
		t.Errorf("columns %v: nothing about a user, room or game belongs here", cols)
	}
}

func TestDailyStatsAddUpPerDayAndAreReadByRange(t *testing.T) {
	s, path := open(t)
	day := func(a, b int64) map[string]map[string]int64 {
		return map[string]map[string]int64{"2026-12-01": {"floops": a}, "2026-12-02": {"floops": b, "fights": 1}}
	}
	if err := s.AddStats(ctx, map[string]int64{"floops": 5}, day(2, 3)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddStats(ctx, map[string]int64{"floops": 2}, day(1, 1)); err != nil { // adds to the day, never overwrites it
		t.Fatal(err)
	}
	if first, err := s.FirstStatsDay(ctx); err != nil || first != "2026-12-01" {
		t.Errorf("first day %q %v", first, err)
	}
	s.Close()
	again, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	all, err := again.DailyStats(ctx, "", "")
	if err != nil || all["2026-12-01"]["floops"] != 3 || all["2026-12-02"]["floops"] != 4 || all["2026-12-02"]["fights"] != 2 || len(all) != 2 {
		t.Errorf("days %v %v", all, err)
	}
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{"2026-12-02", "2026-12-02", []string{"2026-12-02"}},
		{"2026-12-01", "2026-12-01", []string{"2026-12-01"}},
		{"2026-12-02", "", []string{"2026-12-02"}},
		{"", "2026-12-01", []string{"2026-12-01"}},
		{"2026-12-03", "2026-12-09", nil},
	} {
		got, _ := again.DailyStats(ctx, c.from, c.to)
		var days []string
		for d := range got {
			days = append(days, d)
		}
		sort.Strings(days)
		if !reflect.DeepEqual(days, c.want) {
			t.Errorf("%q..%q: %v, want %v", c.from, c.to, days, c.want)
		}
	}
	if total, _ := again.Stats(ctx); total["floops"] != 7 {
		t.Errorf("the all-time total is its own: %v", total)
	}
}

func TestFirstStatsDayOfAnEmptyStoreIsNone(t *testing.T) {
	s, _ := open(t)
	if first, err := s.FirstStatsDay(ctx); err != nil || first != "" {
		t.Errorf("%q %v", first, err)
	}
}

func TestTheDailyStatsTableHoldsOnlyADayANameAndANumber(t *testing.T) {
	s, _ := open(t)
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info('stats_daily') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		cols = append(cols, n)
	}
	if !reflect.DeepEqual(cols, []string{"day", "name", "value"}) {
		t.Errorf("columns %v: nothing about a user, room or game belongs here", cols)
	}
}

func TestADeckKeepsWhenItWasPlayedAndThePlayerTheirShelfSettings(t *testing.T) {
	s, _ := open(t)
	a, b := user(t, s, "a"), user(t, s, "b")
	d, err := s.SaveDeck(ctx, Deck{Owner: a.ID, Name: "Ponies", Hero: "finn", Cards: []string{"pony"}})
	if err != nil || !d.LastPlayed.IsZero() {
		t.Fatalf("a new deck: %+v, %v", d, err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.MarkDeckPlayed(ctx, a.ID, d.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDeckPlayed(ctx, b.ID, d.ID, at); !errors.Is(err, ErrNotFound) {
		t.Errorf("another player marked it: %v", err)
	}
	got, _ := s.Deck(ctx, a.ID, d.ID)
	if !got.LastPlayed.Equal(at) {
		t.Errorf("last played %v, want %v", got.LastPlayed, at)
	}
	if again, err := s.SaveDeck(ctx, Deck{ID: d.ID, Owner: a.ID, Name: "Ponies II", Hero: "finn", Cards: []string{"pony"}}); err != nil || !again.LastPlayed.Equal(at) {
		t.Errorf("saving the deck again changed when it was played: %+v, %v", again, err)
	}

	p, err := s.DeckPrefs(ctx, a.ID)
	if err != nil || p.Favorites == nil || p.Played == nil || p.HideStarters || p.Sort != "" {
		t.Fatalf("defaults: %+v, %v", p, err)
	}
	want := DeckPrefs{Favorites: []string{"my:" + d.ID}, HideStarters: true, Sort: "recent", Played: map[string]int64{"Finn Vs Jake Finn's Deck": 5}}
	if err := s.SetDeckPrefs(ctx, a.ID, want); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeckPrefs(ctx, a.ID, want); err != nil { // replaces
		t.Fatal(err)
	}
	if got, err := s.DeckPrefs(ctx, a.ID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("settings %+v, %v, want %+v", got, err, want)
	}
	if got, _ := s.DeckPrefs(ctx, b.ID); len(got.Favorites) != 0 || got.HideStarters {
		t.Errorf("another player's settings are %+v", got)
	}
}
