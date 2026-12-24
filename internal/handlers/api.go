package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
	"github.com/mirceanton/teleprompter/internal/hub"
)

// DefaultScrollLines is how far a scroll request moves when it doesn't say.
const DefaultScrollLines = 5

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// ConnectionCounter reports how many WebSocket connections are live. Both a
// single hub and the multi-user session manager implement it.
type ConnectionCounter interface {
	ConnectionCount() int
}

func WebSocketHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := hubFrom(r)
		if h == nil {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.Serve(conn)
	}
}

func HealthHandler(c ConnectionCounter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":           "ok",
			"connection_count": c.ConnectionCount(),
		})
	}
}

func LiveHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

// Playback returns a handler that issues cmd to the room in the request
// context.
func Playback(cmd hub.Command) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h := hubFrom(r); h != nil {
			h.Do(cmd)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ScrollLinesParam scrolls by the {lines} route parameter, falling back to
// DefaultScrollLines when it isn't a positive number.
func ScrollLinesParam(direction hub.Direction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lines, err := strconv.Atoi(chi.URLParam(r, "lines"))
		if err != nil || lines < 1 {
			lines = DefaultScrollLines
		}
		Playback(hub.ScrollLines{Direction: direction, Lines: lines})(w, r)
	}
}
