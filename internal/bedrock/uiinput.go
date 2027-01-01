package bedrock

import (
	"fmt"
	"math"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
)

// The mouse on a screen of the client. Places are in pixels of the interface,
// from its top left, as the layout has them.

// shownUI is the screen that the player sees now, up to date.
func (s *session) shownUI() (*openScreen, error) {
	if s.assets == nil || s.assets.library() == nil {
		return nil, fmt.Errorf("the screens are laid out only with a copy of the game's own resource pack (bedrockAssets)")
	}
	if s.ui.size == [2]float64{} {
		s.ui.size = defaultUISize
	}
	o := s.frontUI()
	if o == nil {
		if of, _ := s.frontScreen(); of != nil || s.coveredPlainly() {
			return nil, fmt.Errorf("no UI file describes the screen that is open")
		}
		o = s.hudUI()
	}
	if o == nil {
		return nil, fmt.Errorf("the packs have no HUD")
	}
	o.update(s)
	if o.Point(s.ui.cursor[0], s.ui.cursor[1]) {
		o.update(s)
	}
	return o, nil
}

// defaultUISize is that of a picture of 960 by 540.
var defaultUISize = [2]float64{480, 270}

const maxLayoutRows = 2000

// partView is what scripts see of a control.
func partView(c *jsonui.Control) object {
	b := c.Box()
	out := object{"name": c.Name, "type": c.Type, "x": round3(b.X), "y": round3(b.Y), "width": round3(b.W), "height": round3(b.H)}
	switch c.Type {
	case "label":
		out["text"] = c.Written()
		if text, ok := c.Lines().Data.(setText); ok && c.Lines().Cut {
			out["shown"] = text.String()
		}
	case "image":
		out["texture"] = c.Text("texture")
	case "custom":
		out["renderer"] = c.Text("renderer")
	}
	if id, ok := c.Button("button.menu_select"); ok {
		out["button"] = id
	}
	if in := c.Indices(); len(in) > 0 {
		out["index"] = in
	}
	return out
}

// screenLayout lists what shows, with its place. name leaves only the parts
// whose name, type, text or texture has it.
func (s *session) screenLayout(name string) (object, error) {
	o, err := s.shownUI()
	if err != nil {
		return nil, err
	}
	rows := []object{}
	clipped := map[*jsonui.Control]jsonui.Item{}
	for _, it := range o.Items() {
		clipped[it.Control] = it
	}
	o.All(func(c *jsonui.Control) {
		it, drawn := clipped[c]
		if len(rows) >= maxLayoutRows || !drawn && !c.Interactive() {
			return
		}
		row := partView(c)
		if drawn {
			if it.Alpha <= 0 || it.Box.W <= 0 || it.Box.H <= 0 {
				return
			}
			row["layer"], row["alpha"] = it.Layer, round3(it.Alpha)
		}
		if name != "" {
			found := false
			for _, key := range []string{"name", "type", "text", "texture", "renderer", "button"} {
				text, _ := row[key].(string)
				found = found || containsFold(text, strings.ToLower(name))
			}
			if !found {
				return
			}
		}
		rows = append(rows, row)
	})
	return object{"screen": o.name, "size": s.ui.size, "cursor": s.ui.cursor, "parts": rows, "unknown_bindings": append([]string{}, o.Strangers()...)}, nil
}

// pointAt moves the mouse, and tells what is under it and what shows beside it.
func (s *session) pointAt(x, y float64) (object, error) {
	s.ui.cursor = [2]float64{finite(x), finite(y)}
	o, err := s.shownUI()
	if err != nil {
		return nil, err
	}
	out := object{"screen": o.name, "cursor": s.ui.cursor, "over": nil}
	if c := o.Hovered(); c != nil {
		out["over"] = partView(c)
	}
	for _, it := range o.Items() {
		if it.Text("renderer") == "hover_text_renderer" {
			if text, _ := it.Prop("hover_text").(string); text != "" {
				out["hover_text"] = text
			}
		}
	}
	return out, nil
}

