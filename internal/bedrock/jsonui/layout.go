package jsonui

import (
	"math"
	"strings"
)

// A length is a sum of terms, each relative to something else.
type term struct {
	of byte
	n  float64
}

const (
	ofPixels   = 'p'
	ofParent   = '%'
	ofChildren = 'c'
	ofChild    = 'm'
	ofSibling  = 's'
	ofWidth    = 'x'
	ofHeight   = 'y'
)

type length struct {
	terms []term
	fill  bool
	// auto is "default" or nothing at all.
	auto bool
}

// sizing has the lengths of a control for each axis.
type sizing struct {
	size, least, most, offset [2]length
	static                    bool
}

// A box is a place in GUI pixels.
type box struct{ X, Y, W, H float64 }

// Box is a control's place on the screen.
type Box = box

func (b box) in(x, y float64) bool { return x >= b.X && y >= b.Y && x < b.X+b.W && y < b.Y+b.H }

func (b box) cut(o box) box {
	x0, y0 := math.Max(b.X, o.X), math.Max(b.Y, o.Y)
	x1, y1 := math.Min(b.X+b.W, o.X+o.W), math.Min(b.Y+b.H, o.Y+o.H)
	return box{x0, y0, math.Max(0, x1-x0), math.Max(0, y1-y0)}
}

func parseLength(raw any) (length, bool) {
	if n, ok := raw.(float64); ok {
		return length{terms: []term{{ofPixels, n}}}, true
	}
	text, ok := raw.(string)
	if !ok {
		return length{auto: true}, raw == nil
	}
	text = strings.ToLower(strings.TrimSpace(text))
	switch text {
	case "", "default":
		return length{auto: true}, true
	case "fill", "fill%":
		return length{fill: true}, true
	}
	var out length
	sign := 1.
	for i := 0; i < len(text); {
		switch c := text[i]; {
		case c == ' ' || c == ',':
			i++
		case c == '+':
			sign = 1
			i++
		case c == '-':
			sign = -1
			i++
		case c >= '0' && c <= '9' || c == '.':
			at := i
			for i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i] == '.') {
				i++
			}
			n, ok := number(text[at:i])
			if !ok {
				return out, false
			}
			for i < len(text) && text[i] == ' ' && i+2 < len(text) && text[i+1:i+3] == "px" {
				i++
			}
			t := term{ofPixels, sign * n}
			rest := text[i:]
			for _, unit := range []struct {
				text string
				of   byte
			}{{"%cm", ofChild}, {"%sm", ofSibling}, {"%c", ofChildren}, {"c%", ofChildren}, {"%x", ofWidth}, {"%y", ofHeight}, {"%", ofParent}, {"px", ofPixels}} {
				if strings.HasPrefix(rest, unit.text) {
					t.of = unit.of
					i += len(unit.text)
					break
				}
			}
			out.terms = append(out.terms, t)
			sign = 1
		default:
			return out, false
		}
	}
	return out, len(out.terms) > 0
}

func (c *Control) lengths(name string) (out [2]length, static bool) {
	out = [2]length{{auto: true}, {auto: true}}
	raw := c.props[name]
	static = true
	switch v := raw.(type) {
	case string:
		static = !strings.HasPrefix(v, "#")
	case *expr:
		static = false
	case []any:
		for _, item := range v {
			switch x := item.(type) {
			case string:
				static = static && !strings.HasPrefix(x, "#")
			case *expr:
				static = false
			}
		}
	}
	v := raw
	if bound, ok := c.bag["#"+name]; ok && bound != nil {
		v, static = bound, false
	} else if !static {
		v = c.value(raw)
	}
	if v == nil {
		return out, static
	}
	list := asList(v)
	for i := range min(2, len(list)) {
		l, ok := parseLength(list[i])
		if !ok {
			c.problem("the %s %q cannot be read", name, asText(list[i]))
			l = length{auto: true}
		}
		out[i] = l
	}
	return out, static
}

