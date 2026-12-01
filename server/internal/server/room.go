package server

import (
	"cardwars/internal/problem"
	"cardwars/internal/stats"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"cardwars/internal/bot"
	"cardwars/internal/decks"
	"cardwars/internal/engine"
	"cardwars/internal/view"
)

// Sink receives messages for one connected client. Send must never block.
type Sink interface {
	Send(ServerMsg)
}

type seat struct {
	name   string
	avatar string // the address of the player's picture, "" for a guest or the bot
	token  string
	deck   decks.Info
	isBot  bool
	sink   Sink // nil while disconnected
}

// roomError is a failure reported to one client: a code for what kind, and a Problem for what exactly.
type roomError struct {
	code string
	p    *problem.Problem
}

func (e *roomError) Error() string { return e.p.Text }

// fail reports a failure of the given kind. Params are name, value pairs for the client's message.
func fail(code, msg string, params ...any) error {
	return &roomError{code, problem.New(code, msg, params...)}
}

// failBecause reports a failure of the given kind for a specific reason (a Problem with its own code).
func failBecause(code string, err error) error {
	var p *problem.Problem
	if !errors.As(err, &p) {
		p = problem.New(code, err.Error())
	}
	return &roomError{code, p}
}

// Room is one match: two seats (one possibly a bot) and the game.
type Room struct {
	id  string
	srv *Server

	mu         sync.Mutex
	seats      [2]*seat
	g          *engine.Game
	seq        int
	vsBot      bool
	bot        bot.Bot
	botName    string // which bot, for the stats
	seed       uint64
	closed     bool
	botRunning bool
	brng       *rand.Rand
	touched    time.Time
	onClose    func(*Room)
	finished   bool // the game has been counted as completed or abandoned

	// sandbox marks a room that started from a scenario and accepts edits. It is fixed when the room is made: a
	// sandbox cannot become a normal room, a normal room cannot become one, and nothing in one is counted. addr is
	// who made it, for the limit per address.
	sandbox bool
	addr    string
	// scenario and log reproduce a sandbox game exactly: the position it started from, and every action and edit
	// that succeeded since, in order (see engine.Replay). Undo replays all but the last entry.
	scenario    *engine.Scenario
	scenarioRaw json.RawMessage // the scenario as it was given, for an export
	log         []engine.LogEntry
}

// maxLog bounds a sandbox game's log: a game this long has been going a very long time.
const maxLog = 5000

func (r *Room) names() []string {
	out := make([]string, 2)
	for i, s := range r.seats {
		if s != nil {
			out[i] = s.name
		}
	}
	return out
}

// avatars are the seats' pictures, in seat order, "" where there is none.
func (r *Room) avatars() []string {
	out := make([]string, 2)
	for i, s := range r.seats {
		if s != nil {
			out[i] = s.avatar
		}
	}
	return out
}

func (r *Room) seatOf(token string) (int, bool) {
	for i, s := range r.seats {
		if s != nil && !s.isBot && token != "" && s.token == token {
			return i, true
		}
	}
	return 0, false
}

// startLocked builds the game once both seats are filled.
func (r *Room) startLocked() error {
	first := engine.PlayerID(r.seed % 2)
	g, err := engine.NewGame(r.srv.cat, engine.Config{Seed: r.seed, First: first, AllowUnimplemented: r.srv.cfg.AllowUnmodelled},
		[2]engine.DeckSpec{r.seats[0].deck.Spec(), r.seats[1].deck.Spec()})
	if err != nil {
		return err
	}
	r.g = g
	r.brng = rand.New(rand.NewPCG(r.seed, 0xB07))
	r.countStart()
	return nil
}

// broadcastLocked sends each connected seat its own view of the game.
func (r *Room) broadcastLocked(events []engine.Event) {
	r.seq++
	for i, s := range r.seats {
		if s == nil || s.sink == nil || s.isBot {
			continue
		}
		p := engine.PlayerID(i)
		v := view.Build(r.g, p)
		s.sink.Send(ServerMsg{Type: MsgUpdate, Seq: r.seq, Log: len(r.log), View: &v, Events: view.FilterEvents(r.g, p, events), Names: r.names(), Avatars: r.avatars()})
	}
}

func (r *Room) joinedMsg(i int) ServerMsg {
	seatNo := i
	return ServerMsg{Type: MsgJoined, Room: r.id, Seat: &seatNo, Token: r.seats[i].token, VsBot: r.vsBot, Sandbox: r.sandbox, Names: r.names(), Avatars: r.avatars()}
}

func (r *Room) notifyOpponentLocked(i int, connected bool) {
	o := r.seats[1-i]
	if o == nil || o.sink == nil || o.isBot || r.seats[i] == nil {
		return
	}
	o.sink.Send(ServerMsg{Type: MsgOpponent, Connected: &connected, Name: r.seats[i].name})
}

