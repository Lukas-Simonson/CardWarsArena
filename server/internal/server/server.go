// Package server hosts matches over WebSocket: rooms, seats, a bot opponent,
// and per-player views so a client never receives hidden information.
package server

import (
	"cardwars/internal/problem"
	"cardwars/internal/stats"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"cardwars/internal/auth"
	"cardwars/internal/bot"
	"cardwars/internal/card"
	"cardwars/internal/decks"
	"cardwars/internal/engine"
	"cardwars/internal/store"
)

// Config holds server settings. The zero value is usable once DataDir or
// Catalog is set.
type Config struct {
	DataDir  string        // directory with cards/, effects/ and i18n/ (ignored if Catalog is set)
	Catalog  card.Catalog  // preloaded catalog (tests)
	Locales  card.Locales  // translations of the card data, from DataDir/i18n unless set; nil means English only
	BotDelay time.Duration // pause between the bot's moves, so clients can animate
	MaxRooms int           // default 1000
	// Per-connection message limit: Burst messages at once, refilling at
	// MessagesPerSecond. Defaults 40 and 20; far above what a person produces.
	MessagesPerSecond float64
	Burst             float64
	RoomTTL           time.Duration // idle rooms are removed after this long; default 30m
	// AllowSeed lets clients choose the shuffle seed. Development only: a
	// known seed lets a player predict the opponent's deck order.
	AllowSeed bool
	// AllowUnmodelled permits decks with cards whose rules are not modelled
	// (their text is ignored). Development only.
	AllowUnmodelled bool
	// OriginPatterns lists extra browser origins allowed to open a WebSocket
	// and to read the JSON API (host patterns such as "localhost:*").
	// Same-origin and non-browser clients are always allowed.
	OriginPatterns []string
	// Auth says who is signed in; nil means nobody ever is (auth.None).
	Auth auth.Authenticator
	// Store keeps accounts and decks; nil means nothing is kept and the saved-deck API is off.
	Store store.Store
	// Feedback turns on the home screen's links to the project's feedback forms and repository.
	Feedback bool
	// Stats counts the shared totals behind /api/stats; nil turns them off. Games of a development server
	// (AllowSeed or AllowUnmodelled) are never counted: they are not real matches.
	Stats  *stats.Counters
	Logger *slog.Logger
	// DisableSandbox turns off sandbox rooms (rooms that start from a scenario and accept edits). They are safe to
	// leave on: nothing in one is counted and no normal room can become one.
	DisableSandbox bool
	// Aliases are the ids cards used to have (data/aliases.json, loaded from DataDir unless set); a scenario may use them.
	Aliases card.Aliases
	// MaxSandboxes caps sandbox rooms in all (default 100) and MaxSandboxesPerAddr per address (default 5).
	MaxSandboxes        int
	MaxSandboxesPerAddr int
}

// Server is the HTTP handler and room registry.
type Server struct {
	cfg   Config
	cat   card.Catalog
	decks []decks.Info
	log   *slog.Logger

	mu    sync.Mutex
	rooms map[string]*Room
	// dataVersion is the version of the card data (card.Version), which exports are stamped with.
	dataVersion string
	// sandboxes counts the sandbox rooms, in all and per address.
	sandboxes       int
	sandboxesByAddr map[string]int
}

// New loads the card data and prepares a server.
func New(cfg Config) (*Server, error) {
	if cfg.Catalog == nil {
		cat, err := card.Load(cfg.DataDir)
		if err != nil {
			return nil, err
		}
		cfg.Catalog = cat
		if cfg.Aliases == nil {
			if cfg.Aliases, err = card.LoadAliases(cfg.DataDir, cat); err != nil {
				return nil, err
			}
		}
		if cfg.Locales == nil {
			if cfg.Locales, err = card.LoadLocales(cfg.DataDir); err != nil {
				return nil, err
			}
		}
	}
	if cfg.MaxRooms == 0 {
		cfg.MaxRooms = 1000
	}
	if cfg.MaxSandboxes == 0 {
		cfg.MaxSandboxes = 100
	}
	if cfg.MaxSandboxesPerAddr == 0 {
		cfg.MaxSandboxesPerAddr = 5
	}
	if cfg.MessagesPerSecond == 0 {
		cfg.MessagesPerSecond = 20
	}
	if cfg.Burst == 0 {
		cfg.Burst = 40
	}
	if cfg.RoomTTL == 0 {
		cfg.RoomTTL = 30 * time.Minute
	}
	if cfg.Auth == nil {
		cfg.Auth = auth.None()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(discard{}, nil))
	}
	return &Server{cfg: cfg, dataVersion: card.Version(cfg.Catalog), cat: cfg.Catalog, decks: decks.Find(cfg.Catalog), log: cfg.Logger, rooms: map[string]*Room{}, sandboxesByAddr: map[string]int{}}, nil
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// Run removes idle rooms until ctx ends.
func (s *Server) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.sweep(now)
		}
	}
}