func (c *Control) readSizes() sizing {
	var s sizing
	var a, b, d, e bool
	s.size, a = c.lengths("size")
	s.least, b = c.lengths("min_size")
	s.most, d = c.lengths("max_size")
	s.offset, e = c.lengths("offset")
	s.static = a && b && d && e
	return s
}

// measured is what layout knows of a control so far.
type measured struct {
	known, busy [2]bool
	value       [2]float64
	// loose are the lengths as if the parent had none, which a parent needs that
	// is as large as its children.
	looseKnown, looseBusy [2]bool
	loose                 [2]float64
	// text is the label's text, by the axes that were measured loosely.
	text [4]*Block
}

func (c *Control) measure() *measured {
	m := c.screen.measures[c]
	if m == nil {
		m = &measured{}
		c.screen.measures[c] = m
		if !c.sizes.static || c.bag["#offset"] != nil || c.bag["#size"] != nil {
			c.sizes = c.readSizes()
		}
	}
	return m
}

// seen tells whether a control takes part in the layout.
func (c *Control) seen() bool { return !c.off && !c.gone && c.Flag("visible", true) }

func (c *Control) stacked() bool { return c.Type == "stack_panel" }

func (c *Control) mainAxis() int {
	if c.Text("orientation") == "horizontal" {
		return 0
	}
	return 1
}

// extent is the width or height of a control.
func (c *Control) extent(axis int) float64 {
	m := c.measure()
	if m.known[axis] {
		return m.value[axis]
	}
	if m.busy[axis] {
		return c.looseExtent(axis)
	}
	m.busy[axis] = true
	v := c.limit(axis, c.work(c.sizes.size[axis], axis, false), false)
	if c.Flag([2]string{"inherit_max_sibling_width", "inherit_max_sibling_height"}[axis], false) {
		v = math.Max(v, c.siblings(axis, false))
	}
	m.busy[axis] = false
	m.value[axis], m.known[axis] = math.Max(0, v), true
	return m.value[axis]
}

func (c *Control) looseExtent(axis int) float64 {
	m := c.measure()
	if m.looseKnown[axis] {
		return m.loose[axis]
	}
	if m.looseBusy[axis] {
		return 0
	}
	m.looseBusy[axis] = true
	v := c.limit(axis, c.work(c.sizes.size[axis], axis, true), true)
	if c.Flag([2]string{"inherit_max_sibling_width", "inherit_max_sibling_height"}[axis], false) {
		v = math.Max(v, c.siblings(axis, true))
	}
	m.looseBusy[axis] = false
	m.loose[axis], m.looseKnown[axis] = math.Max(0, v), true
	return m.loose[axis]
}

func (c *Control) limit(axis int, v float64, loose bool) float64 {
	if most := c.sizes.most[axis]; !most.auto && !(loose && most.needsParent()) {
		v = math.Min(v, c.work(most, axis, loose))
	}
	if least := c.sizes.least[axis]; !least.auto {
		v = math.Max(v, c.work(least, axis, loose))
	}
	return v
}

func (l length) needsParent() bool {
	for _, t := range l.terms {
		if t.of == ofParent {
			return true
		}
	}
	return l.fill
}

func (c *Control) parentExtent(axis int, loose bool) float64 {
	if loose || c.Parent == nil {
		if c.Parent == nil {
			return c.screen.size[axis]
		}
		return 0
	}
	if m := c.Parent.measure(); m.busy[axis] {
		return 0
	}
	return c.Parent.extent(axis)
}

func (c *Control) siblings(axis int, loose bool) float64 {
	widest := 0.
	if c.Parent == nil {
		return 0
	}
	// Each of many may ask for all others.
	if c.screen.compared += len(c.Parent.Children); c.screen.compared > maxVisits {
		c.screen.Problem("too many controls are as large as their siblings")
		return 0
	}
	for _, other := range c.Parent.Children {
		if other == c || !other.seen() {
			continue
		}
		if loose {
			widest = math.Max(widest, other.looseExtent(axis))
		} else if m := other.measure(); !m.busy[axis] {
			widest = math.Max(widest, other.extent(axis))
		}
	}
	return widest
}

