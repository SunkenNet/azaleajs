package jsonui

import (
	"math"
	"strings"
)

// An animation changes one property of a control over time, and may go on with
// another one. Those that open and close a screen are left out: a screen is
// drawn as it stands afterwards.
type animation struct {
	property string
	steps    []animStep
}

type animStep struct {
	kind     string
	from, to any
	seconds  float64
	easing   string
	destroys string
}

const maxSteps = 64

func (c *Control) readAnimations() {
	add := func(ref, property string) {
		a := &animation{property: property}
		space := c.space
		for ref != "" && len(a.steps) < maxSteps {
			f := c.screen.reference(ref, space)
			if f == nil {
				c.screen.Problem("%s: there is no animation %s", c.Path(), ref)
				break
			}
			space = f.space
			get := func(name string) any { return c.scope.resolve(f.props[name]) }
			if f.props["play_event"] != nil {
				return
			}
			step := animStep{kind: asText(get("anim_type")), from: get("from"), to: get("to"), easing: asText(get("easing")), destroys: asText(get("destroy_at_end"))}
			step.seconds, _ = number(get("duration"))
			if a.property == "" && step.kind != "wait" {
				a.property = step.kind
			}
			a.steps = append(a.steps, step)
			next := asText(get("next"))
			if next == ref {
				// One that repeats shows its start.
				break
			}
			ref = next
		}
		if len(a.steps) > 0 {
			c.anims = append(c.anims, a)
		}
	}
	if list, ok := c.props["anims"].([]any); ok {
		for _, item := range list {
			if ref, ok := item.(string); ok && strings.HasPrefix(ref, "@") {
				add(ref, "")
			}
		}
	}
	for _, property := range []string{"alpha", "offset", "size", "color", "uv", "clip_ratio"} {
		if ref, ok := c.props[property].(string); ok && strings.HasPrefix(ref, "@") {
			delete(c.props, property)
			add(ref, property)
		}
	}
}

// animate sets what the animations say at this time.
func (c *Control) animate() {
	for _, a := range c.anims {
		left := c.screen.now - c.since
		var value any
		for i, step := range a.steps {
			over := left >= step.seconds
			if step.kind != "wait" {
				share := 1.
				if !over && step.seconds > 0 {
					share = ease(step.easing, math.Max(0, left/step.seconds))
				}
				value = between(step.from, step.to, share)
			}
			if !over {
				break
			}
			if step.destroys != "" {
				c.destroy(step.destroys)
			}
			left -= step.seconds
			if i == len(a.steps)-1 {
				break
			}
		}
		if value != nil {
			c.bag["#"+a.property] = value
		}
	}
	for _, child := range c.Children {
		child.animate()
	}
}

// destroy takes the control away that an animation names, mostly itself or one
// around it.
func (c *Control) destroy(name string) {
	for at := c; at != nil; at = at.Parent {
		if at.Name == name || at.dynamic && at.Name != "" && strings.HasPrefix(name, at.Name) {
			at.gone = true
			return
		}
	}
	// The name may be one that only the client knows. It means what was made.
	for at := c; at != nil; at = at.Parent {
		if at.dynamic {
			at.gone = true
			return
		}
	}
}

func between(a, b any, t float64) any {
	x, listA := a.([]any)
	y, listB := b.([]any)
	if listA && listB && len(x) == len(y) {
		out := make([]any, len(x))
		for i := range x {
			out[i] = between(x[i], y[i], t)
		}
		return out
	}
	n, okA := number(a)
	m, okB := number(b)
	if _, text := a.(string); okA && okB && !text {
		return n + (m-n)*t
	}
	if t < 1 {
		return a
	}
	return b
}

func ease(name string, t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	power := map[string]float64{"quad": 2, "cubic": 3, "quart": 4, "quint": 5}
	kind, how := "", ""
	for _, prefix := range []string{"in_out_", "in_", "out_"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			how, kind = prefix, rest
			break
		}
	}
	var in func(float64) float64
	switch p := power[kind]; {
	case p > 0:
		in = func(t float64) float64 { return math.Pow(t, p) }
	case kind == "sine":
		in = func(t float64) float64 { return 1 - math.Cos(t*math.Pi/2) }
	case kind == "expo":
		in = func(t float64) float64 {
			if t <= 0 {
				return 0
			}
			return math.Pow(2, 10*(t-1))
		}
	case kind == "circ":
		in = func(t float64) float64 { return 1 - math.Sqrt(1-t*t) }
	default:
		return t
	}
	switch how {
	case "in_":
		return in(t)
	case "out_":
		return 1 - in(1-t)
	}
	if t < .5 {
		return in(2*t) / 2
	}
	return 1 - in(2-2*t)/2
}
