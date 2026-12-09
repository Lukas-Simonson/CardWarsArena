package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver: the server stays a static binary
)

//go:embed migrations/*.sql
var migrations embed.FS

// SQLite is a Store in one SQLite file.
type SQLite struct{ db *sql.DB }

var _ Store = (*SQLite)(nil)

// OpenSQLite opens (creating it if needed) the database at path and brings its
// schema up to date.
func OpenSQLite(path string) (*SQLite, error) {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "temp_store(memory)") // the container's root filesystem is read-only
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	// One connection: SQLite has a single writer anyway, and this makes "database is locked" impossible.
	db.SetMaxOpenConns(1)
	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLite) Close() error { return s.db.Close() }

// migrate applies, in order and once each, the files in migrations/. The
// version is the number the file name starts with. A migration never changes
// after it has shipped; a change is a new file.
func (s *SQLite) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("store: migrations table: %w", err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		base := name[strings.LastIndex(name, "/")+1:]
		version, err := strconv.Atoi(strings.SplitN(base, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("store: migration %s: name must start with a number", base)
		}
		var done int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", base, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied) VALUES (?, ?)`, version, time.Now().Unix()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) CreateUser(ctx context.Context, provider, subject, displayName, avatarURL string) (User, error) {
	id, err := newID()
	if err != nil {
		return User{}, err
	}
	now := time.Now().Truncate(time.Second)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, provider, subject, created) VALUES (?, ?, ?, ?)`, id, provider, subject, now.Unix()); err != nil {
		if isUnique(err) {
			return User{}, ErrExists
		}
		return User{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO profiles (user_id, display_name, avatar_url) VALUES (?, ?, ?)`, id, displayName, avatarURL); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return User{ID: id, Provider: provider, Subject: subject, DisplayName: displayName, AvatarURL: avatarURL, Created: now}, nil
}

const userSelect = `SELECT u.id, u.provider, u.subject, p.display_name, p.avatar_url, u.created FROM users u JOIN profiles p ON p.user_id = u.id`

func scanUser(row *sql.Row) (User, error) {
	var u User
	var created int64
	err := row.Scan(&u.ID, &u.Provider, &u.Subject, &u.DisplayName, &u.AvatarURL, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.Created = time.Unix(created, 0)
	return u, err
}

func (s *SQLite) UserByIdentity(ctx context.Context, provider, subject string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.provider = ? AND u.subject = ?`, provider, subject))
}

func (s *SQLite) User(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+` WHERE u.id = ?`, id))
}

func (s *SQLite) SetDisplayName(ctx context.Context, id, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE profiles SET display_name = ? WHERE user_id = ?`, name, id)
	return affected(res, err)
}

func (s *SQLite) SetAvatar(ctx context.Context, id, avatarURL string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE profiles SET avatar_url = ? WHERE user_id = ?`, avatarURL, id)
	return affected(res, err)
}

func (s *SQLite) CreateSession(ctx context.Context, userID string, tokenHash []byte, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created, expires) VALUES (?, ?, ?, ?)`,
		tokenHash, userID, time.Now().Unix(), expires.Unix())
	return err
}

