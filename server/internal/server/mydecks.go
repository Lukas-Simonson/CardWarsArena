package server

import (
	"cardwars/internal/problem"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"cardwars/internal/card"
	"cardwars/internal/decks"
	"cardwars/internal/store"
)

const (
	maxDecksPerUser = 50
	maxDeckName     = 40
	maxDeckBody     = 64 << 10
	storeTimeout    = 5 * time.Second
	savedPrefix     = "my:" // a saved deck is asked for as "my:<id>" in create and join
)

// savedDeck is a player's deck as the API shows it: what they saved, and whether it can be played yet.
type savedDeck struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Hero  string   `json:"hero"`
	Cards []string `json:"cards"` // one id per copy, as the game takes a deck
	// Landscapes are the four it is played with, in Lane order; empty when the cards do not say. Chosen says
	// whether the player picked them (otherwise they follow the cards).
	Landscapes []card.Landscape   `json:"landscapes"`
	Chosen     bool               `json:"landscapes_chosen"`
	Created    time.Time          `json:"created"`
	Updated    time.Time          `json:"updated"`
	LastPlayed *time.Time         `json:"last_played"` // when a game last started with it; null for never. Private to the owner
	Playable   bool               `json:"playable"`
	Problems   []*problem.Problem `json:"problems"` // what stops it being played: a code and params for a client to word, and English text
}

type deckBody struct {
	Name       string   `json:"name"`
	Hero       string   `json:"hero"`
	Cards      []string `json:"cards"`
	Landscapes []string `json:"landscapes"` // four, one for each Lane, or none to let the cards decide
}

func (s *Server) mountMyDecks(mux *http.ServeMux) {
	if s.cfg.Store == nil {
		return
	}
	mux.HandleFunc("GET /api/my/decks", s.signedIn(s.listMyDecks))
	mux.HandleFunc("POST /api/my/decks", s.signedIn(s.createMyDeck))
	mux.HandleFunc("PUT /api/my/decks/{id}", s.signedIn(s.updateMyDeck))
	mux.HandleFunc("DELETE /api/my/decks/{id}", s.signedIn(s.deleteMyDeck))
	mux.HandleFunc("GET /api/my/deck-prefs", s.signedIn(s.getDeckPrefs))
	mux.HandleFunc("PUT /api/my/deck-prefs", s.signedIn(s.putDeckPrefs))
}

// Limits on what the shelf may remember, so a client cannot fill the table.
const (
	maxFavorites = 100
	maxPlayed    = 50
	maxPrefKey   = 200
)

// deckSorts are the orders the shelf offers; the empty one is the default.
var deckSorts = map[string]bool{"": true, "game": true, "recent": true, "name": true, "edited": true}

type deckPrefs struct {
	Favorites    []string         `json:"favorites"`
	HideStarters bool             `json:"hide_starters"`
	Sort         string           `json:"sort"`
	Played       map[string]int64 `json:"played"`
}

func (s *Server) getDeckPrefs(w http.ResponseWriter, r *http.Request, u store.User) {
	ctx, cancel := storeCtx(r)
	defer cancel()
	p, err := s.cfg.Store.DeckPrefs(ctx, u.ID)
	if err != nil {
		s.storeFailed(w, err)
		return
	}
	writeJSON(w, deckPrefs(p))
}

func (s *Server) putDeckPrefs(w http.ResponseWriter, r *http.Request, u store.User) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required", "send the settings as application/json")
		return
	}
	var p deckPrefs
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDeckBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "not_settings", "not shelf settings: "+err.Error(), "detail", err.Error())
		return
	}
	clean, err := cleanDeckPrefs(p)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_settings", err.Error())
		return
	}
	ctx, cancel := storeCtx(r)
	defer cancel()
	if err := s.cfg.Store.SetDeckPrefs(ctx, u.ID, store.DeckPrefs(clean)); err != nil {
		s.storeFailed(w, err)
		return
	}
	writeJSON(w, clean)
}

