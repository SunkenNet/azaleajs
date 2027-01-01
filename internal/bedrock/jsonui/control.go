package jsonui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Model is where a screen gets what it shows.
type Model interface {
	// Global is the value of a binding, or false when there is no such binding.
	Global(name string) (any, bool)
	// Item is the value of a binding of an entry of a collection. in has the
	// places in the collections around it too.
	Item(collection string, index int, name string, in map[string]int) (any, bool)
	// Products are what a factory of the client has made, by the factory's name.
	Products(factory string) []Product
}

// Product is a control that the client asks a factory for.
type Product struct {
	// Key tells products apart. One with the same key stays the same control.
	Key string
	// ID is one of the factory's control_ids. Empty is its control_name.
	ID string
	// Vars and Bag are what the client gives the new control, which everything in
	// it can read, and Index its places in collections.
	Vars, Bag map[string]any
	Index     map[string]int
	// Since is when it was made, in seconds of the screen's clock.
	Since float64
}

// flattened is a definition with everything of its bases.
type flattened struct {
	props map[string]any
	// space is where the names in its controls are looked for.
	space string
}

const (
	maxControls = 60000
	maxDepth    = 96
	maxBases    = 48
)

func (l *Library) flatten(d *definition, depth int) *flattened {
	if f := l.flat[d]; f != nil {
		return f
	}
	f := &flattened{props: map[string]any{}, space: d.space}
	if d.base != "" {
		if depth > maxBases {
			l.problem("%s.%s: its bases form a ring", d.space, d.name)
		} else if base := l.find(d.space, d.base); base != nil && base != d {
			below := l.flatten(base, depth+1)
			maps.Copy(f.props, below.props)
			if _, own := d.props["controls"]; !own {
				f.space = below.space
			}
		} else {
			l.problem("%s.%s: there is no %s", d.space, d.name, d.base)
		}
	}
	overlay(f.props, d.props)
	l.flat[d] = f
	return f
}

func overlay(props, over map[string]any) {
	for k, v := range over {
		props[k] = v
	}
}

// A scope has the variables that a control and its children see.
type scope struct {
	parent *scope
	vars   map[string]any
	// soft are those that only a |default gave, which one further in replaces.
	soft map[string]bool
	busy map[string]bool
	// given tells that the client gave the values, in which nothing stands for
	// something else.
	given bool
	work  *work
}

// inner is a scope with more variables.
func (s *scope) inner(vars map[string]any) *scope {
	return &scope{parent: s, vars: vars, work: s.work}
}

// work is what the scopes of a screen share: the expressions read so far, and
// how much an update has put together. A variable that names another twice
// doubles what it takes, so that a few lines could ask for more than there is
// memory.
type work struct {
	parsed map[string]*expr
	// depth is how many values are put together inside of each other, one what
	// the outermost of them took so far, and all what the whole update took.
	depth, one, all int
	// written is how long the texts are that went into others.
	written int
	over    bool
}

const (
	// A few screens have all the expressions there are, unless a pack makes them up.
	maxParsed = 1 << 15
	// The largest value of the game's files takes 34, and a form with 3000
	// buttons 1.5 million.
	maxOne     = 1 << 14
	maxAll     = 1 << 22
	maxWritten = 1 << 27
)

// spend tells whether a value may take this much more.
func (w *work) spend(n int) bool {
	w.one += n
	w.all += n
	if w.one > maxOne || w.all > maxAll {
		w.over = true
		return false
	}
	return true
}

// write tells whether these values may still go into a text.
func (w *work) write(a, b any) bool {
	for _, v := range []any{a, b} {
		if text, ok := v.(string); ok {
			w.written += len(text)
		}
	}
	w.over = w.over || w.written > maxWritten
	return w.written <= maxWritten
}

// parse reads an expression, or gives nil for a text that is none.
func (w *work) parse(src string) *expr {
	e, known := w.parsed[src]
	if known {
		return e
	}
	e, err := parseExpr(src)
	if err != nil {
		e = nil
	}
	if w.parsed == nil || len(w.parsed) >= maxParsed {
		w.parsed = map[string]*expr{}
	}
	w.parsed[src] = e
	return e
}