// join seats a second human. It returns the seat's token.
func (r *Room) join(sink Sink, name, avatar string, deck decks.Info) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return "", fail(ErrRoomNotFound, "room is closed")
	}
	if r.sandbox {
		return "", fail(ErrWrongRoomKind, "this is a sandbox room: join it as a sandbox", "want", "sandbox")
	}
	if r.seats[1] != nil {
		return "", fail(ErrRoomFull, "room is full")
	}
	r.seats[1] = &seat{name: name, avatar: avatar, token: newToken(), deck: deck, sink: sink}
	r.touched = time.Now()
	if err := r.startLocked(); err != nil {
		r.seats[1] = nil
		return "", failBecause(ErrBadRequest, err)
	}
	sink.Send(r.joinedMsg(1))
	r.notifyOpponentLocked(1, true)
	if h := r.seats[0]; h.sink != nil {
		h.sink.Send(ServerMsg{Type: MsgOpponent, Connected: boolp(true), Name: name})
	}
	r.broadcastLocked(nil)
	return r.seats[1].token, nil
}

// joinSandbox takes the second seat of a sandbox room. The game is already running; there is no deck to choose.
func (r *Room) joinSandbox(sink Sink, name, avatar string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.closed:
		return "", fail(ErrRoomNotFound, "room is closed")
	case !r.sandbox:
		return "", fail(ErrWrongRoomKind, "this is not a sandbox room", "want", "normal")
	case r.seats[1] != nil:
		return "", fail(ErrRoomFull, "room is full")
	}
	r.seats[1] = &seat{name: name, avatar: avatar, token: newToken(), sink: sink}
	r.touched = time.Now()
	sink.Send(r.joinedMsg(1))
	r.notifyOpponentLocked(1, true)
	if h := r.seats[0]; h.sink != nil {
		h.sink.Send(ServerMsg{Type: MsgOpponent, Connected: boolp(true), Name: name})
	}
	r.broadcastLocked(nil)
	return r.seats[1].token, nil
}

// edit changes a sandbox game without the rules (see engine.Edit) and tells everyone. Either seat may edit: both are
// the same person. A refused edit changes nothing.
func (r *Room) edit(token string, e engine.Edit, seq *int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.closed:
		return fail(ErrRoomNotFound, "room is closed")
	case !r.sandbox:
		return fail(ErrWrongRoomKind, "only a sandbox room can be edited", "want", "sandbox")
	}
	if _, ok := r.seatOf(token); !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	if seq != nil && *seq != r.seq {
		return fail(ErrStale, fmt.Sprintf("the game has moved on (now at seq %d)", r.seq), "seq", r.seq)
	}
	if len(r.log) >= maxLog {
		return failBecause(ErrIllegal, problem.New("log_full", "this sandbox game is too long to go on: start another"))
	}
	if err := r.g.Edit(e); err != nil {
		var se *engine.ScenarioError
		if errors.As(err, &se) {
			return scenarioError(err)
		}
		return failBecause(ErrIllegal, err) // edit_not_now, edit_bad, a bad lane
	}
	r.log = append(r.log, engine.LogEntry{Edit: &e})
	r.touched = time.Now()
	r.broadcastLocked(nil)
	return nil
}

// undo takes back the last action or edit of a sandbox game by building the game again from the scenario and the log
// without its last entry: exact, because the engine is deterministic. Either seat may (both are the same person). With
// nothing to take back, or if the replay somehow fails, it is refused and the game is as it was.
func (r *Room) undo(token string, seq *int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.closed:
		return fail(ErrRoomNotFound, "room is closed")
	case !r.sandbox:
		return fail(ErrWrongRoomKind, "only a sandbox room can be undone", "want", "sandbox")
	}
	if _, ok := r.seatOf(token); !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	if seq != nil && *seq != r.seq {
		return fail(ErrStale, fmt.Sprintf("the game has moved on (now at seq %d)", r.seq), "seq", r.seq)
	}
	if len(r.log) == 0 {
		return failBecause(ErrIllegal, problem.New("nothing_to_undo", "nothing has been done since the scenario"))
	}
	g, err := engine.Replay(r.srv.cat, r.srv.sandboxConfig(), r.scenario, r.log[:len(r.log)-1])
	if err != nil {
		return failBecause(ErrIllegal, problem.New("undo_failed", "the game could not be rebuilt: "+err.Error()))
	}
	r.g, r.log = g, r.log[:len(r.log)-1]
	r.touched = time.Now()
	r.broadcastLocked(nil)
	return nil
}