// cleanDeckPrefs checks the shelf settings and tidies them: favorites without repeats, in order.
func cleanDeckPrefs(p deckPrefs) (deckPrefs, error) {
	if !deckSorts[p.Sort] {
		return p, errors.New("unknown sort order")
	}
	seen := map[string]bool{}
	fav := []string{}
	for _, f := range p.Favorites {
		if f == "" || len(f) > maxPrefKey {
			return p, errors.New("a favorite is empty or too long")
		}
		if !seen[f] {
			seen[f] = true
			fav = append(fav, f)
		}
	}
	if len(fav) > maxFavorites {
		return p, errors.New("too many favorites")
	}
	if len(p.Played) > maxPlayed {
		return p, errors.New("too many played decks")
	}
	played := map[string]int64{}
	for k, v := range p.Played {
		if k == "" || len(k) > maxPrefKey || v < 0 {
			return p, errors.New("a played deck is not valid")
		}
		played[k] = v
	}
	return deckPrefs{Favorites: fav, HideStarters: p.HideStarters, Sort: p.Sort, Played: played}, nil
}

// markPlayed notes that a game started with the player's saved deck (query is "my:<id>"); it is for the player's own
// "recently played" order. A starter deck is noted by the client in the shelf settings. A failure is logged and does not stop the game.
func (s *Server) markPlayed(user *store.User, query string) {
	id, own := strings.CutPrefix(query, savedPrefix)
	if !own || user == nil || s.cfg.Store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := s.cfg.Store.MarkDeckPlayed(ctx, user.ID, id, time.Now()); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("deck store", "err", err)
	}
}

// writeError replies with a failure: error is the English text, code says what went wrong (and params the values a
// message about it needs) so a client can word it in the player's language.
func writeError(w http.ResponseWriter, status int, code, msg string, params ...any) {
	writeProblem(w, status, problem.New(code, msg, params...))
}

func writeProblem(w http.ResponseWriter, status int, p *problem.Problem) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": p.Text, "code": p.Code, "params": p.Params})
}

// asProblem is err as a Problem, or a plain one with the code "failed".
func asProblem(err error) *problem.Problem {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p
	}
	return problem.New("failed", err.Error())
}

// signedIn runs h for a signed-in player. A request that changes something must also come from this
// site or an allowed web client and carry JSON, which a form on another site cannot send.
func (s *Server) signedIn(h func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.cfg.Auth.Identify(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "sign_in_required", "sign in first")
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" && !s.originAllowed(o, r.Host) {
				writeError(w, http.StatusForbidden, "wrong_origin", "wrong origin")
				return
			}
		}
		h(w, r, u)
	}
}

func cleanDeckName(n string) string {
	var b strings.Builder
	runes := 0
	for _, r := range strings.TrimSpace(n) {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		if runes++; runes >= maxDeckName {
			break
		}
	}
	if name := strings.TrimSpace(b.String()); name != "" {
		return name
	}
	return "" // the client says "Untitled deck" in the player's language
}

// readDeck reads and checks a request body. It writes the error reply itself when there is one.
func (s *Server) readDeck(w http.ResponseWriter, r *http.Request) (deckBody, bool) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required", "send the deck as application/json")
		return deckBody{}, false
	}
	var b deckBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDeckBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "not_a_deck", "not a deck: "+err.Error(), "detail", err.Error())
		return deckBody{}, false
	}
	b.Name, b.Hero = cleanDeckName(b.Name), strings.TrimSpace(b.Hero)
	if b.Cards == nil {
		b.Cards = []string{}
	}
	if err := decks.Check(s.cat, b.Hero, b.Cards); err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, asProblem(err))
		return deckBody{}, false
	}
	if err := decks.CheckLandscapes(b.Landscapes); err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, asProblem(err))
		return deckBody{}, false
	}
	return b, true
}

// describeSaved says what stops a saved deck being played. The card data can change after a deck was
// saved, so a card it names may be gone.
func (s *Server) describeSaved(d store.Deck, owner string) (decks.Info, []*problem.Problem) {
	if err := decks.Check(s.cat, d.Hero, d.Cards); err != nil {
		return decks.Info{}, []*problem.Problem{asProblem(err)}
	}
	if err := decks.CheckLandscapes(d.Landscapes); err != nil {
		return decks.Info{}, []*problem.Problem{asProblem(err)}
	}
	info := decks.Custom(s.cat, d.Name, owner, d.Hero, d.Cards, d.Landscapes)
	return info, info.Problems(s.cat, s.cfg.AllowUnmodelled)
}

