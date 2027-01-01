package jsonui

import (
	"maps"
	"slices"
	"strings"
)

type bindingKind int

const (
	bindGlobal bindingKind = iota
	bindView
	bindCollection
	bindDetails
)

type binding struct {
	kind       bindingKind
	name       string
	expression *expr
	target     string
	collection string
	condition  string
	source     string
	siblings   bool
	property   any
	done       bool
	text       string
}

func (c *Control) readBindings(raw any) {
	list, _ := c.scope.resolveControls(raw)
	if one, ok := raw.(map[string]any); ok {
		list = []any{one}
	}
	for _, item := range list {
		m, ok := c.scope.resolve(item).(map[string]any)
		if !ok || truth(m["ignored"]) {
			continue
		}
		b := binding{}
		kind, _ := m["binding_type"].(string)
		switch kind {
		case "", "global":
		case "view":
			b.kind = bindView
		case "collection":
			b.kind = bindCollection
		case "collection_details":
			b.kind = bindDetails
		case "none":
			continue
		default:
			c.problem("a binding of the unknown type %q", kind)
			continue
		}
		b.condition, _ = m["binding_condition"].(string)
		b.collection, _ = m["binding_collection_name"].(string)
		b.target, _ = m["binding_name_override"].(string)
		switch name := m["binding_name"].(type) {
		case string:
			b.name = name
		case *expr:
			b.expression = name
		case bool, float64:
			b.expression = &expr{value: name}
		}
		if b.kind == bindView {
			b.source, _ = m["source_control_name"].(string)
			b.siblings = truth(m["resolve_sibling_scope"])
			b.property = m["source_property_name"]
			b.target, _ = m["target_property_name"].(string)
			if b.property == nil || b.target == "" {
				continue
			}
			raw, _ := item.(map[string]any)
			b.text, _ = raw["source_property_name"].(string)
		} else if b.name == "" && b.expression == nil && b.kind != bindDetails {
			continue
		}
		if b.target == "" {
			b.target = b.name
		}
		c.bindings = append(c.bindings, b)
	}
}

// What a property takes. A client that checks its types stops at another one.
var propertyTypes = map[string]string{
	"#visible": "bool", "#enabled": "bool", "#focus_enabled": "bool", "#propagateAlpha": "bool", "#propagate_alpha": "bool", "#toggle_state": "bool",
	"#alpha": "number", "#clip_ratio": "number", "#anchored_offset_value_x": "number", "#anchored_offset_value_y": "number", "#size_binding_x": "number", "#size_binding_y": "number",
	"#layer": "number", "#maximum_grid_items": "number", "#slider_value": "number", "#slider_steps": "number",
	"#text": "text", "#texture": "text", "#texture_file_system": "text", "#color": "list", "#offset": "list", "#grid_dimensions": "list",
}

func typeOf(v any) string {
	switch v.(type) {
	case nil:
		return "nothing"
	case bool:
		return "bool"
	case float64:
		return "number"
	case string:
		return "text"
	case []any:
		return "list"
	}
	return "object"
}

// Mismatch is a value whose type does not fit the property that gets it.
type Mismatch struct {
	Control, Property, Wants, Got, Source string
}

func (c *Control) set(name string, v any, from string) {
	if want := propertyTypes[name]; want != "" && typeOf(v) != want {
		if key := name + " " + typeOf(v); !c.mismatched[key] {
			if c.mismatched == nil {
				c.mismatched = map[string]bool{}
			}
			c.mismatched[key] = true
			c.screen.mismatch(Mismatch{c.Path(), name, want, typeOf(v), from})
		}
		// The property keeps what it has.
		if v == nil || want == "number" || want == "list" {
			return
		}
	}
	if old, had := c.bag[name]; !had || !sameValue(old, v) {
		c.bag[name] = v
		c.screen.changed = true
	}
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, sameValue)
	case map[string]any:
		y, ok := b.(map[string]any)
		return ok && maps.EqualFunc(x, y, sameValue)
	}
	return a == b
}