// sweep closes rooms nobody has touched within the TTL.
func (s *Server) sweep(now time.Time) {
	s.mu.Lock()
	var stale []*Room
	for _, r := range s.rooms {
		r.mu.Lock()
		if now.Sub(r.touched) > s.cfg.RoomTTL {
			stale = append(stale, r)
		}
		r.mu.Unlock()
	}
	s.mu.Unlock()
	for _, r := range stale {
		r.close(ReasonExpired, "")
	}
}

// counters is where this server counts, or nil when stats are off or this is a development server.
func (s *Server) counters() *stats.Counters {
	if s.cfg.AllowSeed || s.cfg.AllowUnmodelled {
		return nil
	}
	return s.cfg.Stats
}

func (s *Server) removeRoom(r *Room) {
	s.mu.Lock()
	if _, ok := s.rooms[r.id]; ok && r.sandbox {
		s.sandboxes--
		if s.sandboxesByAddr[r.addr]--; s.sandboxesByAddr[r.addr] <= 0 {
			delete(s.sandboxesByAddr, r.addr)
		}
	}
	delete(s.rooms, r.id)
	s.mu.Unlock()
}

// RoomCount reports how many rooms exist (for tests and metrics).
func (s *Server) RoomCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rooms)
}

func (s *Server) room(code string) *Room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rooms[strings.ToUpper(strings.TrimSpace(code))]
}

// deckFor resolves and checks a deck query.
func (s *Server) deckFor(query string) (decks.Info, error) {
	d, err := decks.Pick(s.decks, query)
	if err != nil {
		return d, failBecause(ErrUnknownDeck, err)
	}
	ok := d.LandOK && len(d.Cards) >= engine.MinDeckSize && (d.Modelled == d.Distinct || s.cfg.AllowUnmodelled)
	if !ok {
		return d, fail(ErrDeckNotReady, d.Key()+" cannot be played yet", "deck", d.Name)
	}
	return d, nil
}

// botDeckFor picks the computer's deck: the one asked for, or the next
// playable deck after the player's.
func (s *Server) botDeckFor(user *store.User, query string, player decks.Info) (decks.Info, error) {
	if query != "" {
		return s.resolveDeck(user, query) // a starter deck, or one of the player's own as "my:<id>"
	}
	var playable []decks.Info
	for _, d := range s.decks {
		if _, err := s.deckFor(d.Key()); err == nil {
			playable = append(playable, d)
		}
	}
	for i, d := range playable {
		if d.Key() == player.Key() {
			return playable[(i+1)%len(playable)], nil
		}
	}
	if len(playable) > 0 { // the player has a deck of their own: any starter will do
		return playable[0], nil
	}
	return decks.Info{}, failBecause(ErrUnknownDeck, problem.New("no_bot_deck", "no deck available for the bot"))
}

// avatarOf is a signed-in player's picture, or "" for a guest.
func avatarOf(u *store.User) string {
	if u == nil {
		return ""
	}
	return u.AvatarURL
}

