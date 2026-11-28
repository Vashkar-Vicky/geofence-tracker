// Package realtime fans geofence alerts out to WebSocket clients.
package realtime

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second    // max time to write one frame
	pongWait       = 60 * time.Second    // client must answer a ping within this
	pingPeriod     = (pongWait * 9) / 10 // how often we ping idle clients
	maxInboundSize = 4096                // clients only send tiny control messages
	clientBuffer   = 256                 // queued alerts per client before we drop it
	queueSize      = 4096                // alerts waiting to be fanned out
)

// Hub keeps the set of connected clients and broadcasts messages to them.
//
// Publish never blocks: it hands the message to a buffered queue drained by
// Run, so a slow network can never delay an HTTP response. Each client has
// its own buffered send queue and writer goroutine; a client that cannot
// keep up is disconnected rather than allowed to stall everyone else (it can
// reconnect and fetch what it missed from the alert history).
type Hub struct {
	log      *slog.Logger
	upgrader websocket.Upgrader

	queue chan []byte
	done  chan struct{}

	mu      sync.RWMutex
	clients map[*client]struct{}
}

type client struct {
	conn *websocket.Conn
	send chan []byte
	once sync.Once
}

func (c *client) close() {
	c.once.Do(func() { close(c.send) })
}

// NewHub creates a hub. allowOrigin decides which browser origins may connect.
func NewHub(log *slog.Logger, allowOrigin func(origin string) bool) *Hub {
	return &Hub{
		log:   log,
		queue: make(chan []byte, queueSize),
		done:  make(chan struct{}),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				return origin == "" || allowOrigin(origin) // non-browser clients send no Origin
			},
		},
		clients: make(map[*client]struct{}),
	}
}

// Run fans queued messages out until Close is called. Call it once, in its
// own goroutine.
func (h *Hub) Run() {
	for {
		select {
		case msg := <-h.queue:
			h.fanOut(msg)
		case <-h.done:
			return
		}
	}
}

func (h *Hub) fanOut(msg []byte) {
	h.mu.RLock()
	var slow []*client
	for c := range h.clients {
		select {
		case c.send <- msg:
		default:
			slow = append(slow, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range slow {
		h.log.Warn("disconnecting slow websocket client", "remote", c.conn.RemoteAddr().String())
		h.unregister(c)
	}
}

// Publish queues v (marshalled as JSON) for every connected client.
func (h *Hub) Publish(v any) {
	msg, err := json.Marshal(v)
	if err != nil {
		h.log.Error("marshal realtime message", "err", err)
		return
	}
	select {
	case h.queue <- msg:
	default:
		// Alerts are already persisted, so clients can recover them via
		// GET /alerts/history; dropping beats blocking the request path.
		h.log.Error("realtime queue full, dropping message")
	}
}

// ClientCount returns the number of connected clients.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Close disconnects every client and stops Run.
func (h *Hub) Close() {
	close(h.done)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.close()
		delete(h.clients, c)
	}
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	n := len(h.clients)
	h.mu.Unlock()
	h.log.Info("websocket client connected", "remote", c.conn.RemoteAddr().String(), "clients", n)
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	_, ok := h.clients[c]
	delete(h.clients, c)
	n := len(h.clients)
	h.mu.Unlock()
	c.close()
	if ok {
		h.log.Info("websocket client disconnected", "remote", c.conn.RemoteAddr().String(), "clients", n)
	}
}

// ServeHTTP upgrades the request to a WebSocket and streams alerts to it.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade has already written an HTTP error response.
		h.log.Warn("websocket upgrade failed", "err", err)
		return
	}
	c := &client{conn: conn, send: make(chan []byte, clientBuffer)}
	h.register(c)
	go h.writePump(c)
	go h.readPump(c)
}

// readPump consumes client frames so control frames (pong, close) are
// processed, and detects dead connections via the read deadline.
func (h *Hub) readPump(c *client) {
	defer func() {
		h.unregister(c)
		c.conn.Close()
	}()
	c.conn.SetReadLimit(maxInboundSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		// Clients do not need to send anything; any message just proves liveness.
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	}
}

// writePump is the only goroutine that writes to the connection.
func (h *Hub) writePump(c *client) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, ""))
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