// export hands the asking seat the game so far as a recording: the scenario as it was given and the log, or the log's
// first `at` entries (a point to fork from). Sandbox only; it changes nothing.
func (r *Room) export(token string, at *int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.closed:
		return fail(ErrRoomNotFound, "room is closed")
	case !r.sandbox:
		return fail(ErrWrongRoomKind, "only a sandbox room can be exported", "want", "sandbox")
	}
	i, ok := r.seatOf(token)
	if !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	rec := &engine.Recording{Version: engine.RecordingVersion, DataVersion: r.srv.dataVersion, Scenario: r.scenarioRaw, Log: r.log}
	end := r.g.Fingerprint()
	if at != nil {
		var err error
		if rec, err = rec.Upto(*at); err != nil {
			return failBecause(ErrIllegal, err)
		}
		if *at != len(r.log) { // where the game was after that many entries: built again to say
			g, _, err := rec.Play(r.srv.cat, r.srv.sandboxConfig())
			if err != nil {
				return failBecause(ErrIllegal, problem.New("export_failed", "the game could not be rebuilt to that point: "+err.Error()))
			}
			end = g.Fingerprint()
		}
	}
	// a copy, and [] not null; End is where the log ends
	rec = &engine.Recording{Version: rec.Version, DataVersion: rec.DataVersion, End: end, Scenario: rec.Scenario, Log: append([]engine.LogEntry{}, rec.Log...)}
	r.seats[i].sink.Send(ServerMsg{Type: MsgExported, Export: rec})
	return nil
}

// exportPosition hands the asking seat the position now as a new scenario, and what it could not write exactly (see
// engine.Game.Snapshot). Only at a clean point, in a sandbox; it changes nothing.
func (r *Room) exportPosition(token string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.closed:
		return fail(ErrRoomNotFound, "room is closed")
	case !r.sandbox:
		return fail(ErrWrongRoomKind, "only a sandbox room can be exported", "want", "sandbox")
	}
	i, ok := r.seatOf(token)
	if !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	s, dropped, err := r.g.Snapshot()
	if err != nil {
		return failBecause(ErrIllegal, err)
	}
	if dropped == nil {
		dropped = []*problem.Problem{}
	}
	r.seats[i].sink.Send(ServerMsg{Type: MsgPosition, Position: s, Dropped: dropped})
	return nil
}

// rejoin reattaches a client to its seat and brings it up to date.
func (r *Room) rejoin(token string, sink Sink) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return fail(ErrRoomNotFound, "room is closed")
	}
	i, ok := r.seatOf(token)
	if !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	r.seats[i].sink = sink
	r.touched = time.Now()
	sink.Send(r.joinedMsg(i))
	if r.g == nil {
		sink.Send(ServerMsg{Type: MsgWaiting, Room: r.id})
	} else {
		p := engine.PlayerID(i)
		v := view.Build(r.g, p)
		sink.Send(ServerMsg{Type: MsgUpdate, Seq: r.seq, Log: len(r.log), View: &v, Names: r.names(), Avatars: r.avatars()})
	}
	r.notifyOpponentLocked(i, true)
	if o := r.seats[1-i]; o != nil && !o.isBot && o.sink != nil {
		sink.Send(ServerMsg{Type: MsgOpponent, Connected: boolp(true), Name: o.name})
	}
	return nil
}

// detach marks a client's connection as gone (the seat stays reserved).
func (r *Room) detach(token string, sink Sink) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, ok := r.seatOf(token)
	if !ok || r.seats[i].sink != sink {
		return
	}
	r.seats[i].sink = nil
	r.touched = time.Now()
	r.notifyOpponentLocked(i, false)
}

// act applies a player's action and tells everyone.
func (r *Room) act(token string, a engine.Action, seq *int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return fail(ErrRoomNotFound, "room is closed")
	}
	i, ok := r.seatOf(token)
	if !ok {
		return fail(ErrBadToken, "unknown token for this room")
	}
	if r.g == nil {
		return fail(ErrNotStarted, "waiting for an opponent")
	}
	if seq != nil && *seq != r.seq {
		return fail(ErrStale, fmt.Sprintf("the game has moved on (now at seq %d)", r.seq), "seq", r.seq)
	}
	if a.Kind == engine.ActChoose && a.Option == nil {
		return failBecause(ErrIllegal, problem.New("option_required", "answer a question with the id of one of its options"))
	}
	if r.sandbox && len(r.log) >= maxLog {
		return failBecause(ErrIllegal, problem.New("log_full", "this sandbox game is too long to go on: start another"))
	}
	events, err := r.g.Apply(engine.PlayerID(i), a)
	if err != nil {
		return failBecause(ErrIllegal, err)
	}
	if r.sandbox {
		r.log = append(r.log, engine.LogEntry{Seat: engine.PlayerID(i), Action: &a})
	}
	r.touched = time.Now()
	r.countMove(events)
	r.broadcastLocked(events)
	r.kickBotLocked()
	return nil
}

