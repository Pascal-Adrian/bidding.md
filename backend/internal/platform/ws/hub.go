// Package ws is the WebSocket hub: browsers connect to GET /ws, subscribe to topics
// ("auction:<id>"), and receive every message broadcast to those topics.
//
// The hub knows nothing about auctions. A module decides which topics a browser may join
// (Options.AllowTopic) and what is broadcast (Hub.Broadcast, called from its event bus
// subscribers; see internal/live). Each connection has its own send queue, so a slow browser
// never blocks a broadcast: when its queue is full it is disconnected and reconnects.
//
// Client → server messages (JSON text frames):
//
//	{"type":"subscribe","topic":"auction:<id>"}
//	{"type":"unsubscribe","topic":"auction:<id>"}
//
// Server → client: {"type":"subscribed","topic":…} / {"type":"unsubscribed","topic":…} after
// each request, {"type":"error","topic":…,"message":…} when one is refused,
// {"type":"unsubscribed","topic":…,"message":"access revoked"} when a topic the browser may no
// longer see is dropped (see Options.AllowTopic), and whatever Broadcast sends.
package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Defaults for the zero values in Options.
const (
	DefaultSendBuffer   = 32
	DefaultMaxTopics    = 20
	DefaultPingInterval = 30 * time.Second
	DefaultWriteTimeout = 10 * time.Second
)

// maxMessageBytes caps one client message. Subscribe requests are tiny; the library's default
// (32 KiB) would let a client make us buffer far more than we ever need.
const maxMessageBytes = 512

// Options configures a Hub. Only AllowTopic is required.
type Options struct {
	// AllowTopic reports whether a browser may subscribe to topic. ctx carries the values of
	// the connection's upgrade request (e.g. the caller's identity, set by an auth middleware
	// on GET /ws) but is never cancelled; an implementation that does I/O sets its own
	// timeout. It is called without the hub's lock held. Topics it refuses can still be
	// broadcast to by the server. It is asked again for every subscribed topic on each ping
	// (PingInterval), so a browser that loses access (an admin role revoked, …) stops getting
	// that topic: the hub drops it and tells the browser "access revoked".
	AllowTopic func(ctx context.Context, topic string) bool
	// KeepOpen, if set, reports whether a connection may stay open (e.g. its user's session
	// hasn't ended). The hub asks every PingInterval, with the same ctx as AllowTopic, and
	// closes a connection it refuses with 1008 "session ended": the browser reconnects with
	// what it may see now. It runs on the connection's writer, so it should be quick.
	KeepOpen func(ctx context.Context) bool
	// OriginPatterns are the extra origins allowed to connect (scheme://host, e.g. the
	// CORS_ALLOWED_ORIGINS list). The page's own origin is always allowed; any other is
	// refused with 403, so a foreign site can't open a socket with the user's cookie.
	OriginPatterns []string
	SendBuffer     int           // messages queued per connection before it counts as slow
	MaxTopics      int           // subscriptions per connection
	PingInterval   time.Duration // how often a ping checks that the browser is still there
	WriteTimeout   time.Duration // for one write or ping
}

// Hub holds the open connections and who is subscribed to what. Create it with NewHub; it is
// an http.Handler for GET /ws.
type Hub struct {
	logger *slog.Logger
	opts   Options

	mu      sync.Mutex
	clients map[*client]struct{}
	topics  map[string]map[*client]struct{} // topic → subscribers
	closed  bool

	conns sync.WaitGroup // one per ServeHTTP that accepted a connection
}

// client is one connection. Its topics are guarded by Hub.mu.
type client struct {
	values context.Context // the upgrade request's values, for AllowTopic
	conn   *websocket.Conn
	send   chan []byte
	topics map[string]struct{}

	rechecking atomic.Bool // a recheck of its topics is running (one at a time)

	kickOnce   sync.Once
	kicked     chan struct{} // closed by kick: the writer closes the socket
	kickCode   websocket.StatusCode
	kickReason string
}

// kick asks the client's writer to close the connection with code and reason. It never
// blocks, so it is safe to call while holding Hub.mu; only the first call counts.
func (c *client) kick(code websocket.StatusCode, reason string) {
	c.kickOnce.Do(func() {
		c.kickCode, c.kickReason = code, reason
		close(c.kicked)
	})
}

