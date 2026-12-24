package hub

// Command is something a controller, or an authorized HTTP caller, does to the
// room. The types in this file are the only implementations.
type Command interface {
	// record updates the retained state to reflect the command.
	record(s *roomState)
	// message is what the participants are sent.
	message() map[string]any
	// target is the ID of the only participant concerned, or "" for everyone.
	target() string
}

// everyone is embedded by commands that concern the whole room.
type everyone struct{}

func (everyone) target() string { return "" }

// Start begins playback. The room is playing from then on, whether or not a
// teleprompter is connected yet.
type Start struct{ everyone }

func (Start) record(s *roomState)     { s.isPlaying, s.atEnd = true, false }
func (Start) message() map[string]any { return map[string]any{"type": "start"} }

// Pause stops playback where it is.
type Pause struct{ everyone }

func (Pause) record(s *roomState)     { s.isPlaying = false }
func (Pause) message() map[string]any { return map[string]any{"type": "pause"} }

// GoToBeginning stops playback and returns to the start of the script.
type GoToBeginning struct{ everyone }

func (GoToBeginning) record(s *roomState)     { s.isPlaying, s.atEnd = false, false }
func (GoToBeginning) message() map[string]any { return map[string]any{"type": "go_to_beginning"} }

// GoToEnd stops playback and jumps to the end of the script.
type GoToEnd struct{ everyone }

func (GoToEnd) record(s *roomState)     { s.isPlaying, s.atEnd = false, true }
func (GoToEnd) message() map[string]any { return map[string]any{"type": "go_to_end"} }

// Direction is which way ScrollLines moves through the script.
type Direction string

// The directions a script can be scrolled in.
const (
	Backward Direction = "backward"
	Forward  Direction = "forward"
)

// ScrollLines moves by a number of lines. It is not retained: the distance
// depends on each teleprompter's font size, so there is no single position
// that could be replayed to a participant who joins later.
type ScrollLines struct {
	everyone
	Direction Direction
	Lines     int
}

func (ScrollLines) record(*roomState) {}
func (c ScrollLines) message() map[string]any {
	return map[string]any{
		"type":      "scroll_lines",
		"direction": c.Direction,
		"lines":     c.Lines,
		"smooth":    true,
	}
}

// SetScript replaces the script. Teleprompters stop and return to the
// beginning when they receive one, so the retained state does too.
type SetScript struct {
	everyone
	Text string
}

func (c SetScript) record(s *roomState) {
	s.script, s.hasScript = c.Text, true
	s.isPlaying, s.atEnd = false, false
}

func (c SetScript) message() map[string]any {
	return map[string]any{"type": "text", "content": c.Text}
}

// SetMarkdown switches between rendering the script as Markdown and as plain
// text.
type SetMarkdown struct {
	everyone
	Enabled bool
}

func (c SetMarkdown) record(s *roomState) { s.markdownEnabled = c.Enabled }
func (c SetMarkdown) message() map[string]any {
	return map[string]any{"type": "markdown", "enabled": c.Enabled}
}

// NumericSetting names a per-teleprompter display setting by its message type.
type NumericSetting string

// The numeric settings a teleprompter has.
const (
	Speed        NumericSetting = "speed"
	Width        NumericSetting = "width"
	FontSize     NumericSetting = "font_size"
	LinesPerStep NumericSetting = "lines_per_step"
)

// numericSettingKeys maps each setting to the name both pages know it by in a
// state_sync.
var numericSettingKeys = map[NumericSetting]string{
	Speed:        "scrollSpeed",
	Width:        "textWidth",
	FontSize:     "fontSize",
	LinesPerStep: "linesPerStep",
}

// SetNumber changes a numeric setting on one teleprompter.
type SetNumber struct {
	Teleprompter string
	Setting      NumericSetting
	Value        float64
}

func (c SetNumber) target() string { return c.Teleprompter }
func (c SetNumber) record(s *roomState) {
	s.recordSetting(c.Teleprompter, numericSettingKeys[c.Setting], c.Value)
}

func (c SetNumber) message() map[string]any {
	return map[string]any{"type": c.Setting, "value": c.Value}
}

// SetMirror changes mirroring on one teleprompter. Only horizontal mirroring
// is retained, as teleprompters don't implement vertical.
type SetMirror struct {
	Teleprompter string
	Horizontal   bool
	Vertical     bool
}

func (c SetMirror) target() string { return c.Teleprompter }
func (c SetMirror) record(s *roomState) {
	s.recordSetting(c.Teleprompter, "horizontalMirror", c.Horizontal)
}

func (c SetMirror) message() map[string]any {
	return map[string]any{"type": "mirror", "horizontal": c.Horizontal, "vertical": c.Vertical}
}

func (s *roomState) recordSetting(id, key string, value any) {
	if s.settings[id] == nil {
		s.settings[id] = make(map[string]any)
	}
	s.settings[id][key] = value
}
