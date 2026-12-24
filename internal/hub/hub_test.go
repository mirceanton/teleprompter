package hub_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mirceanton/teleprompter/internal/hub"
)

// These tests use the hub as its callers do: participants connect over a real
// WebSocket, and trusted commands go through Do.

type message map[string]any

type client struct {
	t    *testing.T
	conn *websocket.Conn
	id   string
}

type room struct {
	*hub.Hub
	t   *testing.T
	url string
}

func newRoom(t *testing.T) room {
	t.Helper()
	h := hub.New()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		h.Serve(conn)
	}))
	t.Cleanup(srv.Close)
	return room{Hub: h, t: t, url: "ws" + strings.TrimPrefix(srv.URL, "http")}
}

// connect joins the room without announcing a role.
func (r room) connect() *client {
	r.t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(r.url, nil)
	if err != nil {
		r.t.Fatalf("dial: %v", err)
	}
	r.t.Cleanup(func() { _ = conn.Close() })
	c := &client{t: r.t, conn: conn}
	c.id, _ = c.next("welcome")["participant_id"].(string)
	return c
}

// join connects with a role and returns the state_sync received for it.
func (r room) join(role string) (*client, message) {
	r.t.Helper()
	c := r.connect()
	c.send(message{"type": "mode", "mode": role})
	return c, c.next("state_sync")
}

func (c *client) send(msg message) {
	c.t.Helper()
	if err := c.conn.WriteJSON(msg); err != nil {
		c.t.Fatalf("send: %v", err)
	}
}

func (c *client) read() message {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var msg message
	if err := c.conn.ReadJSON(&msg); err != nil {
		c.t.Fatalf("read: %v", err)
	}
	return msg
}

// next returns the next message of the wanted type, skipping others.
func (c *client) next(want string) message {
	c.t.Helper()
	for {
		if msg := c.read(); msg["type"] == want {
			return msg
		}
	}
}

// nextCommand returns the next message that isn't about who is connected.
func (c *client) nextCommand() message {
	c.t.Helper()
	for {
		msg := c.read()
		switch msg["type"] {
		case "connection_update", "participants_update", "participant_left":
		default:
			return msg
		}
	}
}

func expect(t *testing.T, got, want message) {
	t.Helper()
	for k, v := range want {
		if !reflect.DeepEqual(got[k], v) {
			t.Errorf("%s = %#v, want %#v (in %v)", k, got[k], v, got)
		}
	}
}

func TestEmptyRoomState(t *testing.T) {
	for _, role := range []string{"controller", "teleprompter"} {
		_, sync := newRoom(t).join(role)
		expect(t, sync, message{
			"script": "", "has_script": false, "markdown_enabled": false,
			"is_playing": false, "at_end": false, "settings": map[string]any{},
		})
	}
}

// Every command a controller sends must reach the others in the shape the
// pages expect, and be reflected in what later joiners are told.
func TestControllerCommandsAreRelayedAndRetained(t *testing.T) {
	for _, tc := range []struct {
		name     string
		send     message
		retained message
	}{
		{"start", message{"type": "start"}, message{"is_playing": true}},
		{"pause", message{"type": "pause"}, message{"is_playing": false}},
		{"beginning", message{"type": "go_to_beginning"}, message{"is_playing": false, "at_end": false}},
		{"end", message{"type": "go_to_end"}, message{"is_playing": false, "at_end": true}},
		{"scroll", message{"type": "scroll_lines", "direction": "forward", "lines": 3.0, "smooth": true}, message{"is_playing": false}},
		{"text", message{"type": "text", "content": "hello"}, message{"script": "hello", "has_script": true}},
		{"empty text", message{"type": "text", "content": ""}, message{"script": "", "has_script": true}},
		{"markdown", message{"type": "markdown", "enabled": true}, message{"markdown_enabled": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRoom(t)
			controller, _ := r.join("controller")
			prompter, _ := r.join("teleprompter")

			controller.send(tc.send)

			if got := prompter.nextCommand(); !reflect.DeepEqual(got, tc.send) {
				t.Errorf("teleprompter got %v, want %v", got, tc.send)
			}
			for _, role := range []string{"controller", "teleprompter"} {
				_, sync := r.join(role)
				expect(t, sync, tc.retained)
			}
		})
	}
}

func TestDoReachesEveryoneAndIsRetained(t *testing.T) {
	r := newRoom(t)
	controller, _ := r.join("controller")
	prompter, _ := r.join("teleprompter")

	r.Do(hub.Start{})

	expect(t, controller.nextCommand(), message{"type": "start"})
	expect(t, prompter.nextCommand(), message{"type": "start"})
	_, sync := r.join("teleprompter")
	expect(t, sync, message{"is_playing": true})
}

func TestPlaybackTransitions(t *testing.T) {
	for _, tc := range []struct {
		name string
		cmds []hub.Command
		want message
	}{
		{"start clears the end position", []hub.Command{hub.GoToEnd{}, hub.Start{}}, message{"is_playing": true, "at_end": false}},
		{"pause keeps the end position", []hub.Command{hub.GoToEnd{}, hub.Pause{}}, message{"is_playing": false, "at_end": true}},
		{"end stops playback", []hub.Command{hub.Start{}, hub.GoToEnd{}}, message{"is_playing": false, "at_end": true}},
		{"beginning stops playback", []hub.Command{hub.Start{}, hub.GoToBeginning{}}, message{"is_playing": false, "at_end": false}},
		{"scrolling keeps playing", []hub.Command{hub.Start{}, hub.ScrollLines{Direction: hub.Forward, Lines: 5}}, message{"is_playing": true}},
		{"a script stops playback", []hub.Command{hub.Start{}, hub.SetScript{Text: "x"}}, message{"is_playing": false, "at_end": false}},
		{"a script clears the end position", []hub.Command{hub.GoToEnd{}, hub.SetScript{Text: "x"}}, message{"is_playing": false, "at_end": false}},
		{"the last script wins", []hub.Command{hub.SetScript{Text: "a"}, hub.SetScript{Text: "b"}}, message{"script": "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRoom(t)
			for _, cmd := range tc.cmds {
				r.Do(cmd)
			}
			_, sync := r.join("teleprompter")
			expect(t, sync, tc.want)
		})
	}
}