func (c *Control) work(l length, axis int, loose bool) float64 {
	if use := c.bag[[2]string{"#size_binding_x", "#size_binding_y"}[axis]]; use != nil && c.Flag("use_anchored_offset", false) {
		if n, ok := number(use); ok {
			return n * c.parentExtent(axis, loose)
		}
	}
	switch {
	case l.fill:
		return c.rest(axis, loose)
	case l.auto:
		return c.usual(axis, loose)
	}
	sum := 0.
	for _, t := range l.terms {
		share := t.n / 100
		switch t.of {
		case ofPixels:
			sum += t.n
		case ofParent:
			sum += share * c.parentExtent(axis, loose)
		case ofChildren:
			sum += share * c.content(axis)
		case ofChild:
			sum += share * c.largest(axis)
		case ofSibling:
			sum += share * c.siblings(axis, loose)
		case ofWidth:
			sum += share * c.across(0, loose)
		case ofHeight:
			sum += share * c.across(1, loose)
		}
	}
	return sum
}

// across is the other length of the same control.
func (c *Control) across(axis int, loose bool) float64 {
	if m := c.measure(); m.busy[axis] {
		return 0
	}
	return c.extent(axis)
}

// content is the sum of the children's lengths.
func (c *Control) content(axis int) float64 {
	if c.Type == "grid" {
		return c.gridExtent(axis)
	}
	sum := 0.
	for _, child := range c.Children {
		if child.seen() {
			sum += child.looseExtent(axis)
		}
	}
	return sum
}

func (c *Control) largest(axis int) float64 {
	if c.Type == "grid" {
		return c.gridExtent(axis)
	}
	most := 0.
	for _, child := range c.Children {
		if child.seen() {
			most = math.Max(most, child.looseExtent(axis))
		}
	}
	return most
}

// rest is what the siblings in a stack leave.
func (c *Control) rest(axis int, loose bool) float64 {
	if loose || c.Parent == nil {
		return 0
	}
	whole := c.parentExtent(axis, false)
	if !c.Parent.stacked() || c.Parent.mainAxis() != axis {
		return whole
	}
	sharing := 0.
	for _, other := range c.Parent.Children {
		if !other.seen() {
			continue
		}
		if other.sizes.size[axis].fill {
			sharing++
		} else {
			whole -= other.extent(axis)
		}
	}
	return math.Max(0, whole/math.Max(1, sharing))
}

// usual is the length of a control that says "default" or nothing.
func (c *Control) usual(axis int, loose bool) float64 {
	switch c.Type {
	case "label":
		// How high a text is depends on its width, which may be known by then.
		b := c.block([2]bool{loose && (axis == 0 || !c.wide(0)), loose})
		return [2]float64{b.W, b.H}[axis]
	case "grid":
		return c.gridExtent(axis)
	case "stack_panel":
		if c.mainAxis() == axis {
			return c.content(axis)
		}
	}
	return c.parentExtent(axis, loose)
}

// Style is how a label writes its text.
type Style struct {
	Font, Size string
	Scale      float64
	// Padding is the space between lines, and Hyphen tells to mark broken words.
	Padding float64
	Hyphen  bool
	Align   string
}

// Block is a text broken into lines. Data is for who draws it.
type Block struct {
	W, H float64
	Cut  bool
	Data any
}

// Type measures texts. A limit below zero is none.
type Type interface {
	Set(text string, style Style, width, height float64) Block
	Localize(text string) string
}

func (c *Control) Style() Style {
	s := Style{Font: c.Text("font_type"), Size: c.Text("font_size"), Scale: c.Number("font_scale_factor", 1), Padding: c.Number("line_padding", 0), Hyphen: !c.Flag("hide_hyphen", false)}
	switch s.Align = c.Text("text_alignment"); s.Align {
	case "left", "center", "right":
	default:
		// Without one the anchor says it.
		from, _ := anchorOf(c.Text("anchor_from"))
		s.Align = [3]string{"left", "center", "right"}[int(from*2)]
	}
	return s
}

