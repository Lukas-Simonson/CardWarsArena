package server

import (
	"cardwars/internal/problem"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"cardwars/internal/store"
)

const (
	maxMessageBytes = 64 << 10 // a sandbox scenario is the largest thing a client sends
	sendBuffer      = 256
	maxViolations   = 25 // consecutive rate-limited messages before we hang up
	writeTimeout    = 10 * time.Second
	pingInterval    = 30 * time.Second
)

// client is one WebSocket connection. It implements Sink.
type client struct {
	srv  *Server
	conn *websocket.Conn
	send chan ServerMsg
	stop context.CancelFunc
	// user is who the connection signed in as when it opened, if anyone.
	user *store.User
	// addr is where the connection came from (the first X-Forwarded-For entry behind the web image's proxy), for the
	// limit on sandbox rooms per address.
	addr string

	mu    sync.Mutex
	room  *Room
	token string

	bucket     tokenBucket
	violations int // consecutive rate-limited messages
}

// Send queues a message without blocking. A client too slow to keep up is
// disconnected rather than allowed to stall the room.
func (c *client) Send(m ServerMsg) {
	if m.Type == MsgRoomClosed {
		c.mu.Lock()
		c.room, c.token = nil, ""
		c.mu.Unlock()
	}
	select {
	case c.send <- m:
	default:
		c.stop()
	}
}

func (c *client) membership() (*Room, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.room, c.token
}

func (c *client) setMembership(r *Room, token string) {
	c.mu.Lock()
	c.room, c.token = r, token
	c.mu.Unlock()
}

func (c *client) fail(err error) {
	var re *roomError
	if !errors.As(err, &re) {
		re = failBecause(ErrBadRequest, err).(*roomError)
	}
	m := ServerMsg{Type: MsgError, Code: re.code, Message: re.p.Text, Params: re.p.Params}
	if re.p.Code != re.code {
		m.Reason = re.p.Code
	}
	c.Send(m)
}

func (c *client) writer(ctx context.Context) {
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-c.send:
			b, err := json.Marshal(m)
			if err != nil {
				continue
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err = c.conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.stop()
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Ping(pctx)
			cancel()
			if err != nil {
				c.stop()
				return
			}
		}
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: s.cfg.OriginPatterns})
	if err != nil {
		return // Accept has already replied
	}
	conn.SetReadLimit(maxMessageBytes)
	ctx, cancel := context.WithCancel(context.Background())
	var user *store.User
	if u, ok := s.cfg.Auth.Identify(r); ok {
		user = &u
	}
	c := &client{srv: s, conn: conn, user: user, addr: clientAddr(r), send: make(chan ServerMsg, sendBuffer), stop: cancel, bucket: newTokenBucket(s.cfg.Burst, s.cfg.MessagesPerSecond)}
	defer func() {
		cancel()
		if room, token := c.membership(); room != nil {
			room.detach(token, c)
		}
		conn.CloseNow()
	}()
	go c.writer(ctx)
	c.Send(ServerMsg{Type: MsgHello, Protocol: ProtocolVersion, DataVersion: s.dataVersion})

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			c.fail(failBecause(ErrBadRequest, problem.New("not_text", "messages must be JSON text")))
			continue
		}
		if !c.bucket.allow() {
			// A small overshoot gets an error; a client that keeps flooding is
			// disconnected rather than answered forever.
			if c.violations++; c.violations >= maxViolations {
				conn.Close(websocket.StatusPolicyViolation, "rate limit exceeded")
				return
			}
			c.fail(fail(ErrRateLimited, "slow down"))
			continue
		}
		c.violations = 0
		var m ClientMsg
		if err := json.Unmarshal(data, &m); err != nil {
			c.fail(failBecause(ErrBadRequest, problem.New("invalid_json", "invalid JSON: "+err.Error(), "detail", err.Error())))
			continue
		}
		c.dispatch(m)
	}
}

