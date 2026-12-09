package ws

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const testTopic = "auction:1"

func allowAuctions(_ context.Context, topic string) bool { return strings.HasPrefix(topic, "auction:") }

func newTestHub(t *testing.T, opts Options) *Hub {
	t.Helper()
	if opts.AllowTopic == nil {
		opts.AllowTopic = allowAuctions
	}
	h, err := NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)), opts)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// serve starts a test server for h and closes every connection when the test ends.
func serve(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
		srv.Close()
	})
	return srv
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

// send writes a client message and returns the hub's reply.
func send(t *testing.T, c *websocket.Conn, typ, topic string) reply {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c, clientMessage{Type: typ, Topic: topic}); err != nil {
		t.Fatalf("write %s: %v", typ, err)
	}
	return readJSON[reply](t, c)
}

func readJSON[T any](t *testing.T, c *websocket.Conn) T {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var v T
	if err := wsjson.Read(ctx, c, &v); err != nil {
		t.Fatalf("read: %v", err)
	}
	return v
}

type testMessage struct {
	Type string `json:"type"`
	N    int    `json:"n"`
}

func TestHub_SubscribedClientGetsBroadcasts(t *testing.T) {
	h := newTestHub(t, Options{})
	srv := serve(t, h)
	watcher := dial(t, srv)
	other := dial(t, srv)

	if got := send(t, watcher, "subscribe", testTopic); got != (reply{Type: "subscribed", Topic: testTopic}) {
		t.Fatalf("subscribe reply = %+v", got)
	}
	if got := send(t, other, "subscribe", "auction:2"); got.Type != "subscribed" {
		t.Fatalf("subscribe reply = %+v", got)
	}

	// The reply is queued after the subscription is registered, so broadcasting now reaches it.
	if err := h.Broadcast(testTopic, testMessage{Type: "ping", N: 1}); err != nil {
		t.Fatal(err)
	}
	if err := h.Broadcast("auction:2", testMessage{Type: "ping", N: 2}); err != nil {
		t.Fatal(err)
	}
	if got := readJSON[testMessage](t, watcher); got.N != 1 {
		t.Errorf("watcher got %+v, want n=1", got)
	}
	if got := readJSON[testMessage](t, other); got.N != 2 {
		t.Errorf("other got %+v, want n=2 (only its own topic)", got)
	}
}

func TestHub_Unsubscribe(t *testing.T) {
	h := newTestHub(t, Options{})
	c := dial(t, serve(t, h))

	send(t, c, "subscribe", testTopic)
	send(t, c, "subscribe", "auction:2")
	if got := send(t, c, "unsubscribe", testTopic); got != (reply{Type: "unsubscribed", Topic: testTopic}) {
		t.Fatalf("unsubscribe reply = %+v", got)
	}

	h.Broadcast(testTopic, testMessage{N: 1})   // must not arrive
	h.Broadcast("auction:2", testMessage{N: 2}) // messages arrive in order, so n=1 would be first
	if got := readJSON[testMessage](t, c); got.N != 2 {
		t.Errorf("got %+v, want n=2", got)
	}
}

func TestHub_RefusedRequests(t *testing.T) {
	h := newTestHub(t, Options{MaxTopics: 1})
	c := dial(t, serve(t, h))
	send(t, c, "subscribe", testTopic)

	tests := []struct {
		name, typ, topic, wantMessage string
	}{
		{"topic not allowed", "subscribe", "user:42", "unknown topic"},
		{"over MaxTopics", "subscribe", "auction:2", "too many subscriptions"},
		{"unknown type", "shout", testTopic, "unknown message type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := send(t, c, tt.typ, tt.topic)
			if got.Type != "error" || got.Message != tt.wantMessage {
				t.Errorf("reply = %+v, want error %q", got, tt.wantMessage)
			}
		})
	}

	t.Run("resubscribing counts once", func(t *testing.T) {
		if got := send(t, c, "subscribe", testTopic); got.Type != "subscribed" {
			t.Errorf("reply = %+v", got)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.Write(ctx, websocket.MessageText, []byte("{not json")); err != nil {
			t.Fatal(err)
		}
		if got := readJSON[reply](t, c); got.Type != "error" || got.Message != "invalid JSON" {
			t.Errorf("reply = %+v", got)
		}
	})
}