// Written is a label's text as the client shows it.
func (c *Control) Written() string {
	text, ok := c.Prop("text").(string)
	if !ok {
		return ""
	}
	if c.Flag("localize", true) {
		return c.screen.letters.Localize(text)
	}
	return text
}

// wide tells whether a control's width can be known, which is not so while
// something around it asks for the widths of what is in it.
func (c *Control) wide(depth int) bool {
	if c.measure().busy[0] || depth > maxDepth {
		return false
	}
	need := c.sizes.size[0].needsParent() || c.sizes.most[0].needsParent() || c.sizes.size[0].auto && c.Type != "label" && c.Type != "grid" && !(c.stacked() && c.mainAxis() == 0)
	return !need || c.Parent == nil || c.Parent.wide(depth+1)
}

// block breaks a label's text into lines. loose leaves limits of an axis out
// that the parent sets, for a parent that is as large as the label.
func (c *Control) block(loose [2]bool) *Block {
	m := c.measure()
	which := 0
	for axis := range loose {
		if loose[axis] && (c.sizes.size[axis].needsParent() || c.sizes.most[axis].needsParent()) {
			which |= 1 << axis
		}
	}
	if m.text[which] != nil {
		return m.text[which]
	}
	limits := [2]float64{-1, -1}
	for axis := range limits {
		if l := c.sizes.size[axis]; !l.auto && !(loose[axis] && l.needsParent()) {
			limits[axis] = c.extent(axis)
		}
		if l := c.sizes.most[axis]; !l.auto && !(loose[axis] && l.needsParent()) {
			if most := c.work(l, axis, loose[axis]); limits[axis] < 0 || most < limits[axis] {
				limits[axis] = most
			}
		}
	}
	b := c.screen.letters.Set(c.Written(), c.Style(), limits[0], limits[1])
	m.text[which] = &b
	if which == 0 && c.cut != b.Cut {
		c.cut = b.Cut
		c.bag["#using_ellipses"] = b.Cut
		c.screen.cutSeen = true
	}
	return &b
}

// Lines is the text of a label as it was laid out.
func (c *Control) Lines() *Block { return c.block([2]bool{}) }

var anchorNames = map[string][2]float64{"top_left": {0, 0}, "top_middle": {.5, 0}, "top_right": {1, 0}, "left_middle": {0, .5}, "center": {.5, .5}, "right_middle": {1, .5},
	"bottom_left": {0, 1}, "bottom_middle": {.5, 1}, "bottom_right": {1, 1}}

func anchorOf(name string) (x, y float64) {
	a, ok := anchorNames[name]
	if !ok {
		a = [2]float64{.5, .5}
	}
	return a[0], a[1]
}

// place gives a control and everything in it their places.
func (c *Control) place(at box, depth int) {
	c.box = at
	if depth > maxDepth {
		return
	}
	if c.Type == "grid" {
		c.placeGrid(depth)
		return
	}
	main, cursor := -1, 0.
	if c.stacked() {
		main = c.mainAxis()
	}
	own := c.Flag("use_child_anchors", false)
	for _, child := range c.Children {
		if !child.seen() {
			continue
		}
		size := [2]float64{child.extent(0), child.extent(1)}
		var from, to [2]float64
		from[0], from[1] = anchorOf(child.Text("anchor_from"))
		to[0], to[1] = anchorOf(child.Text("anchor_to"))
		var pos [2]float64
		whole := [2]float64{at.W, at.H}
		for axis := range 2 {
			switch {
			case axis == main:
				pos[axis] = cursor
				cursor += size[axis]
			case main >= 0 && !own:
			default:
				pos[axis] = from[axis]*whole[axis] - to[axis]*size[axis]
			}
			pos[axis] += child.shift(axis, whole[axis], size)
		}
		place := box{at.X + pos[0], at.Y + pos[1], size[0], size[1]}
		if child.Flag("follows_cursor", false) {
			place.X, place.Y = c.screen.cursor[0]-size[0]/2, c.screen.cursor[1]-size[1]/2
		}
		child.place(place, depth+1)
	}
	switch c.Type {
	case "scroll_view":
		c.scrollView(depth)
	case "slider":
		c.slider(depth)
	}
}

