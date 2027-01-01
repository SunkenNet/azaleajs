package jsonui

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Screen is one screen of the client, built from a definition and kept up to
// date with a model.
type Screen struct {
	library *Library
	model   Model
	letters Type
	root    *Control
	size    [2]float64
	now     float64
	cursor  [2]float64
	count   int
	// built is how many controls were made since the last update, as grids and
	// factories can ask for others again and again.
	built int
	// visits counts the controls that an update went through.
	visits int
	// compared counts the siblings that were measured for each other.
	compared int
	// searched counts the controls that were looked at to find others.
	searched int
	work     *work
	changed  bool
	// generation counts how often controls came or went.
	generation int
	measures   map[*Control]*measured
	keep       map[*Control]bool
	problems   []string
	told       map[string]bool
	unknowns   []string
	mismatches []Mismatch
	hover      *Control
	cutSeen    bool
}

// Open builds a screen from a definition, namespace.name. vars are the
// variables that the client sets for it.
func (l *Library) Open(name string, vars map[string]any, model Model, letters Type) (*Screen, error) {
	d := l.find("", name)
	if d == nil {
		return nil, fmt.Errorf("the packs have no %s", name)
	}
	s := &Screen{library: l, model: model, letters: letters, keep: map[*Control]bool{}, told: map[string]bool{}, measures: map[*Control]*measured{}, cursor: [2]float64{-1, -1}}
	s.work = &work{parsed: l.parsed}
	outer := (&scope{vars: l.globals, work: s.work}).inner(vars)
	outer.given = true
	s.root = s.build(d.name, l.flatten(d, 0), nil, nil, outer, 0)
	if s.root == nil {
		return nil, fmt.Errorf("%s is ignored", name)
	}
	return s, nil
}

// How much one update may do. The largest screens of the game take a fifth of it.
const (
	maxPasses   = 24
	maxVisits   = 1 << 18
	maxSearched = 1 << 20
)

// Update takes what the model says now, at a time in seconds and for a screen of
// this size in GUI pixels, and lays everything out.
func (s *Screen) Update(now, width, height float64) {
	s.now, s.size, s.built = now, [2]float64{width, height}, 0
	s.visits, s.compared, s.searched = 0, 0, 0
	s.work.all, s.work.written = 0, 0
	s.root.animate()
	for pass := 0; ; pass++ {
		s.changed = false
		s.measures = map[*Control]*measured{}
		s.root.update(false, maxDepth)
		if !s.changed {
			break
		}
		if pass == maxPasses || s.visits > maxVisits {
			s.Problem("the bindings of %s never settle", s.root.Name)
			break
		}
	}
	s.root.animate()
	s.Layout()
	if s.work.over {
		s.Problem("the variables and bindings of %s make too much of each other", s.root.Name)
	}
}

// Layout places everything again, for a change of the cursor or the scrolling.
func (s *Screen) Layout() {
	// What a label cuts can show and hide other controls.
	for range 3 {
		s.measures = map[*Control]*measured{}
		s.changed = false
		s.root.place(box{0, 0, s.size[0], s.size[1]}, 0)
		if !s.recut() {
			break
		}
	}
}

// recut runs the bindings that read whether a label was cut.
func (s *Screen) recut() bool {
	if !s.cutSeen {
		return false
	}
	s.cutSeen = false
	s.changed = false
	s.root.update(false, maxDepth)
	return s.changed
}

func (s *Screen) forget() {
	s.generation++
	s.changed = true
}

// Problem notes something that is wrong with the screen, once.
func (s *Screen) Problem(format string, args ...any) {
	text := clip(fmt.Sprintf(format, args...), 400)
	if !s.told[text] && len(s.problems) < maxProblems {
		s.told[text] = true
		s.problems = append(s.problems, text)
	}
}

func (s *Screen) unknown(name string) {
	if len(s.unknowns) >= 4*maxProblems {
		return
	}
	if key := "unknown " + name; !s.told[key] {
		s.told[key] = true
		s.unknowns = append(s.unknowns, name)
	}
}