// leave removes a player: the room closes and the opponent is told.
func (r *Room) leave(token string) {
	r.mu.Lock()
	_, ok := r.seatOf(token)
	started := r.g != nil
	r.mu.Unlock()
	if !ok {
		return
	}
	reason := ReasonHostLeft
	if started {
		reason = ReasonOpponentLeft
	}
	r.close(reason, token)
}

// close shuts the room, telling every connected seat except skip.
func (r *Room) close(reason, skipToken string) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.countAbandoned()
	for _, s := range r.seats {
		if s != nil && s.sink != nil && !s.isBot && s.token != skipToken {
			s.sink.Send(ServerMsg{Type: MsgRoomClosed, Reason: reason, Message: closedText[reason]})
		}
	}
	cb := r.onClose
	r.mu.Unlock()
	if cb != nil {
		cb(r)
	}
}

// kickBotLocked starts the bot driver if the bot has a decision to make.
func (r *Room) kickBotLocked() {
	if !r.vsBot || r.closed || r.botRunning || r.g == nil || !r.botAwaitedLocked() {
		return
	}
	r.botRunning = true
	go r.runBot()
}

func (r *Room) botAwaitedLocked() bool {
	for _, p := range r.g.Awaiting() {
		if r.seats[p] != nil && r.seats[p].isBot {
			return true
		}
	}
	return false
}

// runBot plays the bot's moves one at a time, pausing between them so a
// client can show what happened.
func (r *Room) runBot() {
	for {
		r.mu.Lock()
		if r.closed || !r.botAwaitedLocked() {
			r.botRunning = false
			r.mu.Unlock()
			return
		}
		var done bool
		for _, p := range r.g.Awaiting() {
			if r.seats[p] == nil || !r.seats[p].isBot {
				continue
			}
			a, ok := r.bot.Choose(r.g, p, r.brng)
			if !ok {
				continue
			}
			events, err := r.g.Apply(p, a)
			if err == nil {
				r.countMove(events)
				r.broadcastLocked(events)
				done = true
			}
			break
		}
		if !done {
			r.botRunning = false
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		if d := r.srv.cfg.BotDelay; d > 0 {
			time.Sleep(d)
		}
	}
}

func boolp(b bool) *bool { return &b }

// ---- shared statistics: totals only, nothing about who played

func botName(name string) string {
	if name == "" {
		return bot.Default
	}
	return name
}

// counters is where this room counts: nowhere for a sandbox, which is not a real match.
func (r *Room) counters() *stats.Counters {
	if r.sandbox {
		return nil
	}
	return r.srv.counters()
}

func (r *Room) kind() string {
	if r.vsBot {
		return "bot"
	}
	return "person"
}

// deckBucket is how a seat's deck is counted: a starter deck by its Hero, anything a player built as "custom".
func (s *seat) deckBucket() string { return stats.DeckBucket(s.deck.Set, s.deck.Hero, s.deck.Key()) }

// countStart counts a game that has begun (both seats filled). A reconnect does not come through here.
func (r *Room) countStart() {
	c := r.counters()
	c.Add(stats.GamesStarted, 1)
	c.Add(stats.GamesStarted+"."+r.kind(), 1)
	for _, s := range r.seats {
		if s != nil {
			c.Add(stats.DeckStarted+"."+s.deckBucket(), 1)
		}
	}
}

// countMove counts what one move did, and the end of the game if it ended it. Called with the room locked.
func (r *Room) countMove(events []engine.Event) {
	c := r.counters()
	if c == nil {
		return
	}
	stats.Events(c, r.g, r.srv.cat, events)
	if r.g.State.Phase != engine.PhaseOver || r.finished {
		return
	}
	r.finished = true
	c.Add(stats.GamesCompleted, 1)
	c.Add(stats.GamesCompleted+"."+r.kind(), 1)
	w := r.seats[r.g.State.Winner]
	c.Add(stats.DeckWon+"."+w.deckBucket(), 1)
	if r.vsBot {
		if w.isBot {
			c.Add(stats.BotWins, 1)
			c.Add(stats.BotWins+"."+r.botName, 1)
		} else {
			c.Add(stats.PlayerWins, 1)
		}
	}
}

// countAbandoned counts a started game that ends without a winner (a player left, or the room timed out).
func (r *Room) countAbandoned() {
	if r.g == nil || r.finished || r.g.State.Phase == engine.PhaseOver {
		return
	}
	r.finished = true
	r.counters().Add(stats.GamesAbandoned, 1)
}
