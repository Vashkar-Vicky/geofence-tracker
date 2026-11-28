package realtime

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func newTestHub(t *testing.T, allow func(string) bool) (*Hub, string) {
	t.Helper()
	hub := NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)), allow)
	go hub.Run()
	srv := httptest.NewServer(hub)
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return hub, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func waitForClients(t *testing.T, hub *Hub, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for hub.ClientCount() != n {
		if time.Now().After(deadline) {
			t.Fatalf("expected %d clients, have %d", n, hub.ClientCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestBroadcastReachesEveryClient(t *testing.T) {
	hub, url := newTestHub(t, func(string) bool { return true })
	a, b := dial(t, url), dial(t, url)
	waitForClients(t, hub, 2)

	hub.Publish(map[string]string{"event_id": "evt_1", "event_type": "entry"})

	for name, conn := range map[string]*websocket.Conn{"a": a, "b": b} {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("client %s: %v", name, err)
		}
		var got map[string]string
		if err := json.Unmarshal(data, &got); err != nil || got["event_id"] != "evt_1" {
			t.Fatalf("client %s got %s", name, data)
		}
	}
}

func TestDisconnectedClientIsRemoved(t *testing.T) {
	hub, url := newTestHub(t, func(string) bool { return true })
	conn := dial(t, url)
	waitForClients(t, hub, 1)
	conn.Close()
	waitForClients(t, hub, 0)
	hub.Publish(map[string]string{"event_id": "evt_2"}) // must not panic or block
}

func TestOriginCheck(t *testing.T) {
	_, url := newTestHub(t, func(origin string) bool { return origin == "https://ok.example.com" })

	header := map[string][]string{"Origin": {"https://evil.example.com"}}
	if _, resp, err := websocket.DefaultDialer.Dial(url, header); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatalf("expected 403 for disallowed origin, got err=%v", err)
	}

	header = map[string][]string{"Origin": {"https://ok.example.com"}}
	conn, _, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		t.Fatalf("allowed origin rejected: %v", err)
	}
	conn.Close()
}

func TestPublishNeverBlocks(t *testing.T) {
	hub := NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)), func(string) bool { return true })
	// Run is deliberately not started: the queue fills up and Publish must drop, not block.
	done := make(chan struct{})
	go func() {
		for range queueSize + 100 {
			hub.Publish("x")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked when the queue was full")
	}
}