// update runs the bindings of a control and of everything in it. hidden tells
// that something around it is not visible.
func (c *Control) update(hidden bool, depth int) {
	c.screen.visits++
	for i := range c.bindings {
		b := &c.bindings[i]
		switch b.condition {
		case "once":
			if b.done {
				continue
			}
		case "visibility_changed":
			continue
		}
		c.run(b)
	}
	visible := c.Flag("visible", true)
	if !c.ran || visible != c.shown {
		for i := range c.bindings {
			if c.bindings[i].condition == "visibility_changed" {
				c.run(&c.bindings[i])
				c.screen.changed = true
			}
		}
	}
	c.ran, c.shown = true, visible
	if hidden || !visible {
		// Others may still read what is in a control that nobody sees.
		if depth > 0 && len(c.Children) > 0 && c.screen.keep[c] {
			for _, child := range c.Children {
				child.update(true, depth-1)
			}
		}
		return
	}
	c.made(maxDepth - depth)
	c.fillGrid(maxDepth - depth)
	for _, child := range c.Children {
		child.update(false, depth-1)
	}
	c.choose()
}

func (c *Control) run(b *binding) {
	b.done = true
	s := c.screen
	switch b.kind {
	case bindView:
		from := c
		if b.source != "" {
			if from = c.source(b.source, b.siblings); from == nil {
				c.problem("no control %s to take %s from", b.source, b.target)
				return
			}
		}
		var v any
		switch p := b.property.(type) {
		case string:
			v = from.property(p)
		case *expr:
			v = p.eval(s.work, from.property)
		default:
			v = plain(p)
		}
		c.set(b.target, v, b.text)
	case bindDetails:
		i := c.Index(b.collection)
		c.set("#collection_index", float64(i), b.collection)
	case bindCollection:
		i := c.Index(b.collection)
		if i < 0 {
			c.problem("it is no entry of %s", b.collection)
			return
		}
		item := func(name string) any {
			v, ok := s.model.Item(b.collection, i, name, c.indices)
			if !ok {
				s.unknown(b.collection + " " + name)
			}
			return v
		}
		if b.expression != nil {
			if b.target != "" {
				c.set(b.target, b.expression.eval(s.work, item), b.collection)
			}
			return
		}
		if v, ok := s.model.Item(b.collection, i, b.name, c.indices); ok {
			c.set(b.target, v, b.collection+" "+b.name)
		} else {
			c.without(b, b.collection+" "+b.name)
		}
	default:
		if b.expression != nil {
			if b.target != "" {
				c.set(b.target, b.expression.eval(s.work, func(name string) any {
					v, ok := s.model.Global(name)
					if !ok {
						s.unknown(name)
					}
					return v
				}), "a global")
			}
			return
		}
		if !strings.HasPrefix(b.name, "#") {
			return
		}
		if v, ok := s.model.Global(b.name); ok {
			c.set(b.target, v, b.name)
		} else {
			c.without(b, b.name)
		}
	}
}

// without handles a binding that the model has no value for. What the client
// would show with one of its own stays hidden, and any other changes nothing.
func (c *Control) without(b *binding, name string) {
	c.screen.unknown(name)
	if b.target == "#visible" && c.screen.library.client[b.name] {
		c.set(b.target, false, name)
	}
}

// property is what a view binding reads of a control.
func (c *Control) property(name string) any {
	if v, ok := c.held(name); ok {
		return v
	}
	bare := strings.TrimPrefix(name, "#")
	switch bare {
	case "visible":
		return c.Flag("visible", true)
	case "enabled":
		return c.Flag("enabled", true)
	}
	if v, ok := c.props[bare]; ok {
		return c.value(v)
	}
	return nil
}

// source finds the control that a view binding names: the nearest one, from the
// control's own children outwards.
func (c *Control) source(name string, siblings bool) *Control {
	if c.sourcesAt != c.screen.generation {
		c.sources, c.sourcesAt = nil, c.screen.generation
	}
	if at, ok := c.sources[name]; ok {
		return at
	}
	var found *Control
	for at := c; at != nil && found == nil; at = at.Parent {
		if at.Name == name {
			found = at
			break
		}
		found = at.below(name)
		if siblings && at == c.Parent {
			break
		}
	}
	if c.sources == nil {
		c.sources = map[string]*Control{}
	}
	c.sources[name] = found
	// What others read is kept up to date, even where nobody sees it.
	for at := found; at != nil && !c.screen.keep[at]; at = at.Parent {
		c.screen.keep[at], c.screen.changed = true, true
	}
	return found
}

// below finds the control with a name that is the fewest levels further in.
func (c *Control) below(name string) *Control {
	level := c.Children
	for range maxDepth {
		if c.screen.searched += len(level); c.screen.searched > maxSearched {
			c.screen.Problem("too many controls take something from others")
			return nil
		}
		var next []*Control
		for _, child := range level {
			if child.Name == name {
				return child
			}
			next = append(next, child.Children...)
		}
		if len(next) == 0 {
			break
		}
		level = next
	}
	return nil
}