func (s *Screen) mismatch(m Mismatch) {
	if key := "mismatch " + m.Control + m.Property + m.Got; !s.told[key] && len(s.mismatches) < maxProblems {
		s.told[key] = true
		s.mismatches = append(s.mismatches, m)
	}
}

// Problems are what is wrong with the screen, Unknowns the bindings that the
// model does not have, and Mismatches values of the wrong type.
func (s *Screen) Problems() []string { return s.problems }
func (s *Screen) Unknowns() []string { return s.unknowns }

// Strangers are those of the unknown bindings that the client has not either.
func (s *Screen) Strangers() []string {
	return slices.DeleteFunc(slices.Clone(s.unknowns), func(name string) bool { return s.library.client[name[strings.LastIndexByte(name, ' ')+1:]] })
}

func (s *Screen) Mismatches() []Mismatch { return s.mismatches }

// Root is the screen's own control.
func (s *Screen) Root() *Control { return s.root }

// Box is where a control is, in GUI pixels.
func (c *Control) Box() Box { return c.box }

// Find gives the first control with this name.
func (s *Screen) Find(name string) *Control {
	if s.root.Name == name {
		return s.root
	}
	return s.root.below(name)
}

// All calls f for every control that shows.
func (s *Screen) All(f func(*Control)) { s.root.each(f, 0) }

func (c *Control) each(f func(*Control), depth int) {
	if depth > maxDepth || !c.seen() {
		return
	}
	f(c)
	for _, child := range c.Children {
		child.each(f, depth+1)
	}
}

// Item is something to draw.
type Item struct {
	*Control
	Box, Clip Box
	Layer     int
	Alpha     float64
}

// Items are what the screen draws, the lowest first.
func (s *Screen) Items() []Item {
	var out []Item
	full := box{0, 0, s.size[0], s.size[1]}
	s.root.collect(&out, 0, 1, full, 0)
	slices.SortStableFunc(out, func(a, b Item) int { return a.Layer - b.Layer })
	return out
}

func (c *Control) collect(out *[]Item, layer int, alpha float64, clip box, depth int) {
	if depth > maxDepth || !c.seen() {
		return
	}
	layer += int(c.Number("layer", 0))
	own := alpha * math.Max(0, math.Min(1, c.Number("alpha", 1)))
	if !c.Flag("allow_clipping", true) {
		clip = box{0, 0, c.screen.size[0], c.screen.size[1]}
	}
	switch c.Type {
	case "image", "label", "custom", "edit_box":
		*out = append(*out, Item{c, c.box, clip, layer, own})
	}
	if c.Flag("propagate_alpha", false) || truth(c.bag["#propagateAlpha"]) {
		alpha = own
	}
	if c.Flag("clips_children", false) {
		inner := c.box
		if off := c.Numbers("clip_offset"); len(off) == 2 {
			inner.X, inner.Y = inner.X+off[0], inner.Y+off[1]
		}
		clip = clip.cut(inner)
	}
	for _, child := range c.Children {
		child.collect(out, layer, alpha, clip, depth+1)
	}
}

// Enabled tells whether a control and everything around it takes input.
func (c *Control) Enabled() bool {
	for at := c; at != nil; at = at.Parent {
		if !at.Flag("enabled", true) {
			return false
		}
	}
	return true
}