func TestJoiningDoesNotDisturbThoseWatching(t *testing.T) {
	r := newRoom(t)
	r.Do(hub.SetScript{Text: "hello"})
	r.Do(hub.Start{})
	watching, _ := r.join("teleprompter")

	_, sync := r.join("teleprompter")
	expect(t, sync, message{"script": "hello", "is_playing": true})

	// The pause is the first command seen, so the join sent none before it.
	r.Do(hub.Pause{})
	expect(t, watching.nextCommand(), message{"type": "pause"})
}

// Anything that isn't a well-formed command from a controller is neither
// relayed nor retained.
func TestRejectedMessages(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		msg        message
	}{
		{"start from a teleprompter", "teleprompter", message{"type": "start"}},
		{"text from a teleprompter", "teleprompter", message{"type": "text", "content": "sneaky"}},
		{"markdown from a teleprompter", "teleprompter", message{"type": "markdown", "enabled": true}},
		{"start without a role", "", message{"type": "start"}},
		{"unknown type", "controller", message{"type": "explode"}},
		{"no type", "controller", message{"content": "x"}},
		{"text without content", "controller", message{"type": "text"}},
		{"markdown without enabled", "controller", message{"type": "markdown"}},
		{"scroll sideways", "controller", message{"type": "scroll_lines", "direction": "left", "lines": 1}},
		{"scroll by nothing", "controller", message{"type": "scroll_lines", "direction": "forward"}},
		{"setting without a target", "controller", message{"type": "speed", "value": 2}},
		{"mirror without a target", "controller", message{"type": "mirror", "horizontal": true}},
		{"setting for an unknown target", "controller", message{"type": "speed", "value": 2, "target_id": "nobody"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRoom(t)
			prompter, _ := r.join("teleprompter")
			sender := r.connect()

			if tc.role == "teleprompter" {
				sender.send(message{"type": "mode", "mode": "teleprompter"})
				sender.next("state_sync")
			}
			if tc.role != "controller" {
				sender.send(tc.msg)
			}
			// Becoming a controller afterwards proves the hub has dealt with
			// everything above, and that the connection survived it.
			sender.send(message{"type": "mode", "mode": "controller"})
			sender.next("state_sync")
			if tc.role == "controller" {
				sender.send(tc.msg)
			}
			sender.send(message{"type": "go_to_end"})

			expect(t, prompter.nextCommand(), message{"type": "go_to_end"})
			_, sync := r.join("controller")
			expect(t, sync, message{
				"has_script": false, "markdown_enabled": false,
				"is_playing": false, "settings": map[string]any{},
			})
		})
	}
}

func TestSettingsAreSentToAndRetainedForOneTeleprompter(t *testing.T) {
	r := newRoom(t)
	controller, _ := r.join("controller")
	a, _ := r.join("teleprompter")
	b, _ := r.join("teleprompter")

	for _, msg := range []message{
		{"type": "speed", "value": 1.5},
		{"type": "width", "value": 80.0},
		{"type": "font_size", "value": 3.0},
		{"type": "lines_per_step", "value": 3.0},
		{"type": "mirror", "horizontal": true, "vertical": false},
	} {
		addressed := message{"target_id": a.id}
		for k, v := range msg {
			addressed[k] = v
		}
		controller.send(addressed)
		if got := a.nextCommand(); !reflect.DeepEqual(got, msg) {
			t.Errorf("teleprompter got %v, want %v", got, msg)
		}
	}

	r.Do(hub.Pause{})
	expect(t, b.nextCommand(), message{"type": "pause"}) // and none of a's settings

	settings := map[string]any{
		"scrollSpeed": 1.5, "textWidth": 80.0, "fontSize": 3.0,
		"linesPerStep": 3.0, "horizontalMirror": true,
	}
	_, sync := r.join("controller")
	expect(t, sync, message{"settings": map[string]any{a.id: settings}})

	// A teleprompter is told its own settings only, not keyed by ID.
	a.send(message{"type": "mode", "mode": "teleprompter"})
	expect(t, a.next("state_sync"), message{"settings": settings})
	b.send(message{"type": "mode", "mode": "teleprompter"})
	expect(t, b.next("state_sync"), message{"settings": map[string]any{}})
}

func TestLeavingDropsTheParticipantAndItsSettings(t *testing.T) {
	r := newRoom(t)
	controller, _ := r.join("controller")
	prompter, _ := r.join("teleprompter")
	r.Do(hub.SetNumber{Teleprompter: prompter.id, Setting: hub.Speed, Value: 2})
	if got := r.ConnectionCount(); got != 2 {
		t.Errorf("ConnectionCount = %d, want 2", got)
	}

	_ = prompter.conn.Close()
	expect(t, controller.next("participant_left"), message{"participant_id": prompter.id, "connection_count": 1.0})

	if got := r.ConnectionCount(); got != 1 {
		t.Errorf("ConnectionCount = %d, want 1", got)
	}
	_, sync := r.join("controller")
	expect(t, sync, message{"settings": map[string]any{}})
}
