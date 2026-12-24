package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
	"github.com/mirceanton/teleprompter/internal/handlers"
	"github.com/mirceanton/teleprompter/internal/hub"
)

// These tests drive the real routes over HTTP and WebSocket, the way a Stream
// Deck and the pages do.

type message map[string]any

func startServer(t *testing.T) *httptest.Server {
	t.Helper()
	r := chi.NewRouter()
	r.Use(handlers.WithHub(hub.New()))
	hubRoutes(r)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// join connects to the room, announces role, and returns the connection along
// with the state_sync the hub answers with.
func join(t *testing.T, srv *httptest.Server, role string) (*websocket.Conn, message) {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/ws", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.WriteJSON(message{"type": "mode", "mode": role}); err != nil {
		t.Fatalf("announce role: %v", err)
	}
	return conn, next(t, conn, "state_sync")
}

// next returns the next message of the wanted type, skipping others.
func next(t *testing.T, conn *websocket.Conn, want string) message {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var msg message
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if msg["type"] == want {
			return msg
		}
	}
}

func post(t *testing.T, srv *httptest.Server, path string) {
	t.Helper()
	res, err := http.Post(srv.URL+path, "", nil)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("POST %s: status = %d, want 204", path, res.StatusCode)
	}
}

func TestHTTPPlaybackIsReplayedToLaterJoiners(t *testing.T) {
	srv := startServer(t)

	post(t, srv, "/api/playback/start")
	if _, sync := join(t, srv, "teleprompter"); sync["is_playing"] != true {
		t.Errorf("after HTTP start, teleprompter joins with is_playing = %v, want true", sync["is_playing"])
	}
	if _, sync := join(t, srv, "controller"); sync["is_playing"] != true {
		t.Errorf("after HTTP start, controller joins with is_playing = %v, want true", sync["is_playing"])
	}

	post(t, srv, "/api/playback/stop")
	if _, sync := join(t, srv, "teleprompter"); sync["is_playing"] != false {
		t.Errorf("after HTTP stop, teleprompter joins with is_playing = %v, want false", sync["is_playing"])
	}
}

func TestHTTPScrollReachesTeleprompters(t *testing.T) {
	srv := startServer(t)
	prompter, _ := join(t, srv, "teleprompter")

	for _, tc := range []struct {
		path, direction string
		lines           float64
	}{
		{"/api/playback/scroll/back", "backward", 5},
		{"/api/playback/scroll/forward", "forward", 5},
		{"/api/playback/scroll/forward/3", "forward", 3},
		{"/api/playback/scroll/back/nonsense", "backward", 5},
		{"/api/playback/scroll/back/0", "backward", 5},
	} {
		post(t, srv, tc.path)
		got := next(t, prompter, "scroll_lines")
		if got["direction"] != tc.direction || got["lines"] != tc.lines || got["smooth"] != true {
			t.Errorf("POST %s sent %v, want %s by %v, smooth", tc.path, got, tc.direction, tc.lines)
		}
	}
}