// clientAddr is the address a request came from: the first X-Forwarded-For entry when there is one (the Caddy image sets
// it and does not trust the client's own), else the connection's.
func clientAddr(r *http.Request) string {
	if f, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); strings.TrimSpace(f) != "" {
		return strings.TrimSpace(f)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (c *client) dispatch(m ClientMsg) {
	s := c.srv
	if c.user != nil {
		m.Name = c.user.DisplayName // a signed-in player cannot play under someone else's name
	}
	switch m.Type {
	case MsgPing:
		c.Send(ServerMsg{Type: MsgPong})
	case MsgCreate:
		if r, _ := c.membership(); r != nil {
			c.fail(fail(ErrAlreadyInRoom, "leave your current room first"))
			return
		}
		room, token, err := s.create(c, c.user, m)
		if err != nil {
			c.fail(err)
			return
		}
		c.setMembership(room, token)
	case MsgJoin:
		if r, _ := c.membership(); r != nil {
			c.fail(fail(ErrAlreadyInRoom, "leave your current room first"))
			return
		}
		room := s.room(m.Room)
		if room == nil {
			c.fail(fail(ErrRoomNotFound, "no such room"))
			return
		}
		deck, err := s.resolveDeck(c.user, m.Deck)
		if err != nil {
			c.fail(err)
			return
		}
		token, err := room.join(c, cleanName(m.Name, "Player"), avatarOf(c.user), deck)
		if err != nil {
			c.fail(err)
			return
		}
		s.markPlayed(c.user, m.Deck)
		c.setMembership(room, token)
	case MsgCreateSandbox:
		if r, _ := c.membership(); r != nil {
			c.fail(fail(ErrAlreadyInRoom, "leave your current room first"))
			return
		}
		room, token, err := s.createSandbox(c, c.user, c.addr, m)
		if err != nil {
			c.fail(err)
			return
		}
		c.setMembership(room, token)
	case MsgJoinSandbox:
		if r, _ := c.membership(); r != nil {
			c.fail(fail(ErrAlreadyInRoom, "leave your current room first"))
			return
		}
		room := s.room(m.Room)
		if room == nil {
			c.fail(fail(ErrRoomNotFound, "no such room"))
			return
		}
		token, err := room.joinSandbox(c, cleanName(m.Name, "Player"), avatarOf(c.user))
		if err != nil {
			c.fail(err)
			return
		}
		c.setMembership(room, token)
	case MsgEdit:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "join or create a room first"))
			return
		}
		if m.Edit == nil {
			c.fail(failBecause(ErrBadRequest, problem.New("edit_required", "edit is required")))
			return
		}
		if err := room.edit(token, *m.Edit, m.Seq); err != nil {
			c.fail(err)
		}
	case MsgExportPosition:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "join or create a room first"))
			return
		}
		if err := room.exportPosition(token); err != nil {
			c.fail(err)
		}
	case MsgExport:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "join or create a room first"))
			return
		}
		if err := room.export(token, m.At); err != nil {
			c.fail(err)
		}
	case MsgUndo:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "join or create a room first"))
			return
		}
		if err := room.undo(token, m.Seq); err != nil {
			c.fail(err)
		}
	case MsgRejoin:
		if r, _ := c.membership(); r != nil {
			c.fail(fail(ErrAlreadyInRoom, "leave your current room first"))
			return
		}
		room := s.room(m.Room)
		if room == nil {
			c.fail(fail(ErrRoomNotFound, "no such room"))
			return
		}
		if err := room.rejoin(m.Token, c); err != nil {
			c.fail(err)
			return
		}
		c.setMembership(room, m.Token)
	case MsgAction:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "join or create a room first"))
			return
		}
		if m.Action == nil {
			c.fail(failBecause(ErrBadRequest, problem.New("action_required", "action is required")))
			return
		}
		if err := room.act(token, *m.Action, m.Seq); err != nil {
			c.fail(err)
		}
	case MsgLeave:
		room, token := c.membership()
		if room == nil {
			c.fail(fail(ErrNotInRoom, "not in a room"))
			return
		}
		c.setMembership(nil, "")
		room.leave(token)
	default:
		c.fail(failBecause(ErrBadRequest, problem.New("unknown_message_type", "unknown message type "+m.Type, "type", m.Type)))
	}
}

// tokenBucket is a small rate limiter: burst capacity, steady refill per second.
type tokenBucket struct {
	cap, rate float64
	level     float64
	last      time.Time
}

func newTokenBucket(capacity, perSecond float64) tokenBucket {
	return tokenBucket{cap: capacity, rate: perSecond, level: capacity, last: time.Now()}
}

func (b *tokenBucket) allow() bool {
	now := time.Now()
	b.level = min(b.cap, b.level+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	if b.level < 1 {
		return false
	}
	b.level--
	return true
}