func (s *SQLite) Session(ctx context.Context, tokenHash []byte, now time.Time) (string, error) {
	var userID string
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM sessions WHERE token_hash = ? AND expires > ?`, tokenHash, now.Unix()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return userID, err
}

func (s *SQLite) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *SQLite) DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires <= ?`, now.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (s *SQLite) SaveDeck(ctx context.Context, d Deck) (Deck, error) {
	cards, err := json.Marshal(d.Cards)
	if err != nil {
		return Deck{}, err
	}
	if d.Landscapes == nil {
		d.Landscapes = []string{}
	}
	lands, err := json.Marshal(d.Landscapes)
	if err != nil {
		return Deck{}, err
	}
	now := time.Now().Truncate(time.Second)
	if d.ID == "" {
		if d.ID, err = newID(); err != nil {
			return Deck{}, err
		}
		d.Created, d.Updated = now, now
		_, err = s.db.ExecContext(ctx, `INSERT INTO decks (id, owner, name, hero, cards, landscapes, created, updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			d.ID, d.Owner, d.Name, d.Hero, string(cards), string(lands), now.Unix(), now.Unix())
		return d, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE decks SET name = ?, hero = ?, cards = ?, landscapes = ?, updated = ? WHERE id = ? AND owner = ?`,
		d.Name, d.Hero, string(cards), string(lands), now.Unix(), d.ID, d.Owner)
	if err := affected(res, err); err != nil {
		return Deck{}, err
	}
	return s.Deck(ctx, d.Owner, d.ID)
}

const deckSelect = `SELECT id, owner, name, hero, cards, landscapes, created, updated, last_played FROM decks`

type scanner interface{ Scan(...any) error }

func scanDeck(row scanner) (Deck, error) {
	var d Deck
	var cards, lands string
	var created, updated, played int64
	if err := row.Scan(&d.ID, &d.Owner, &d.Name, &d.Hero, &cards, &lands, &created, &updated, &played); err != nil {
		return Deck{}, err
	}
	if err := json.Unmarshal([]byte(cards), &d.Cards); err != nil {
		return Deck{}, fmt.Errorf("store: deck %s: %w", d.ID, err)
	}
	if err := json.Unmarshal([]byte(lands), &d.Landscapes); err != nil {
		return Deck{}, fmt.Errorf("store: deck %s: %w", d.ID, err)
	}
	d.Created, d.Updated = time.Unix(created, 0), time.Unix(updated, 0)
	if played > 0 {
		d.LastPlayed = time.Unix(played, 0)
	}
	return d, nil
}

func (s *SQLite) Deck(ctx context.Context, owner, id string) (Deck, error) {
	d, err := scanDeck(s.db.QueryRowContext(ctx, deckSelect+` WHERE id = ? AND owner = ?`, id, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return Deck{}, ErrNotFound
	}
	return d, err
}

func (s *SQLite) Decks(ctx context.Context, owner string) ([]Deck, error) {
	rows, err := s.db.QueryContext(ctx, deckSelect+` WHERE owner = ? ORDER BY updated DESC, id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deck
	for rows.Next() {
		d, err := scanDeck(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *SQLite) MarkDeckPlayed(ctx context.Context, owner, id string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE decks SET last_played = ? WHERE id = ? AND owner = ?`, at.Unix(), id, owner)
	return affected(res, err)
}

func (s *SQLite) DeckPrefs(ctx context.Context, owner string) (DeckPrefs, error) {
	p := DeckPrefs{Favorites: []string{}, Played: map[string]int64{}}
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM deck_prefs WHERE user_id = ?`, owner).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return DeckPrefs{Favorites: []string{}, Played: map[string]int64{}}, fmt.Errorf("store: deck prefs of %s: %w", owner, err)
	}
	if p.Favorites == nil {
		p.Favorites = []string{}
	}
	if p.Played == nil {
		p.Played = map[string]int64{}
	}
	return p, nil
}

func (s *SQLite) SetDeckPrefs(ctx context.Context, owner string, p DeckPrefs) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO deck_prefs (user_id, data) VALUES (?, ?) ON CONFLICT(user_id) DO UPDATE SET data = excluded.data`, owner, string(data))
	return err
}

func (s *SQLite) DeleteDeck(ctx context.Context, owner, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM decks WHERE id = ? AND owner = ?`, id, owner)
	return affected(res, err)
}

// affected turns "changed no rows" into ErrNotFound.
func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// AddStats adds each delta to the stored total of that name (starting it at zero), and each day's deltas to that day's counters, all or
// nothing: the totals and the days never disagree about what was written.
func (s *SQLite) AddStats(ctx context.Context, delta map[string]int64, days map[string]map[string]int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for name, n := range delta {
		if _, err := tx.ExecContext(ctx, `INSERT INTO stats (name, value) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET value = value + excluded.value`, name, n); err != nil {
			return err
		}
	}
	for day, counters := range days {
		for name, n := range counters {
			if _, err := tx.ExecContext(ctx, `INSERT INTO stats_daily (day, name, value) VALUES (?, ?, ?) ON CONFLICT(day, name) DO UPDATE SET value = value + excluded.value`, day, name, n); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// DailyStats is the stored counters of every day from..to (YYYY-MM-DD, inclusive; "" leaves that end open): day, then name, then value.
func (s *SQLite) DailyStats(ctx context.Context, from, to string) (map[string]map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT day, name, value FROM stats_daily WHERE (?1 = '' OR day >= ?1) AND (?2 = '' OR day <= ?2)`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int64{}
	for rows.Next() {
		var day, name string
		var v int64
		if err := rows.Scan(&day, &name, &v); err != nil {
			return nil, err
		}
		if out[day] == nil {
			out[day] = map[string]int64{}
		}
		out[day][name] = v
	}
	return out, rows.Err()
}

// FirstStatsDay is the earliest day with any stored counter, or "" when there is none.
func (s *SQLite) FirstStatsDay(ctx context.Context) (string, error) {
	var day sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(day) FROM stats_daily`).Scan(&day); err != nil {
		return "", err
	}
	return day.String, nil
}

// Stats is every stored total.
func (s *SQLite) Stats(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, value FROM stats`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var name string
		var v int64
		if err := rows.Scan(&name, &v); err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, rows.Err()
}