// NewHub returns a hub with opts' zero values replaced by the defaults. A nil logger means
// slog.Default().
func NewHub(logger *slog.Logger, opts Options) (*Hub, error) {
	if opts.AllowTopic == nil {
		return nil, errors.New("ws: Options.AllowTopic is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	if opts.SendBuffer <= 0 {
		opts.SendBuffer = DefaultSendBuffer
	}
	if opts.MaxTopics <= 0 {
		opts.MaxTopics = DefaultMaxTopics
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = DefaultPingInterval
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = DefaultWriteTimeout
	}
	return &Hub{
		logger:  logger,
		opts:    opts,
		clients: make(map[*client]struct{}),
		topics:  make(map[string]map[*client]struct{}),
	}, nil
}

// Broadcast sends msg, encoded as JSON once, to every connection subscribed to topic. It
// never waits for a browser: a connection whose queue is full is disconnected instead.
// After Shutdown it does nothing.
func (h *Hub) Broadcast(topic string, msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("ws: broadcast %s: %w", topic, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed { // kicked clients stay in topics until their handler returns
		return nil
	}
	for c := range h.topics[topic] {
		h.enqueue(c, b)
	}
	return nil
}

// enqueue queues b for c, or kicks c when its queue is full. h.mu must be held.
func (h *Hub) enqueue(c *client, b []byte) {
	select {
	case c.send <- b:
	default:
		c.kick(websocket.StatusPolicyViolation, "too slow")
	}
}

// Shutdown closes every connection with "going away" (the browser reconnects to the next
// instance) and waits until their handlers return or ctx ends. New connections are refused.
// http.Server.Shutdown doesn't do this: it doesn't track hijacked connections.
func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	h.closed = true
	for c := range h.clients {
		c.kick(websocket.StatusGoingAway, "server shutting down")
	}
	h.mu.Unlock()

	done := make(chan struct{})
	go func() {
		h.conns.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("ws: shutdown: %w", ctx.Err())
	}
}

// ServeHTTP upgrades the request to a WebSocket and serves it until either side closes.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The server's ReadTimeout/WriteTimeout don't cut the socket: net/http clears the TCP
	// connection's deadlines when Accept hijacks it (TestHub_OutlivesServerTimeouts).
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.opts.OriginPatterns})
	if err != nil {
		return // Accept has already answered (400/403/426…)
	}
	conn.SetReadLimit(maxMessageBytes)

	c := &client{
		values: context.WithoutCancel(r.Context()),
		conn:   conn,
		send:   make(chan []byte, h.opts.SendBuffer),
		topics: make(map[string]struct{}),
		kicked: make(chan struct{}),
	}
	if !h.add(c) {
		conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}
	defer h.conns.Done()
	defer h.remove(c)

	// Not r.Context(): the request's context must not be used after the hijack. ctx ends when
	// this handler returns, which stops the writer.
	ctx, cancel := context.WithCancel(context.Background())
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		h.write(ctx, c)
	}()

	h.read(ctx, c) // returns when the connection fails or is closed by either side
	cancel()
	<-writerDone
	conn.CloseNow() // no-op if already closed
}

// add registers c; false after Shutdown.
func (h *Hub) add(c *client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.clients[c] = struct{}{}
	h.conns.Add(1)
	return true
}

// remove forgets c and all its subscriptions.
func (h *Hub) remove(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for topic := range c.topics {
		h.leave(c, topic)
	}
	delete(h.clients, c)
}

// leave removes c from topic. h.mu must be held.
func (h *Hub) leave(c *client, topic string) {
	delete(c.topics, topic)
	subs := h.topics[topic]
	delete(subs, c)
	if len(subs) == 0 {
		delete(h.topics, topic) // don't keep one empty map per auction ever watched
	}
}