func TestHub_OversizedMessageClosesConnection(t *testing.T) {
	c := dial(t, serve(t, newTestHub(t, Options{})))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	big := `{"type":"subscribe","topic":"` + strings.Repeat("x", maxMessageBytes) + `"}`
	c.Write(ctx, websocket.MessageText, []byte(big))
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != websocket.StatusMessageTooBig {
		t.Errorf("close status = %v (err %v), want %v", got, err, websocket.StatusMessageTooBig)
	}
}

// A full queue kicks the client instead of blocking Broadcast. Tested on the queue itself: over
// a real socket the kernel's buffers would absorb the messages first.
func TestHub_SlowClientIsKicked(t *testing.T) {
	h := newTestHub(t, Options{})
	c := &client{send: make(chan []byte, 1), kicked: make(chan struct{})}

	h.enqueue(c, []byte("1"))
	select {
	case <-c.kicked:
		t.Fatal("kicked with room in the queue")
	default:
	}

	h.enqueue(c, []byte("2")) // queue full: must not block
	select {
	case <-c.kicked:
	default:
		t.Fatal("not kicked with a full queue")
	}
	if c.kickCode != websocket.StatusPolicyViolation {
		t.Errorf("kick code = %v, want %v", c.kickCode, websocket.StatusPolicyViolation)
	}
}

func TestHub_Origin(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		origin   string
		wantOK   bool
	}{
		{"no Origin header (not a browser)", nil, "", true},
		{"foreign origin refused", nil, "https://evil.example", false},
		{"allowed extra origin", []string{"https://preview.bidding.md"}, "https://preview.bidding.md", true},
		{"other origin still refused", []string{"https://preview.bidding.md"}, "https://evil.example", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := serve(t, newTestHub(t, Options{OriginPatterns: tt.patterns}))
			header := http.Header{}
			if tt.origin != "" {
				header.Set("Origin", tt.origin)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"),
				&websocket.DialOptions{HTTPHeader: header})
			if tt.wantOK {
				if err != nil {
					t.Fatalf("Dial: %v", err)
				}
				c.CloseNow()
				return
			}
			if err == nil {
				c.CloseNow()
				t.Fatal("Dial succeeded, want 403")
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Errorf("response = %v, want 403", resp)
			}
		})
	}
}

func TestHub_Shutdown(t *testing.T) {
	h := newTestHub(t, Options{})
	srv := serve(t, h)
	c := dial(t, srv)
	send(t, c, "subscribe", testTopic)

	// The client reads while the hub shuts down, as a browser does: the closing handshake
	// needs the client to answer the close frame.
	closed := closeStatus(c)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := <-closed; got != websocket.StatusGoingAway {
		t.Errorf("close status = %v, want going away", got)
	}
	if err := h.Broadcast(testTopic, testMessage{}); err != nil {
		t.Errorf("Broadcast after Shutdown: %v", err)
	}

	// A connection opened after Shutdown is closed straight away.
	if got := <-closeStatus(dial(t, srv)); got != websocket.StatusGoingAway {
		t.Errorf("late connection: close status = %v, want going away", got)
	}
}

// closeStatus reads from c until the connection closes and sends the close code.
func closeStatus(c *websocket.Conn) <-chan websocket.StatusCode {
	ch := make(chan websocket.StatusCode, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				ch <- websocket.CloseStatus(err)
				return
			}
		}
	}()
	return ch
}

// The server's ReadTimeout/WriteTimeout (15 s in main) must not cut an open socket. net/http
// clears the deadlines when the connection is hijacked; this guards against that changing.
func TestHub_OutlivesServerTimeouts(t *testing.T) {
	h := newTestHub(t, Options{})
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ReadTimeout = 100 * time.Millisecond
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	t.Cleanup(func() {
		h.Shutdown(context.Background())
		srv.Close()
	})

	c := dial(t, srv)
	send(t, c, "subscribe", testTopic)
	time.Sleep(300 * time.Millisecond)
	if err := h.Broadcast(testTopic, testMessage{N: 7}); err != nil {
		t.Fatal(err)
	}
	if got := readJSON[testMessage](t, c); got.N != 7 {
		t.Errorf("got %+v, want n=7", got)
	}
	if got := send(t, c, "subscribe", "auction:2"); got.Type != "subscribed" {
		t.Errorf("reading after the timeouts: reply = %+v", got)
	}
}

func TestNewHub_RequiresAllowTopic(t *testing.T) {
	if _, err := NewHub(nil, Options{}); err == nil {
		t.Error("NewHub without AllowTopic: want an error")
	}
}

// Broadcast reports values that can't be encoded instead of sending half a message.
func TestHub_BroadcastEncodeError(t *testing.T) {
	h := newTestHub(t, Options{})
	if err := h.Broadcast(testTopic, make(chan int)); err == nil {
		t.Error("Broadcast(chan): want an error")
	}
}