func (s *Server) savedView(d store.Deck, owner string) savedDeck {
	info, problems := s.describeSaved(d, owner)
	if problems == nil {
		problems = []*problem.Problem{}
	}
	lands := []card.Landscape{}
	if info.LandOK {
		lands = info.Landscapes[:]
	}
	var played *time.Time
	if !d.LastPlayed.IsZero() {
		played = &d.LastPlayed
	}
	return savedDeck{ID: d.ID, Name: d.Name, Hero: d.Hero, Cards: d.Cards, Landscapes: lands, Chosen: info.Chosen,
		Created: d.Created, Updated: d.Updated, LastPlayed: played, Playable: len(problems) == 0, Problems: problems}
}

func storeCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), storeTimeout)
}

func (s *Server) storeFailed(w http.ResponseWriter, err error) {
	s.log.Error("deck store", "err", err)
	writeError(w, http.StatusInternalServerError, "store_unreachable", "could not reach the deck store; try again")
}

func (s *Server) listMyDecks(w http.ResponseWriter, r *http.Request, u store.User) {
	ctx, cancel := storeCtx(r)
	defer cancel()
	list, err := s.cfg.Store.Decks(ctx, u.ID)
	if err != nil {
		s.storeFailed(w, err)
		return
	}
	out := make([]savedDeck, 0, len(list))
	for _, d := range list {
		out = append(out, s.savedView(d, u.DisplayName))
	}
	writeJSON(w, out)
}

func (s *Server) createMyDeck(w http.ResponseWriter, r *http.Request, u store.User) {
	b, ok := s.readDeck(w, r)
	if !ok {
		return
	}
	ctx, cancel := storeCtx(r)
	defer cancel()
	have, err := s.cfg.Store.Decks(ctx, u.ID)
	if err != nil {
		s.storeFailed(w, err)
		return
	}
	if len(have) >= maxDecksPerUser {
		writeError(w, http.StatusConflict, "deck_limit", "you can keep at most 50 decks: delete one first", "max", maxDecksPerUser)
		return
	}
	d, err := s.cfg.Store.SaveDeck(ctx, store.Deck{Owner: u.ID, Name: b.Name, Hero: b.Hero, Cards: b.Cards, Landscapes: b.Landscapes})
	if err != nil {
		s.storeFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, s.savedView(d, u.DisplayName))
}

func (s *Server) updateMyDeck(w http.ResponseWriter, r *http.Request, u store.User) {
	b, ok := s.readDeck(w, r)
	if !ok {
		return
	}
	ctx, cancel := storeCtx(r)
	defer cancel()
	d, err := s.cfg.Store.SaveDeck(ctx, store.Deck{ID: r.PathValue("id"), Owner: u.ID, Name: b.Name, Hero: b.Hero, Cards: b.Cards, Landscapes: b.Landscapes})
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "deck_not_found", "no such deck")
	case err != nil:
		s.storeFailed(w, err)
	default:
		writeJSON(w, s.savedView(d, u.DisplayName))
	}
}

func (s *Server) deleteMyDeck(w http.ResponseWriter, r *http.Request, u store.User) {
	ctx, cancel := storeCtx(r)
	defer cancel()
	switch err := s.cfg.Store.DeleteDeck(ctx, u.ID, r.PathValue("id")); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "deck_not_found", "no such deck")
	case err != nil:
		s.storeFailed(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// resolveDeck finds the deck a client asks for: a preset by words, or one of the player's own as
// "my:<id>". Either way it must be playable.
func (s *Server) resolveDeck(user *store.User, query string) (decks.Info, error) {
	id, own := strings.CutPrefix(query, savedPrefix)
	if !own {
		return s.deckFor(query)
	}
	if user == nil || s.cfg.Store == nil {
		return decks.Info{}, failBecause(ErrUnknownDeck, problem.New("sign_in_required", "sign in to play your own decks"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	d, err := s.cfg.Store.Deck(ctx, user.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return decks.Info{}, failBecause(ErrUnknownDeck, problem.New("deck_not_found", "no such deck"))
	}
	if err != nil {
		s.log.Error("deck store", "err", err)
		return decks.Info{}, failBecause(ErrBadRequest, problem.New("store_unreachable", "could not load that deck; try again"))
	}
	info, problems := s.describeSaved(d, user.DisplayName)
	if len(problems) > 0 {
		return decks.Info{}, fail(ErrDeckNotReady, d.Name+" cannot be played yet: "+strings.Join(decks.Texts(problems), "; "), "deck", d.Name, "problems", problems)
	}
	return info, nil
}