// slider puts the handle where the value is, and ends the progress there. The
// middle of the handle goes from one end to the other.
func (c *Control) slider(depth int) {
	value, _ := number(c.bag["#slider_value"])
	share := math.Max(0, math.Min(1, value))
	if knob := c.below(c.Text("slider_box_control")); knob != nil {
		to := knob.box
		if c.Text("slider_direction") == "vertical" {
			to.Y = c.box.Y + share*c.box.H - to.H/2
		} else {
			to.X = c.box.X + share*c.box.W - to.W/2
		}
		knob.place(to, depth+1)
	}
	for _, name := range []string{"progress_control", "progress_hover_control"} {
		if bar := c.below(c.Text(name)); bar != nil {
			to := bar.box
			to.W *= share
			bar.resize(0, to.W, 0)
			bar.place(to, depth+1)
		}
	}
}

// shift is the offset of a control on an axis.
func (c *Control) shift(axis int, whole float64, size [2]float64) float64 {
	sum := 0.
	for _, t := range c.sizes.offset[axis].terms {
		switch t.of {
		case ofPixels:
			sum += t.n
		case ofParent:
			sum += t.n / 100 * whole
		case ofWidth:
			sum += t.n / 100 * size[0]
		case ofHeight:
			sum += t.n / 100 * size[1]
		case ofChildren:
			sum += t.n / 100 * c.content(axis)
		case ofChild:
			sum += t.n / 100 * c.largest(axis)
		case ofSibling:
			sum += t.n / 100 * c.siblings(axis, false)
		}
	}
	// A bound offset is a share of the parent.
	if c.Flag("use_anchored_offset", false) {
		if n, ok := number(c.bag[[2]string{"#anchored_offset_value_x", "#anchored_offset_value_y"}[axis]]); ok {
			sum += n * whole
		}
	}
	return sum
}

// move shifts a control with everything in it.
func (c *Control) move(dx, dy float64, depth int) {
	c.box.X += dx
	c.box.Y += dy
	if depth < maxDepth {
		for _, child := range c.Children {
			child.move(dx, dy, depth+1)
		}
	}
}

// scrollView puts the content where it is scrolled to, and the box of the bar
// where that is.
func (c *Control) scrollView(depth int) {
	content, port := c.below(c.Text("scroll_content")), c.below(c.Text("scroll_view_port"))
	if content == nil || port == nil {
		return
	}
	over := math.Max(0, content.box.H-port.box.H)
	if c.Flag("jump_to_bottom_on_update", false) && !c.ranOnce {
		c.scroll = over
	}
	c.ranOnce = true
	c.scroll = math.Max(0, math.Min(over, c.scroll))
	content.move(0, -c.scroll, depth)
	knob, track := c.below(c.Text("scrollbar_box")), c.below(c.Text("scrollbar_track"))
	if knob == nil || track == nil {
		return
	}
	always := c.Flag("scrollbar_always_visible", false)
	knob.gone = over <= 0 && !always
	if track.gone = knob.gone; knob.gone {
		return
	}
	share := math.Min(1, port.box.H/math.Max(1, content.box.H))
	tall := math.Max(4, math.Floor(track.box.H*share))
	at := 0.
	if over > 0 {
		at = (track.box.H - tall) * c.scroll / over
	}
	knob.resize(1, tall, 0)
	knob.place(box{knob.box.X, track.box.Y + at, knob.box.W, tall}, depth)
}

// resize gives a control another length than it says itself, and lets what is in
// it measure again.
func (c *Control) resize(axis int, to float64, depth int) {
	for _, child := range c.Children {
		child.forgetSize(depth + 1)
	}
	m := c.measure()
	m.value[axis], m.known[axis] = to, true
}

func (c *Control) forgetSize(depth int) {
	delete(c.screen.measures, c)
	if depth < maxDepth {
		for _, child := range c.Children {
			child.forgetSize(depth + 1)
		}
	}
}