func cleanName(n, fallback string) string {
	n = strings.TrimSpace(n)
	var b strings.Builder
	for _, r := range n {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

// create makes a room with the client in seat 0.
func (s *Server) create(sink Sink, user *store.User, m ClientMsg) (*Room, string, error) {
	deck, err := s.resolveDeck(user, m.Deck)
	if err != nil {
		return nil, "", err
	}
	s.markPlayed(user, m.Deck)
	var botDeck decks.Info
	var opponent bot.Bot
	if m.VsBot {
		if opponent, err = bot.New(m.Bot); err != nil {
			return nil, "", failBecause(ErrBadRequest, err)
		}
		if botDeck, err = s.botDeckFor(user, m.BotDeck, deck); err != nil {
			return nil, "", err
		}
	}
	seed := randomSeed()
	if m.Seed != nil && s.cfg.AllowSeed {
		seed = *m.Seed
	}

	s.mu.Lock()
	if len(s.rooms) >= s.cfg.MaxRooms {
		s.mu.Unlock()
		return nil, "", fail(ErrServerFull, "too many games in progress; try again later")
	}
	id := newRoomCode()
	for s.rooms[id] != nil {
		id = newRoomCode()
	}
	r := &Room{id: id, srv: s, vsBot: m.VsBot, bot: opponent, botName: botName(m.Bot), seed: seed, touched: time.Now(), onClose: s.removeRoom}
	host := &seat{name: cleanName(m.Name, "Player"), avatar: avatarOf(user), token: newToken(), deck: deck, sink: sink}
	r.seats[0] = host
	if m.VsBot {
		r.seats[1] = &seat{name: "Bot", isBot: true, deck: botDeck}
		if err := r.startLocked(); err != nil {
			s.mu.Unlock()
			return nil, "", failBecause(ErrBadRequest, err)
		}
	}
	s.rooms[id] = r
	s.mu.Unlock()

	r.mu.Lock()
	sink.Send(r.joinedMsg(0))
	if m.VsBot {
		r.broadcastLocked(nil)
		r.kickBotLocked()
	} else {
		sink.Send(ServerMsg{Type: MsgWaiting, Room: r.id})
	}
	r.mu.Unlock()
	return r, host.token, nil
}

// createSandbox makes a sandbox room from a scenario, with the client in seat 0. The game exists at once, so the host can
// play their seat before anyone joins the other; the scenario is checked first and nothing is created if it is refused.
func (s *Server) createSandbox(sink Sink, user *store.User, addr string, m ClientMsg) (*Room, string, error) {
	if s.cfg.DisableSandbox {
		return nil, "", fail(ErrSandboxOff, "this server has no sandbox rooms")
	}
	sc, err := engine.DecodeScenario(m.Scenario)
	if err != nil {
		return nil, "", scenarioError(err)
	}
	// With a log the game is built by replaying it: an imported recording, or a fork. An entry that cannot be applied
	// is named, and nothing is created. The recording's stamps (the card data it was made with and where it ended) are
	// checked, and what is off is said as warnings, not refused.
	rec := &engine.Recording{Version: engine.RecordingVersion, DataVersion: m.DataVersion, End: m.End, Scenario: m.Scenario, Log: m.Log}
	g, _, err := rec.Play(s.cat, s.sandboxConfig())
	if err != nil {
		return nil, "", scenarioError(err)
	}

	s.mu.Lock()
	switch {
	case len(s.rooms) >= s.cfg.MaxRooms || s.sandboxes >= s.cfg.MaxSandboxes:
		s.mu.Unlock()
		return nil, "", fail(ErrServerFull, "too many games in progress; try again later")
	case s.sandboxesByAddr[addr] >= s.cfg.MaxSandboxesPerAddr:
		s.mu.Unlock()
		return nil, "", fail(ErrRateLimited, "too many sandbox rooms from this address; close one first")
	}
	id := newRoomCode()
	for s.rooms[id] != nil {
		id = newRoomCode()
	}
	r := &Room{id: id, srv: s, sandbox: true, addr: addr, g: g, scenario: sc, scenarioRaw: append(json.RawMessage(nil), m.Scenario...), log: append([]engine.LogEntry(nil), m.Log...), seed: sc.Seed, touched: time.Now(), onClose: s.removeRoom}
	host := &seat{name: cleanName(m.Name, "Player"), avatar: avatarOf(user), token: newToken(), sink: sink}
	r.seats[0] = host
	s.rooms[id] = r
	s.sandboxes++
	s.sandboxesByAddr[addr]++
	s.mu.Unlock()

	r.mu.Lock()
	joined := r.joinedMsg(0)
	joined.Warnings = g.Warnings()
	sink.Send(joined)
	r.broadcastLocked(nil)
	r.mu.Unlock()
	return r, host.token, nil
}

// sandboxConfig is the rules switches of a sandbox game, which a replay must use again.
func (s *Server) sandboxConfig() engine.Config {
	return engine.Config{AllowUnimplemented: s.cfg.AllowUnmodelled, Aliases: s.cfg.Aliases, DataVersion: s.dataVersion}
}

// scenarioError reports a refused scenario or edit: the first problem is the reason, and params.problems has them all.
func scenarioError(err error) error {
	var re *engine.ReplayError
	if errors.As(err, &re) {
		text := "log entry %d could not be applied: %v"
		if re.DataChanged {
			text += " (this recording was made with other card data, which is a likely reason)"
		}
		return &roomError{ErrBadLog, problem.Newf("log_entry_failed", text, []any{re.Index + 1, re.Err}, "index", re.Index, "detail", re.Err.Error(), "data_changed", re.DataChanged)}
	}
	var se *engine.ScenarioError
	if !errors.As(err, &se) || len(se.Problems) == 0 {
		return failBecause(ErrBadScenario, err)
	}
	first := se.Problems[0]
	params := map[string]any{}
	for k, v := range first.Params {
		params[k] = v
	}
	params["problems"] = se.Problems
	return &roomError{ErrBadScenario, &problem.Problem{Code: first.Code, Params: params, Text: first.Text}}
}

// Handler serves the WebSocket endpoint, the JSON API and the debug page.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /api/decks", s.handleDecks)
	mux.HandleFunc("GET /api/cards", s.handleCards)
	mux.HandleFunc("GET /api/bots", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"default": bot.Default, "bots": bot.Names()})
	})
	mux.HandleFunc("GET /api/feedback", s.handleFeedback)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	s.cfg.Auth.Routes(mux)
	s.mountMyDecks(mux)
	mux.HandleFunc("GET /ws", s.handleWS)
	mux.HandleFunc("GET /{$}", s.handleDebugPage)
	return s.withCORS(mux)
}