// choose shows the child that stands for the state of a button or toggle.
func (c *Control) choose() {
	state := ""
	switch c.Type {
	case "button", "slider_box", "edit_box":
		state = "default_control"
		switch {
		case !c.Enabled():
			state = "locked_control"
		case c.pressed:
			state = "pressed_control"
		case c.hovered:
			state = "hover_control"
		}
		if c.Text(state) == "" {
			state = "default_control"
		}
		c.only(state, "default_control", "hover_control", "pressed_control", "locked_control", "indent_control")
	case "toggle", "dropdown":
		on := "unchecked"
		if truth(c.bag["#toggle_state"]) {
			on = "checked"
		}
		state = on + "_control"
		switch {
		case !c.Enabled():
			state = on + "_locked_control"
		case c.hovered:
			state = on + "_hover_control"
		}
		if c.Text(state) == "" {
			state = on + "_control"
		}
		c.only(state, "checked_control", "unchecked_control", "checked_hover_control", "unchecked_hover_control", "checked_locked_control", "unchecked_locked_control",
			"checked_locked_hover_control", "unchecked_locked_hover_control")
	}
}

func (c *Control) only(state string, all ...string) {
	chosen := c.Text(state)
	for _, name := range all {
		if control := c.Text(name); control != "" {
			if child := c.childNamed(control); child != nil {
				if off := control != chosen; child.off != off {
					child.off = off
					c.screen.changed = true
				}
			}
		}
	}
}

func (c *Control) childNamed(name string) *Control {
	for _, child := range c.Children {
		if child.Name == name {
			return child
		}
	}
	return nil
}

var takesInput = map[string]bool{"button": true, "toggle": true, "dropdown": true, "slider": true, "slider_box": true, "edit_box": true, "scrollbar_box": true}

// Interactive tells whether a control takes the mouse.
func (c *Control) Interactive() bool { return takesInput[c.Type] }

// At is the control that a click at a point would reach.
func (s *Screen) At(x, y float64) *Control {
	var best *Control
	layer := math.MinInt
	full := box{0, 0, s.size[0], s.size[1]}
	var walk func(c *Control, at int, clip box, depth int)
	walk = func(c *Control, at int, clip box, depth int) {
		if depth > maxDepth || !c.seen() {
			return
		}
		at += int(c.Number("layer", 0))
		if !c.Flag("allow_clipping", true) {
			clip = full
		}
		if (takesInput[c.Type] || c.Type == "input_panel" && c.Flag("modal", false)) && at >= layer && c.box.in(x, y) && clip.in(x, y) && !c.Flag("follows_cursor", false) {
			best, layer = c, at
		}
		if c.Flag("clips_children", false) {
			clip = clip.cut(c.box)
		}
		for _, child := range c.Children {
			walk(child, at, clip, depth+1)
		}
	}
	walk(s.root, 0, full, 0)
	return best
}

// Point moves the cursor, and tells whether something else is hovered now, which
// the next update shows.
func (s *Screen) Point(x, y float64) bool {
	s.cursor = [2]float64{x, y}
	at := s.At(x, y)
	if at == s.hover {
		return false
	}
	if s.hover != nil {
		s.hover.hovered, s.hover.pressed = false, false
	}
	if s.hover = at; at != nil {
		at.hovered = true
	}
	return true
}

// Hovered is what the cursor is over, or nil.
func (s *Screen) Hovered() *Control { return s.hover }

// Scroll moves the scroll view under a point by GUI pixels, down for more.
func (s *Screen) Scroll(x, y, by float64) bool {
	var found *Control
	s.All(func(c *Control) {
		if c.Type == "scroll_view" && c.box.in(x, y) {
			found = c
		}
	})
	if found == nil {
		return false
	}
	before := found.scroll
	found.scroll = math.Max(0, found.scroll+by)
	s.Layout()
	return found.scroll != before
}

// Button is the client's button that a press on a control means, and the places
// of the control in its collections.
func (c *Control) Button(from string) (string, bool) {
	list, _ := c.scope.resolve(c.mappings()).([]any)
	for _, item := range list {
		m, _ := item.(map[string]any)
		if m == nil || truth(m["ignored"]) {
			continue
		}
		if asText(m["from_button_id"]) == from {
			if to := asText(m["to_button_id"]); to != "" {
				return to, true
			}
		}
	}
	return "", false
}

func (c *Control) mappings() any { return c.buttonMappings }