// verbatim is a text that is no variable, binding or expression, whatever it
// starts with.
type verbatim string

// plain is a value as bindings have it, where a text is only a text.
func plain(v any) any {
	switch v := v.(type) {
	case verbatim:
		return string(v)
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = plain(v[i])
		}
		return out
	}
	return v
}

func (s *scope) get(name string) any {
	for at := s; at != nil; at = at.parent {
		if raw, ok := at.vars[name]; ok && !at.busy[name] {
			if text, ok := raw.(string); ok && at.given {
				return verbatim(text)
			}
			switch v := raw.(type) {
			case string, []any, map[string]any:
				if at.busy == nil {
					at.busy = map[string]bool{}
				}
				at.busy[name] = true
				out := at.resolve(v)
				delete(at.busy, name)
				return out
			}
			return raw
		}
	}
	return nil
}

// has tells whether a variable has a value that is no default.
func (s *scope) has(name string) bool {
	for at := s; at != nil; at = at.parent {
		if _, ok := at.vars[name]; ok {
			return !at.soft[name]
		}
	}
	return false
}

// resolve puts the variables into a value. Bindings stay in it as names, and
// expressions with bindings as expressions. A value that takes too much is nil.
func (s *scope) resolve(raw any) any {
	w := s.work
	if w.depth == 0 {
		w.one = 0
	}
	w.depth++
	defer func() { w.depth-- }()
	if !w.spend(1) {
		return nil
	}
	switch v := raw.(type) {
	case string:
		switch {
		case len(v) > 1 && v[0] == '$':
			return s.get(v)
		case len(v) > 1 && v[0] == '(':
			e := w.parse(v)
			if e == nil {
				return v
			}
			if !w.spend(len(v) / 4) {
				return nil
			}
			if e = e.with(s.get); !e.constant() {
				return e
			}
			out := e.eval(w, nil)
			if text, ok := out.(string); ok && !w.spend(len(text)/16) {
				return nil
			}
			return out
		}
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = s.resolve(v[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k := range v {
			out[k] = s.resolve(v[k])
		}
		return out
	}
	return raw
}

// Control is an element of a screen.
type Control struct {
	Name, Type string
	Parent     *Control
	Children   []*Control
	screen     *Screen
	space      string
	scope      *scope
	props      map[string]any
	bag        map[string]any
	// given is the Bag of a Product.
	given    map[string]any
	bindings []binding
	indices  map[string]int
	factory  *factory
	grid     *gridState
	key      string
	since    float64
	// dynamic children come from a factory or a grid, which asked for those with
	// the keys in asked.
	dynamic bool
	asked   []string
	sizes   sizing
	box     box
	scroll  float64
	hovered bool
	pressed bool
	// off is the child of a button for another state, and gone one that ended.
	off, gone bool
	cut       bool
	sources   map[string]*Control
	sourcesAt int
	ran       bool
	ranOnce   bool
	shown     bool
	anims     []*animation

	buttonMappings any
	// complaints counts its problems, and mismatched has the values of the wrong
	// type that are known.
	complaints int
	mismatched map[string]bool
}

const maxComplaints = 8

// problem notes what is wrong with a control. It is found again at every update.
func (c *Control) problem(format string, args ...any) {
	if c.complaints >= maxComplaints || len(c.screen.problems) >= maxProblems {
		return
	}
	c.complaints++
	c.screen.Problem("%s: "+format, append([]any{c.Path()}, args...)...)
}

type factory struct {
	name    string
	control string
	ids     map[string]any
	most    int
}

// What a control's properties mean by themselves is not resolved as text.
var structural = map[string]bool{"controls": true, "variables": true, "factory": true, "control_ids": true, "bindings": true, "button_mappings": true, "modifications": true}

func (s *Screen) build(name string, f *flattened, over map[string]any, parent *Control, outer *scope, depth int) *Control {
	if s.count >= maxControls || s.built >= maxControls || depth > maxDepth {
		s.Problem("the screen has too many controls, or they nest too deeply")
		return nil
	}
	s.count++
	s.built++
	props := f.props
	if len(over) > 0 {
		props = maps.Clone(f.props)
		overlay(props, over)
	}
	c := &Control{Name: name, Parent: parent, screen: s, space: f.space, props: map[string]any{}, bag: map[string]any{}, since: s.now}
	c.scope = outer.inner(map[string]any{})
	c.scope.soft = map[string]bool{}
	for key, v := range props {
		if !strings.HasPrefix(key, "$") {
			continue
		}
		if plain, ok := strings.CutSuffix(key, "|default"); ok {
			if _, set := props[plain]; !set && !outer.has(plain) {
				c.scope.vars[plain], c.scope.soft[plain] = v, true
			}
			continue
		}
		c.scope.vars[key] = v
	}
	for _, item := range asList(props["variables"]) {
		cond, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if requires, ok := cond["requires"]; ok && !truth(c.scope.resolve(requires)) {
			continue
		}
		// The values are those of before this entry.
		set := map[string]any{}
		for key, v := range cond {
			if strings.HasPrefix(key, "$") {
				plain, isDefault := strings.CutSuffix(key, "|default")
				if !isDefault || !c.scope.has(plain) {
					set[plain] = c.scope.resolve(v)
				}
			}
		}
		for name, v := range set {
			c.scope.vars[name] = v
			delete(c.scope.soft, name)
		}
	}
	if v, ok := props["ignored"]; ok && truth(c.scope.resolve(v)) {
		s.count--
		return nil
	}
	for key, v := range props {
		if !strings.HasPrefix(key, "$") && !structural[key] {
			c.props[key] = c.scope.resolve(v)
		}
	}
	c.Type, _ = c.props["type"].(string)
	if parent != nil {
		c.indices = parent.indices
	}
	if at, ok := number(c.props["collection_index"]); ok && c.props["collection_index"] != nil && parent != nil {
		if collection := parent.collection(); collection != "" {
			c.index(collection, int(at))
		}
	}
	if bag, ok := c.props["property_bag"].(map[string]any); ok {
		for name, v := range bag {
			c.bag[name] = plain(v)
		}
	}
	if c.Type == "toggle" || c.Type == "dropdown" {
		c.bag["#toggle_state"] = false
	}
	c.buttonMappings = props["button_mappings"]
	c.readBindings(props["bindings"])
	c.readAnimations()
	c.sizes = c.readSizes()
	c.readFactory(props)
	if c.Type == "grid" {
		c.grid = &gridState{}
	}
	list, _ := c.scope.resolveControls(props["controls"])
	for _, item := range list {
		entry, _ := item.(map[string]any)
		for key, body := range entry {
			own, _ := body.(map[string]any)
			if child := c.add(key, own, c.scope, depth+1); child != nil {
				c.Children = append(c.Children, child)
			}
		}
	}
	return c
}

// resolveControls gives a list of controls, which may be in a variable. What is
// in it stays as it is for the children to read.
func (s *scope) resolveControls(raw any) ([]any, bool) {
	for range 8 {
		switch v := raw.(type) {
		case []any:
			return v, true
		case string:
			if len(v) < 2 || v[0] != '$' {
				return nil, false
			}
			next := any(nil)
			for at := s; at != nil && next == nil; at = at.parent {
				next = at.vars[v]
			}
			raw = next
		default:
			return nil, false
		}
	}
	return nil, false
}

func (c *Control) index(collection string, i int) {
	c.indices = maps.Clone(c.indices)
	if c.indices == nil {
		c.indices = map[string]int{}
	}
	c.indices[collection] = i
}

// collection is the name of the collection that the children are entries of.
func (c *Control) collection() string {
	for at := c; at != nil; at = at.Parent {
		if name, ok := at.props["collection_name"].(string); ok && name != "" {
			return name
		}
	}
	return ""
}

// add makes a child from its key, name@base, and its own properties.
func (c *Control) add(key string, own map[string]any, outer *scope, depth int) *Control {
	name, base := splitKey(key)
	if strings.HasPrefix(name, "$") {
		name = asText(outer.get(name))
	}
	if base == "" {
		f := &flattened{props: own, space: c.space}
		if own == nil {
			f.props = map[string]any{}
		}
		return c.screen.build(name, f, nil, c, outer, depth)
	}
	// The variable that names the base may be one of the control's own.
	if strings.HasPrefix(base, "$") || strings.HasPrefix(base, "(") {
		v := any(nil)
		inner := outer.inner(own)
		if v = inner.resolve(base); v == nil {
			if d, ok := own[base+"|default"]; ok {
				v = outer.resolve(d)
			}
		}
		ref := asText(v)
		if ref == "" {
			c.problem("%s has no value, so there is no %s", base, name)
			return nil
		}
		base = strings.TrimPrefix(ref, "@")
	}
	f := c.screen.reference(base, c.space)
	if f == nil {
		c.problem("there is no %s for %s", base, name)
		return nil
	}
	// Names in its own controls belong to where its base is from, which packs
	// often overlook.
	if _, ownControls := own["controls"]; ownControls {
		if space, _, ok := cutSpace(base); ok {
			f = &flattened{props: f.props, space: space}
		} else {
			f = &flattened{props: f.props, space: c.space}
		}
	}
	return c.screen.build(name, f, own, c, outer, depth)
}

// reference finds a definition by a name, name@base or @base.
func (s *Screen) reference(ref, space string) *flattened {
	if i := strings.LastIndexByte(ref, '@'); i >= 0 {
		ref = ref[i+1:]
	}
	if d := s.library.find(space, ref); d != nil {
		return s.library.flatten(d, 0)
	}
	return nil
}

// Path is where a control is, from the top.
func (c *Control) Path() string {
	var parts []string
	for at := c; at != nil && len(parts) < maxDepth; at = at.Parent {
		parts = append(parts, at.Name)
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}

func (c *Control) readFactory(props map[string]any) {
	read := func(m map[string]any, name string) {
		f := &factory{name: name}
		if own, ok := c.scope.resolve(m["name"]).(string); ok && own != "" {
			f.name = own
		}
		f.control, _ = c.scope.resolve(m["control_name"]).(string)
		f.ids, _ = c.scope.resolve(m["control_ids"]).(map[string]any)
		if n, ok := number(c.scope.resolve(m["max_children_size"])); ok {
			f.most = int(n)
		}
		c.factory = f
	}
	if m, ok := c.scope.resolve(props["factory"]).(map[string]any); ok && len(m) > 0 {
		read(m, c.Name)
	} else if c.Type == "factory" {
		read(props, c.Name)
	}
}

// made brings the children that a factory makes up to date.
func (c *Control) made(depth int) {
	if c.factory == nil {
		return
	}
	var wanted []Product
	length, counted := c.bag["#collection_length"]
	if list, ok := length.([]any); ok {
		for i, id := range list {
			name, _ := id.(string)
			wanted = append(wanted, Product{Key: fmt.Sprint(i, name), ID: name, Since: c.since})
		}
	} else if n, ok := number(length); counted && length != nil && ok {
		for i := range int(max(0, min(maxControls/4, n))) {
			wanted = append(wanted, Product{Key: fmt.Sprint(i), Since: c.since})
		}
	} else {
		wanted = c.screen.model.Products(c.factory.name)
	}
	if most := c.factory.most; most > 0 && len(wanted) > most {
		wanted = wanted[len(wanted)-most:]
	}
	c.replace(wanted, depth, func(p Product) string {
		if p.ID != "" && c.factory.ids != nil {
			ref, _ := c.factory.ids[p.ID].(string)
			if ref == "" {
				c.problem("the factory %s has no control for %q", c.factory.name, p.ID)
			}
			return ref
		}
		return c.factory.control
	})
}

// replace keeps the children whose keys stay and makes the others.
func (c *Control) replace(wanted []Product, depth int, ref func(Product) string) {
	if slices.EqualFunc(wanted, c.asked, func(p Product, key string) bool { return p.Key == key }) {
		// The children are in the order of what was asked for.
		i := 0
		for _, child := range c.Children {
			if !child.dynamic {
				continue
			}
			for i < len(wanted) && wanted[i].Key != child.key {
				i++
			}
			if i < len(wanted) {
				child.given = wanted[i].Bag
			}
		}
		return
	}
	c.asked = c.asked[:0]
	for _, p := range wanted {
		c.asked = append(c.asked, p.Key)
	}
	collection := c.collection()
	old := map[string]*Control{}
	for _, child := range c.Children {
		if child.dynamic {
			old[child.key] = child
		}
	}
	kept := slices.DeleteFunc(slices.Clone(c.Children), func(x *Control) bool { return x.dynamic })
	defer func() {
		for _, child := range old {
			c.screen.count -= child.total()
		}
	}()
	for i, p := range wanted {
		child := old[p.Key]
		if child == nil {
			name := ref(p)
			if name == "" {
				continue
			}
			f := c.screen.reference(name, c.space)
			if f == nil {
				c.problem("there is no %s", name)
				continue
			}
			label, _, _ := strings.Cut(name, "@")
			if label == "" || label == name {
				_, label, _ = cutSpace(name[strings.LastIndexByte(name, '@')+1:])
			}
			inner := c.scope.inner(p.Vars)
			inner.given = true
			holder := *c
			if collection != "" {
				holder.index(collection, i)
			}
			for name, at := range p.Index {
				holder.index(name, at)
			}
			if child = c.screen.build(label, f, nil, &holder, inner, depth+1); child == nil {
				continue
			}
			child.Parent, child.key, child.dynamic = c, p.Key, true
			child.begin(p.Since)
		}
		child.given = p.Bag
		delete(old, p.Key)
		kept = append(kept, child)
	}
	c.Children = kept
	c.screen.forget()
}

// begin sets when a control and all in it came to be, for their animations.
func (c *Control) begin(at float64) {
	c.since = at
	for _, child := range c.Children {
		child.begin(at)
	}
}

// total is how many controls it is, with all in it.
func (c *Control) total() int {
	n := 1
	for _, child := range c.Children {
		n += child.total()
	}
	return n
}

// Prop is a property as it is now: one that names a binding has its value.
func (c *Control) Prop(name string) any {
	if v, ok := c.bag["#"+name]; ok && v != nil {
		return v
	}
	return c.value(c.props[name])
}

func (c *Control) value(raw any) any {
	switch v := raw.(type) {
	case verbatim:
		return string(v)
	case string:
		if len(v) > 1 && v[0] == '#' {
			return c.lookup(v)
		}
	case *expr:
		return v.eval(c.screen.work, c.lookup)
	case []any:
		for i := range v {
			switch v[i].(type) {
			case string, *expr:
				out := slices.Clone(v)
				for k := range out {
					out[k] = c.value(out[k])
				}
				return out
			}
		}
	}
	return raw
}

// held finds a value in the control's own bag, or in what the client gave it or
// something around it.
func (c *Control) held(name string) (any, bool) {
	if v, ok := c.bag[name]; ok {
		return v, true
	}
	for at := c; at != nil; at = at.Parent {
		if v, ok := at.given[name]; ok {
			return v, true
		}
	}
	return nil, false
}

// lookup finds what a binding's name stands for in this control.
func (c *Control) lookup(name string) any {
	v, ok := c.held(name)
	if !ok {
		c.problem("no binding gives it %s", name)
	}
	return v
}

func (c *Control) Text(name string) string {
	switch v := c.Prop(name).(type) {
	case string:
		return v
	case float64, bool:
		return asText(v)
	}
	return ""
}

func (c *Control) Number(name string, fallback float64) float64 {
	v := c.Prop(name)
	if v == nil {
		return fallback
	}
	if n, ok := number(v); ok {
		return n
	}
	return fallback
}

func (c *Control) Flag(name string, fallback bool) bool {
	v := c.Prop(name)
	if v == nil {
		return fallback
	}
	return truth(v)
}

// Numbers reads a list of numbers, or nil.
func (c *Control) Numbers(name string) []float64 { return numbers(c.Prop(name)) }

func numbers(v any) []float64 {
	list, ok := v.([]any)
	if !ok {
		if n, ok := number(v); ok && v != nil {
			return []float64{n}
		}
		return nil
	}
	out := make([]float64, 0, len(list))
	for _, item := range list {
		n, _ := number(item)
		out = append(out, n)
	}
	return out
}

// Indices are the control's places in all collections around it.
func (c *Control) Indices() map[string]int { return c.indices }

// Index is the control's place in a collection, or -1.
func (c *Control) Index(collection string) int {
	if i, ok := c.indices[collection]; ok {
		return i
	}
	return -1
}
