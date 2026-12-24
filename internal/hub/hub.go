// Package hub runs a teleprompter room: it tracks who is connected, retains
// the room's state, and relays commands to the participants.
//
// Everything that changes a room is a Command given to the hub, which records
// it and sends it on in one step. What a joining participant is told about the
// room therefore always matches what the others were sent.
package hub

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	roleController   = "controller"
	roleTeleprompter = "teleprompter"
)

type participant struct {
	id       string
	role     string
	joinedAt time.Time
	conn     *websocket.Conn
	send     chan []byte
}

// queue hands data to the participant without blocking, dropping it when the
// participant is too slow to keep up.
func (p *participant) queue(data []byte) {
	select {
	case p.send <- data:
	default:
	}
}

// Hub is one teleprompter room.
type Hub struct {
	mu           sync.Mutex
	participants map[string]*participant
	state        roomState
}

// roomState is what the hub retains so that participants who join later can
// catch up. Only commands change it, apart from settings being dropped when
// the teleprompter they belong to leaves.
type roomState struct {
	script          string
	hasScript       bool // whether a script was ever set, vs. it being legitimately ""
	markdownEnabled bool
	isPlaying       bool
	atEnd           bool                      // whether the prompters are parked at the end rather than the beginning
	settings        map[string]map[string]any // participant ID -> last known settings
}

// New returns an empty room.
func New() *Hub {
	return &Hub{
		participants: make(map[string]*participant),
		state:        roomState{settings: make(map[string]map[string]any)},
	}
}

// Do records cmd in the room's state and sends it to the participants it
// concerns. The caller is trusted: Do is for commands that were authorized
// before reaching the hub, such as those from the HTTP playback routes.
func (h *Hub) Do(cmd Command) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.doLocked(cmd, "")
}

// doAs is Do on behalf of a participant, who is not sent their own command.
// Only controllers may issue commands; it reports whether cmd was accepted.
func (h *Hub) doAs(p *participant, cmd Command) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p.role != roleController {
		return false
	}
	h.doLocked(cmd, p.id)
	return true
}

func (h *Hub) doLocked(cmd Command, senderID string) {
	target := cmd.target()
	if target != "" && h.participants[target] == nil {
		return
	}

	cmd.record(&h.state)

	data, _ := json.Marshal(cmd.message())
	if target != "" {
		h.participants[target].queue(data)
		return
	}
	h.broadcastLocked(data, senderID)
}

func (h *Hub) broadcastLocked(data []byte, excludeID string) {
	for id, p := range h.participants {
		if id != excludeID {
			p.queue(data)
		}
	}
}

// ConnectionCount reports how many participants are connected.
func (h *Hub) ConnectionCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.participants)
}

func (h *Hub) join(conn *websocket.Conn) *participant {
	p := &participant{
		id:       newID(),
		joinedAt: time.Now(),
		conn:     conn,
		send:     make(chan []byte, 256),
	}
	welcome, _ := json.Marshal(map[string]any{
		"type":           "welcome",
		"participant_id": p.id,
	})

	h.mu.Lock()
	defer h.mu.Unlock()
	h.participants[p.id] = p
	p.queue(welcome)
	update, _ := json.Marshal(map[string]any{
		"type":             "connection_update",
		"connection_count": len(h.participants),
		"participants":     h.participantListLocked(),
	})
	h.broadcastLocked(update, p.id)
	return p
}

func (h *Hub) leave(p *participant) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.participants, p.id)
	delete(h.state.settings, p.id)
	close(p.send)
	left, _ := json.Marshal(map[string]any{
		"type":             "participant_left",
		"participant_id":   p.id,
		"connection_count": len(h.participants),
		"participants":     h.participantListLocked(),
	})
	h.broadcastLocked(left, "")
}

// announceRole records the role p joined with, tells everyone, and brings p up
// to date with the room.
func (h *Hub) announceRole(p *participant, role string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p.role = role
	update, _ := json.Marshal(map[string]any{
		"type":         "participants_update",
		"participants": h.participantListLocked(),
	})
	h.broadcastLocked(update, "")

	switch role {
	case roleController:
		// A controller shows every teleprompter's settings, keyed by ID.
		h.sendStateLocked(p, h.state.settings)
	case roleTeleprompter:
		// A teleprompter only needs its own. They are empty in practice, as
		// IDs don't survive a reconnect.
		own := h.state.settings[p.id]
		if own == nil {
			own = map[string]any{}
		}
		h.sendStateLocked(p, own)
	}
}

func (h *Hub) sendStateLocked(p *participant, settings any) {
	data, _ := json.Marshal(map[string]any{
		"type":             "state_sync",
		"script":           h.state.script,
		"has_script":       h.state.hasScript,
		"markdown_enabled": h.state.markdownEnabled,
		"is_playing":       h.state.isPlaying,
		"at_end":           h.state.atEnd,
		"settings":         settings,
	})
	p.queue(data)
}

func (h *Hub) participantListLocked() []map[string]any {
	result := make([]map[string]any, 0, len(h.participants))
	for _, p := range h.participants {
		result = append(result, map[string]any{
			"id":        p.id,
			"role":      p.role,
			"joined_at": p.joinedAt,
		})
	}
	return result
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