// write sends queued messages and pings until ctx ends or the client is kicked.
func (h *Hub) write(ctx context.Context, c *client) {
	ping := time.NewTicker(h.opts.PingInterval)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.kicked:
			// Close does the closing handshake; the reader's Read then fails and ServeHTTP ends.
			c.conn.Close(c.kickCode, c.kickReason)
			return
		case b := <-c.send:
			if err := h.writeFrame(ctx, c, b); err != nil {
				c.conn.CloseNow()
				return
			}
		case <-ping.C:
			if h.opts.KeepOpen != nil && !h.opts.KeepOpen(c.values) {
				c.conn.Close(websocket.StatusPolicyViolation, "session ended")
				return
			}
			// Off the writer: AllowTopic may query the database for each topic.
			if c.rechecking.CompareAndSwap(false, true) {
				go h.recheck(c)
			}
			// A browser that vanished (laptop closed, network gone) never answers.
			pingCtx, cancel := context.WithTimeout(ctx, h.opts.WriteTimeout)
			err := c.conn.Ping(pingCtx)
			cancel()
			if err != nil {
				c.conn.CloseNow()
				return
			}
		}
	}
}

// recheck asks AllowTopic again for each of c's topics and drops the ones it now refuses,
// telling the browser. Started by the writer on each ping; c.rechecking keeps it to one at a
// time.
func (h *Hub) recheck(c *client) {
	defer c.rechecking.Store(false)
	h.mu.Lock()
	topics := make([]string, 0, len(c.topics))
	for topic := range c.topics {
		topics = append(topics, topic)
	}
	h.mu.Unlock()

	for _, topic := range topics { // without the lock, as in handle
		if h.opts.AllowTopic(c.values, topic) {
			continue
		}
		h.mu.Lock()
		_, subscribed := c.topics[topic] // not if the browser left it meanwhile
		if subscribed {
			h.leave(c, topic)
		}
		h.mu.Unlock()
		if subscribed {
			h.answer(c, reply{Type: "unsubscribed", Topic: topic, Message: "access revoked"})
		}
	}
}

func (h *Hub) writeFrame(ctx context.Context, c *client, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, h.opts.WriteTimeout)
	defer cancel()
	return c.conn.Write(ctx, websocket.MessageText, b)
}

// clientMessage is what a browser sends.
type clientMessage struct {
	Type  string `json:"type"`
	Topic string `json:"topic"`
}

// reply is the hub's answer to a clientMessage.
type reply struct {
	Type    string `json:"type"`
	Topic   string `json:"topic,omitempty"`
	Message string `json:"message,omitempty"`
}

// read handles subscribe/unsubscribe messages until the connection ends.
func (h *Hub) read(ctx context.Context, c *client) {
	for {
		typ, data, err := c.conn.Read(ctx)
		if err != nil {
			return // closed, too large (the library closes with 1009), or network error
		}
		if typ != websocket.MessageText {
			c.kick(websocket.StatusUnsupportedData, "text messages only")
			continue // Read fails once the writer has closed the connection
		}
		var m clientMessage
		if err := json.Unmarshal(data, &m); err != nil {
			h.answer(c, reply{Type: "error", Message: "invalid JSON"})
			continue
		}
		h.answer(c, h.handle(c, m))
	}
}

// handle applies one client message and returns the reply.
func (h *Hub) handle(c *client, m clientMessage) reply {
	// Asked before taking the lock: AllowTopic may query the database (private topics), and
	// broadcasts to everyone else must not wait for it.
	if m.Type == "subscribe" && !h.opts.AllowTopic(c.values, m.Topic) {
		return reply{Type: "error", Topic: m.Topic, Message: "unknown topic"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch m.Type {
	case "subscribe":
		if _, ok := c.topics[m.Topic]; !ok {
			if len(c.topics) >= h.opts.MaxTopics {
				return reply{Type: "error", Topic: m.Topic, Message: "too many subscriptions"}
			}
			c.topics[m.Topic] = struct{}{}
			if h.topics[m.Topic] == nil {
				h.topics[m.Topic] = make(map[*client]struct{})
			}
			h.topics[m.Topic][c] = struct{}{}
		}
		return reply{Type: "subscribed", Topic: m.Topic}
	case "unsubscribe":
		h.leave(c, m.Topic)
		return reply{Type: "unsubscribed", Topic: m.Topic}
	default:
		return reply{Type: "error", Message: "unknown message type"}
	}
}

// answer queues r for c, through the same queue as broadcasts so frames are never written
// from two goroutines.
func (h *Hub) answer(c *client, r reply) {
	b, err := json.Marshal(r)
	if err != nil {
		h.logger.Error("ws: encode reply", "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.enqueue(c, b)
}