func (s *session) scrollAt(x, y, by float64) (object, error) {
	out, err := s.pointAt(x, y)
	if err != nil {
		return nil, err
	}
	o, err := s.shownUI()
	if err != nil {
		return nil, err
	}
	out["scrolled"] = o.Scroll(x, y, finite(by))
	return out, nil
}

// clickAt does what the button, switch or slot under a place does. text is
// typed into a field there.
func (s *session) clickAt(x, y float64, right, shift bool, text *string) (object, error) {
	out, err := s.pointAt(x, y)
	if err != nil {
		return nil, err
	}
	o := s.ui.front
	if o == nil {
		return nil, fmt.Errorf("no screen is open to click on")
	}
	c := o.Hovered()
	if c == nil {
		out["did"] = nil
		return out, nil
	}
	if !c.Enabled() {
		return nil, fmt.Errorf("%s cannot be used", c.Name)
	}
	did, err := s.useControl(o, c, x, right, shift, text)
	if err != nil {
		return nil, err
	}
	out["did"] = did
	return out, nil
}

func (s *session) useControl(o *openScreen, c *jsonui.Control, x float64, right, shift bool, text *string) (any, error) {
	for name, first := range o.model.slots {
		if i := c.Index(name); i >= 0 && c.Type == "button" {
			at := slotName{"window", first.index + i}
			if first.window == 0 {
				at.Container = "inventory"
			}
			moved, err := s.clickSlot(at, right, shift)
			if err != nil {
				return nil, err
			}
			moved["slot"] = at
			return moved, nil
		}
	}
	f, _ := o.of.(*form)
	if f != nil {
		if done, did, err := f.change(c, x, text); done || err != nil {
			return did, err
		}
	}
	id, _ := c.Button("button.menu_select")
	press := func(button any) (any, error) { return s.answerDialog(button, nil) }
	switch id {
	case "button.form_button_click":
		if i := c.Index("form_buttons"); f != nil && i >= 0 && i < len(f.Elements) && f.Elements[i].Button != nil {
			return press(float64(*f.Elements[i].Button))
		}
	case "button.submit_custom_form":
		return press(nil)
	case "popup_dialog.left_button":
		return press(0.)
	case "popup_dialog.rightcancel_button":
		return press(1.)
	case "button.student_button":
		if i := c.Index("student_buttons_collection"); i >= 0 {
			return press(float64(i))
		}
	case "button.respawn_button":
		return press(nil)
	case "button.menu_exit", "popup_dialog.escape":
		if _, ok := o.of.(*window); ok {
			return s.closeWindow()
		}
		return s.closeDialog(false)
	}
	return object{"button": id}, nil
}

// change turns a switch, opens a list, chooses from one, moves a slider or types
// into a field of a form.
func (f *form) change(c *jsonui.Control, x float64, text *string) (bool, any, error) {
	i := c.Index("custom_form")
	if i < 0 || i >= len(f.Elements) {
		return false, nil, nil
	}
	e := &f.Elements[i]
	if option := c.Index("custom_dropdown"); option >= 0 && e.Type == "dropdown" {
		f.open = 0
		return true, object{"chosen": option}, e.set(float64(option))
	}
	switch {
	case c.Type == "dropdown":
		if f.open == i+1 {
			f.open = 0
		} else {
			f.open = i + 1
		}
		return true, object{"list_open": f.open > 0}, nil
	case c.Type == "toggle":
		on, _ := e.Value.(bool)
		return true, object{"value": !on}, e.set(!on)
	case c.Type == "edit_box":
		if text == nil {
			return true, object{"typing": true}, nil
		}
		return true, object{"value": *text}, e.set(*text)
	case e.Type == "slider" || e.Type == "step_slider":
		for c != nil && c.Type != "slider" {
			c = c.Parent
		}
		if c == nil || c.Box().W <= 0 {
			return false, nil, nil
		}
		share := max(0, min(1, (x-c.Box().X)/c.Box().W))
		if e.Type == "step_slider" {
			at := math.Round(share * float64(len(e.Options)-1))
			return true, object{"value": at}, e.set(max(0, at))
		}
		at := e.Min + math.Round(share*(e.Max-e.Min)/e.Step)*e.Step
		return true, object{"value": min(e.Max, at)}, e.set(min(e.Max, at))
	}
	return false, nil, nil
}
