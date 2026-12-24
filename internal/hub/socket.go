package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512 * 1024
)

// Serve joins conn to the room and blocks until it disconnects.
func (h *Hub) Serve(conn *websocket.Conn) {
	p := h.join(conn)
	go p.writePump()
	h.readPump(p)
}

func (h *Hub) readPump(p *participant) {
	defer func() {
		h.leave(p)
		_ = p.conn.Close()
	}()

	p.conn.SetReadLimit(maxMessageSize)
	_ = p.conn.SetReadDeadline(time.Now().Add(pongWait))
	p.conn.SetPongHandler(func(string) error {
		return p.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, raw, err := p.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("ws read error: %v", err)
			}
			return
		}
		if err := h.receive(p, raw); err != nil {
			log.Printf("ws message from participant %s dropped: %v", p.id, err)
		}
	}
}

func (p *participant) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = p.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-p.send:
			_ = p.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = p.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := p.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = p.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := p.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// incoming is the union of the fields of every message a page can send.
// Pointers tell a missing field from a zero one.
type incoming struct {
	Type       string    `json:"type"`
	Mode       string    `json:"mode"`
	TargetID   string    `json:"target_id"`
	Content    *string   `json:"content"`
	Enabled    *bool     `json:"enabled"`
	Value      *float64  `json:"value"`
	Horizontal *bool     `json:"horizontal"`
	Vertical   bool      `json:"vertical"`
	Direction  Direction `json:"direction"`
	Lines      int       `json:"lines"`
}

// receive acts on one message from p: either the role p joins with, or a
// command.
func (h *Hub) receive(p *participant, raw []byte) error {
	var msg incoming
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Type == "mode" {
		h.announceRole(p, msg.Mode)
		return nil
	}
	cmd, err := msg.command()
	if err != nil {
		return err
	}
	if !h.doAs(p, cmd) {
		return fmt.Errorf("%q is only accepted from a controller", msg.Type)
	}
	return nil
}

func (m incoming) command() (Command, error) {
	malformed := fmt.Errorf("malformed %q message", m.Type)

	switch m.Type {
	case "start":
		return Start{}, nil
	case "pause":
		return Pause{}, nil
	case "go_to_beginning":
		return GoToBeginning{}, nil
	case "go_to_end":
		return GoToEnd{}, nil
	case "scroll_lines":
		if m.Lines < 1 || (m.Direction != Backward && m.Direction != Forward) {
			return nil, malformed
		}
		return ScrollLines{Direction: m.Direction, Lines: m.Lines}, nil
	case "text":
		if m.Content == nil {
			return nil, malformed
		}
		return SetScript{Text: *m.Content}, nil
	case "markdown":
		if m.Enabled == nil {
			return nil, malformed
		}
		return SetMarkdown{Enabled: *m.Enabled}, nil
	case "speed", "width", "font_size", "lines_per_step":
		if m.Value == nil || m.TargetID == "" {
			return nil, malformed
		}
		return SetNumber{Teleprompter: m.TargetID, Setting: NumericSetting(m.Type), Value: *m.Value}, nil
	case "mirror":
		if m.Horizontal == nil || m.TargetID == "" {
			return nil, malformed
		}
		return SetMirror{Teleprompter: m.TargetID, Horizontal: *m.Horizontal, Vertical: m.Vertical}, nil
	case "":
		return nil, errors.New("message has no type")
	default:
		return nil, fmt.Errorf("unknown message type %q", m.Type)
	}
}