// After Shutdown, Broadcast queues nothing, even for a client still in its topics (its
// handler removes it only after the socket has closed).
func TestHub_BroadcastAfterShutdownQueuesNothing(t *testing.T) {
	h := newTestHub(t, Options{})
	c := &client{send: make(chan []byte, 1), topics: map[string]struct{}{testTopic: {}}, kicked: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.topics[testTopic] = map[*client]struct{}{c: {}}
	h.closed = true
	h.mu.Unlock()

	if err := h.Broadcast(testTopic, testMessage{}); err != nil {
		t.Fatalf("Broadcast: %v", err)
	}
	if len(c.send) != 0 {
		t.Errorf("queued %d messages after Shutdown, want 0", len(c.send))
	}
}

type userKey struct{}

// TestHub_AllowTopicSeesRequestValues: AllowTopic gets the values a middleware put in the
// upgrade request's context (who is connected), so private topics can be checked per user.
func TestHub_AllowTopicSeesRequestValues(t *testing.T) {
	h := newTestHub(t, Options{AllowTopic: func(ctx context.Context, topic string) bool {
		user, _ := ctx.Value(userKey{}).(string)
		return topic == "private:"+user
	}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, r.URL.Query().Get("user"))))
	}))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.Shutdown(ctx)
		srv.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"?user=ana", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })

	if got := send(t, c, "subscribe", "private:ana"); got.Type != "subscribed" {
		t.Errorf("own topic: %+v", got)
	}
	if got := send(t, c, "subscribe", "private:ion"); got.Type != "error" {
		t.Errorf("someone else's topic: %+v", got)
	}
}

// KeepOpen is asked on every ping; once it refuses, the connection is closed with 1008.
func TestHub_KeepOpenClosesEndedSessions(t *testing.T) {
	var ended atomic.Bool
	h := newTestHub(t, Options{
		PingInterval: 20 * time.Millisecond,
		KeepOpen:     func(context.Context) bool { return !ended.Load() },
	})
	c := dial(t, serve(t, h))
	if r := send(t, c, "subscribe", testTopic); r.Type != "subscribed" {
		t.Fatalf("subscribe: %+v", r)
	}
	time.Sleep(60 * time.Millisecond) // a few pings while the session is valid
	if err := h.Broadcast(testTopic, map[string]string{"type": "still here"}); err != nil {
		t.Fatal(err)
	}
	if got := readJSON[map[string]string](t, c); got["type"] != "still here" {
		t.Fatalf("got %v", got)
	}

	ended.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != websocket.StatusPolicyViolation {
		t.Errorf("close status = %v (err %v), want %v", got, err, websocket.StatusPolicyViolation)
	}
}

// AllowTopic is asked again on every ping: a topic the browser may no longer see is dropped
// (no more broadcasts, "access revoked") while the others and the connection stay.
func TestHub_RecheckDropsRevokedTopics(t *testing.T) {
	const private = "thread:1"
	var revoked atomic.Bool
	h := newTestHub(t, Options{
		PingInterval: 20 * time.Millisecond,
		AllowTopic: func(ctx context.Context, topic string) bool {
			return allowAuctions(ctx, topic) || (topic == private && !revoked.Load())
		},
	})
	c := dial(t, serve(t, h))
	for _, topic := range []string{testTopic, private} {
		if r := send(t, c, "subscribe", topic); r.Type != "subscribed" {
			t.Fatalf("subscribe %s: %+v", topic, r)
		}
	}
	time.Sleep(60 * time.Millisecond) // a few rechecks while access is allowed
	if err := h.Broadcast(private, map[string]string{"type": "secret"}); err != nil {
		t.Fatal(err)
	}
	if got := readJSON[map[string]string](t, c); got["type"] != "secret" {
		t.Fatalf("before revoking: got %v", got)
	}

	revoked.Store(true)
	if r := readJSON[reply](t, c); r.Type != "unsubscribed" || r.Topic != private || r.Message != "access revoked" {
		t.Fatalf("after revoking: %+v, want unsubscribed %s, access revoked", r, private)
	}
	if err := h.Broadcast(private, map[string]string{"type": "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Broadcast(testTopic, map[string]string{"type": "public"}); err != nil {
		t.Fatal(err)
	}
	if got := readJSON[map[string]string](t, c); got["type"] != "public" {
		t.Errorf("got %v, want only the public broadcast", got)
	}
}