// originAllowed reports whether a browser origin may read our API: the same
// host, or one matching OriginPatterns ("localhost:*").
func (s *Server) originAllowed(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, host) {
		return true
	}
	for _, p := range s.cfg.OriginPatterns {
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(u.Host)); ok {
			return true
		}
	}
	return false
}

// withCORS lets pages served from an allowed origin (a separate web client)
// read the JSON API, with its cookies, so a signed-in player is recognised.
// WebSocket origins are checked by the upgrade itself.
func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if o := r.Header.Get("Origin"); o != "" && s.originAllowed(o, r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			if r.Method == http.MethodOptions { // a browser asking before it sends JSON or a PUT/DELETE
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// handleDecks lists the preconstructed decks. With ?lang=<tag> each also carries its words in that language: title,
// owner_title and set_title, where the card data has translations (the English name stays, and is the deck's identity).
func (s *Server) handleDecks(w http.ResponseWriter, r *http.Request) {
	type apiDeck struct {
		decks.Info
		Title      string `json:"title,omitempty"`
		OwnerTitle string `json:"owner_title,omitempty"`
		SetTitle   string `json:"set_title,omitempty"`
	}
	lang := r.URL.Query().Get("lang")
	list := make([]apiDeck, 0, len(s.decks))
	for _, d := range s.decks {
		_, err := s.deckFor(d.Key())
		d.Ready = err == nil // what this server will accept, not just the strict rule
		out := apiDeck{Info: d}
		if tr, ok := s.cfg.Locales.Deck(d.Set, d.Name, lang); ok {
			out.Title, out.OwnerTitle, out.SetTitle = tr.Title, tr.Owner, tr.Set
		}
		list = append(list, out)
	}
	setContentLanguage(w, lang, s.cfg.Locales)
	writeJSON(w, list)
}

// setContentLanguage says which language the answer is in (the best the data has for what was asked) and that the
// answer depends on the request's lang.
func setContentLanguage(w http.ResponseWriter, lang string, l card.Locales) {
	w.Header().Add("Vary", "Accept-Language")
	for _, t := range card.Chain(lang) {
		if l[t] != nil {
			w.Header().Set("Content-Language", t)
			return
		}
	}
	w.Header().Set("Content-Language", "en")
}

// handleCards lists every card. With ?lang=<tag> the name, rules text, flavour text, ruling and picture are the ones in
// that language where the card data has them (fr-CA falls back to fr, then English); name_en is the English name when
// the name differs, so a deck list in either language can be read.
func (s *Server) handleCards(w http.ResponseWriter, r *http.Request) {
	type apiCard struct {
		*card.Card
		NameEN  string `json:"name_en,omitempty"`
		Modeled bool   `json:"modeled"`
	}
	lang := r.URL.Query().Get("lang")
	list := make([]apiCard, 0, len(s.cat))
	for _, c := range s.cat {
		local, en := s.cfg.Locales.Localized(c, lang)
		list = append(list, apiCard{Card: &local, NameEN: en, Modeled: c.Implemented()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	setContentLanguage(w, lang, s.cfg.Locales)
	writeJSON(w, list)
}
