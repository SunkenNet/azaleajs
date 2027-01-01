package jsonui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

type filePack map[string]string

func (p filePack) Name() string { return "test" }
func (p filePack) Read(path string) []byte {
	if s, ok := p[path]; ok {
		return []byte(s)
	}
	return nil
}

type fixed struct {
	globals  map[string]any
	items    map[string][]map[string]any
	products map[string][]Product
}

func (f *fixed) Global(name string) (any, bool) { v, ok := f.globals[name]; return v, ok }
func (f *fixed) Item(collection string, i int, name string, _ map[string]int) (any, bool) {
	if i >= len(f.items[collection]) {
		return nil, false
	}
	v, ok := f.items[collection][i][name]
	return v, ok
}
func (f *fixed) Products(name string) []Product { return f.products[name] }

// square letters are 5 wide and 10 high, and break wherever they must.
type square struct{}

func (square) Set(text string, style Style, width, height float64) Block {
	each := len(text)
	if width >= 0 {
		each = max(1, min(each, int(width/5)))
	}
	lines := max(1, (len(text)+each-1)/max(1, each))
	cut := height >= 0 && float64(lines*10) > max(10, height)
	if cut {
		lines = max(1, int(height/10))
	}
	return Block{W: float64(5 * each), H: float64(10 * lines), Cut: cut, Data: text}
}
func (square) Localize(text string) string { return strings.TrimPrefix(text, "translated.") }

// one is a pack of a single file of the namespace t.
func one(body string) filePack {
	return filePack{"ui/_ui_defs.json": `{"ui_defs": ["ui/t.json"]}`, "ui/t.json": `{"namespace": "t", ` + body + `}`}
}

func open(t *testing.T, model *fixed, vars map[string]any, packs ...Pack) *Screen {
	t.Helper()
	l := Load(packs)
	if problems := l.Problems(); len(problems) > 0 {
		t.Fatalf("problems of the files: %q", problems)
	}
	if model == nil {
		model = &fixed{}
	}
	s, err := l.Open("t.main", vars, model, square{})
	if err != nil {
		t.Fatal(err)
	}
	s.Update(0, 200, 100)
	return s
}

func quiet(t *testing.T, s *Screen) {
	t.Helper()
	if p := s.Problems(); len(p) > 0 {
		t.Errorf("problems: %q", p)
	}
}

func (b box) String() string { return fmt.Sprintf("%g,%g %gx%g", b.X, b.Y, b.W, b.H) }

func at(t *testing.T, s *Screen, want map[string]string) {
	t.Helper()
	for name, place := range want {
		if c := s.Find(name); c == nil {
			t.Errorf("there is no %s", name)
		} else if got := c.Box().String(); got != place {
			t.Errorf("%s is at %s, not at %s", name, got, place)
		}
	}
}

// outline is the names of what shows, in a line.
func outline(c *Control) string {
	out := c.Name
	var in []string
	for _, child := range c.Children {
		if child.seen() {
			in = append(in, outline(child))
		}
	}
	if len(in) > 0 {
		out += "(" + strings.Join(in, " ") + ")"
	}
	return out
}

func TestExpressions(t *testing.T) {
	bag := map[string]any{"#a": "abc", "#n": 7., "#yes": true, "#no": false, "#none": "", "#text": "x0100y0020rest", "#digits": "0042"}
	for src, want := range map[string]any{
		"(1 + 2 * 3)":                       7.,
		"((1 + 2) * 3)":                     9.,
		"(10 - 4 - 3)":                      3.,
		"(8 / 4 / 2)":                       1.,
		"(1 / 0)":                           nil,
		"(-#n + 1)":                         -6.,
		"(#a = 'abc')":                      true,
		"(#a == 'abc')":                     true,
		"(not #a = 'abc')":                  false,
		"(not (#a = 'x'))":                  true,
		"(not #yes or #yes)":                true,
		"(not #no and #no)":                 false,
		"(#no or #n > 6 and #yes)":          true,
		"(#n < 7)":                          false,
		"(#a - 'b')":                        "ac",
		"('aXbX' - 'X')":                    "ab",
		"(#a - '')":                         "abc",
		"(#a + 'd')":                        "abcd",
		"(#a + #n)":                         "abc7",
		"('n' + 0.5)":                       nil,
		"('%.2s' * #a)":                     "ab",
		"('%.5s' * #text)":                  "x0100",
		"('%.5s' * #text - 'x')":            "0100",
		"('%5s' * #a)":                      "  abc",
		"('%-5s' * #a)":                     "abc  ",
		"('%05s' * #a)":                     "0",
		"('%02s' * #a)":                     "abc",
		"(0 + #digits)":                     42.,
		"(#digits * 1)":                     42.,
		"(#a * 1)":                          nil,
		"(#n = 7)":                          true,
		"(#n = '7')":                        false,
		"(#none = '')":                      true,
		"(#missing = '')":                   true,
		"(not #missing)":                    true,
		"((#a - 'abc') = '')":               true,
		"(#yes = true)":                     true,
		"(a_word = 'a_word')":               true,
		"(('%.3s' * #text) = 'x01')":        true,
		"(#n > 1 and #n < 9 and not (#no))": true,
		"(#a = 'abc' or (#n = 1)":           true,
	} {
		e, err := parseExpr(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if got := e.eval(&work{}, func(name string) any { return bag[name] }); got != want {
			t.Errorf("%s is %#v, not %#v", src, got, want)
		}
	}
	for _, src := range []string{"(", "(1 +)", "('a)", "(1 2)", "(1..2)", strings.Repeat("(", 4000), "(" + strings.Repeat("not ", 3000) + "1)", strings.Repeat("-", 9000)} {
		if _, err := parseExpr(src); err == nil {
			t.Errorf("%s was read", clip(src, 20))
		}
	}
}

func TestPacksMergeTheirFiles(t *testing.T) {
	below := one(`
		"base": {"type": "panel", "size": [10, 20], "alpha": 0.5},
		"main@t.base": {"controls": [{"a@t.base": {}}, {"b@t.base": {"controls": [{"c@t.base": {}}]}}]}`)
	above := filePack{"ui/t.json": `{
		// A comment, and a comma too many.
		"base": {"size": [30, 40],},
		"main/b": {"layer": 3},
		"main/b/c": {"size": [1, 2]}
	}`}
	s := open(t, nil, nil, above, below)
	quiet(t, s)
	at(t, s, map[string]string{"a": "85,30 30x40", "b": "85,30 30x40", "c": "99.5,49 1x2"})
	if c := s.Find("a"); c.Number("alpha", 1) != 0.5 {
		t.Error("the property of the lower pack is lost")
	}
	if b := s.Find("b"); b.Number("layer", 0) != 3 {
		t.Error("the path to a control changed nothing")
	}
}

func TestAPackBringsFilesOfItsOwn(t *testing.T) {
	below := one(`"main@extra.main": {}`)
	above := filePack{
		"ui/_ui_defs.json":          `{"ui_defs": ["ui/extra.json"]}`,
		"ui/extra.json":             `{"namespace": "extra", "main": {"type": "panel", "size": ["$wide", 5]}}`,
		"ui/_global_variables.json": `{"$wide": 50}`,
	}
	s := open(t, nil, nil, above, below)
	quiet(t, s)
	if got := s.Root().Box().W; got != 200 {
		t.Errorf("a screen is %g wide", got)
	}
	if got := s.Root().extent(0); got != 50 {
		t.Errorf("the global variable gave %g", got)
	}
}

func TestModifications(t *testing.T) {
	for change, want := range map[string]string{
		`{"array_name": "controls", "operation": "insert_back", "value": {"x@t.p": {}}}`:                                         "a b c x",
		`{"array_name": "controls", "operation": "insert_back", "value": [{"x@t.p": {}}, {"y@t.p": {}}]}`:                        "a b c x y",
		`{"array_name": "controls", "operation": "insert_front", "value": [{"x@t.p": {}}, {"y@t.p": {}}]}`:                       "x y a b c",
		`{"array_name": "controls", "operation": "insert_after", "control_name": "a", "value": {"x@t.p": {}}}`:                   "a x b c",
		`{"array_name": "controls", "operation": "insert_before", "control_name": "c", "value": {"x@t.p": {}}}`:                  "a b x c",
		`{"array_name": "controls", "operation": "replace", "control_name": "b", "value": {"x@t.p": {}}}`:                        "a x c",
		`{"array_name": "controls", "operation": "remove", "control_name": "b"}`:                                                 "a c",
		`{"array_name": "controls", "operation": "swap", "control_name": "a", "target_control": "c"}`:                            "c b a",
		`{"array_name": "controls", "operation": "swap", "control_name": "a", "target": "c"}`:                                    "c b a",
		`{"array_name": "controls", "operation": "move_back", "control_name": "a"}`:                                              "b c a",
		`{"array_name": "controls", "operation": "move_front", "control_name": "c"}`:                                             "c a b",
		`{"array_name": "controls", "operation": "move_after", "control_name": "c", "target": "a"}`:                              "b c a",
		`{"array_name": "controls", "operation": "move_before", "control_name": "a", "target_control": "c"}`:                     "c a b",
		`{"operation": "remove", "control_name": "a"}, {"operation": "insert_back", "value": [{"x@t.p": {}}]}`:                   "b c x",
		`{"array_name": "controls", "operation": "insert_back", "value": {"x@t.p": {"ignored": true}}}`:                          "a b c",
		`{"array_name": "controls", "operation": "insert_back", "value": {"x@t.p": {"ignored": "$flag", "$flag|default":true}}}`: "a b c",
	} {
		below := one(`"p": {"type": "panel", "size": [1, 1]}, "main": {"type": "stack_panel", "controls": [{"a@t.p": {}}, {"b@t.p": {}}, {"c@t.p": {}}]}`)
		s := open(t, nil, nil, filePack{"ui/t.json": `{"namespace": "t", "main": {"modifications": [` + change + `]}}`}, below)
		quiet(t, s)
		if got := outline(s.Root()); got != "main("+want+")" {
			t.Errorf("%s gives %s, not %s", change, got, want)
		}
	}
	// What is not there is a problem, and the rest still happens.
	l := Load([]Pack{one(`"main": {"modifications": [{"operation": "remove", "control_name": "nobody"}, {"operation": "dance"},
		{"array_name": "controls", "operation": "insert_back", "value": {"x": {"type": "panel"}}}]}`)})
	if len(l.Problems()) != 2 {
		t.Errorf("problems %q", l.Problems())
	}
	if s, err := l.Open("t.main", nil, &fixed{}, square{}); err != nil || len(s.Root().Children) != 1 {
		t.Errorf("%v", err)
	}
}

func TestBindingsAreFoundByTheirProperties(t *testing.T) {
	below := one(`"main": {"type": "label", "text": "#text", "bindings": [{"binding_name": "#one", "binding_name_override": "#text"}, {"binding_name": "#two", "binding_name_override": "#color"}]}`)
	above := filePack{"ui/t.json": `{"main": {"modifications": [
		{"array_name": "bindings", "operation": "replace", "where": {"binding_name": "#one"}, "value": {"binding_name": "#three", "binding_name_override": "#text"}},
		{"array_name": "bindings", "operation": "remove", "where": {"binding_name": "#two"}}]}}`}
	s := open(t, &fixed{globals: map[string]any{"#one": "1", "#three": "3"}}, nil, above, below)
	quiet(t, s)
	if got := s.Root().Text("text"); got != "3" || len(s.Unknowns()) > 0 {
		t.Errorf("the text is %q, unknown %q", got, s.Unknowns())
	}
}

func TestVariables(t *testing.T) {
	s := open(t, nil, map[string]any{"$client": "$raw (1+"}, one(`
		"inner": {"type": "label", "text": "$text", "$text|default": "of the base", "localize": false},
		"deep@t.inner": {"$text|default": "of the one between"},
		"holder": {"type": "panel", "controls": [{"$name@$what": {}}], "$what|default": "t.inner", "$name|default": "named"},
		"main": {"type": "panel", "$size": ["10%", "$tall"], "$tall": 7, "controls": [
			{"plain@t.inner": {}},
			{"between@t.deep": {}},
			{"own@t.inner": {"$text": "own"}},
			{"around": {"type": "panel", "$text": "from around", "controls": [{"below@t.inner": {}}, {"over@t.inner": {"$text": "nearer"}}]}},
			{"client@t.inner": {"$text": "$client"}},
			{"sum@t.inner": {"$text": "('a' + $part)", "$part": "b"}},
			{"sized": {"type": "panel", "size": "$size"}},
			{"held@t.holder": {}},
			{"held2@t.holder": {"$what": "t.deep", "$name": "other"}},
			{"chosen@$which": {"$which|default": "t.inner"}},
			{"cond@t.inner": {"$wide": true, "variables": [{"requires": "$wide", "$text": "wide"}, {"requires": "(not $wide)", "$text": "narrow"}]}},
			{"cond2@t.inner": {"$wide": false, "variables": [{"requires": "$wide", "$text": "wide"}, {"requires": "(not $wide)", "$text": "narrow"}, {"requires": "($text = 'narrow')", "$text": "after"}]}}
		]}`))
	quiet(t, s)
	for name, want := range map[string]string{"plain": "of the base", "between": "of the one between", "own": "own", "below": "from around", "over": "nearer", "client": "$raw (1+", "sum": "ab",
		"named": "of the base", "other": "of the one between", "chosen": "of the base", "cond": "wide", "cond2": "after"} {
		if c := s.Find(name); c == nil || c.Text("text") != want {
			t.Errorf("%s: %v", name, c)
			if c != nil {
				t.Errorf("  has %q, not %q", c.Text("text"), want)
			}
		}
	}
	at(t, s, map[string]string{"sized": "90,46.5 20x7"})
}

// A default further in replaces one around it, and gives way to a real value.
func TestDefaultsWithinDefaults(t *testing.T) {
	s := open(t, nil, nil, one(`
		"label": {"type": "label", "text": "$text"},
		"layout": {"type": "panel", "$text|default": "outer", "controls": [{"first@t.label": {}}, {"line": {"type": "panel", "$text|default": "inner", "controls": [{"second@t.label": {}}]}}]},
		"main": {"type": "panel", "controls": [{"plain@t.layout": {}}, {"told@t.layout": {"$text": "told", "controls": [{"line": {"type": "panel", "$text|default": "inner", "controls": [{"third@t.label": {}}]}}]}}]}`))
	quiet(t, s)
	for name, want := range map[string]string{"first": "outer", "second": "inner", "third": "told"} {
		if got := s.Find(name).Text("text"); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
}

func TestNamesBelongToTheirFile(t *testing.T) {
	p := filePack{
		"ui/_ui_defs.json": `{"ui_defs": ["ui/t.json", "ui/u.json"]}`,
		"ui/t.json": `{"namespace": "t", "part": {"type": "panel", "size": [1, 1]}, "main": {"type": "panel", "controls": [
			{"of_u@u.holder": {}}, {"own_list@u.holder": {"controls": [{"inside@part": {}}]}}, {"of_t@part": {}}]}}`,
		"ui/u.json": `{"namespace": "u", "part": {"type": "panel", "size": [2, 2]}, "holder": {"type": "panel", "controls": [{"held@part": {}}]}}`,
	}
	s := open(t, nil, nil, p)
	quiet(t, s)
	at(t, s, map[string]string{"held": "99,49 2x2", "inside": "99,49 2x2", "of_t": "99.5,49.5 1x1"})
}

func TestGlobalBindings(t *testing.T) {
	m := &fixed{globals: map[string]any{"#title": "hello", "#shown": false, "#count": 3.}}
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [
		{"text": {"type": "label", "text": "#title", "bindings": [{"binding_name": "#title"}]}},
		{"other": {"type": "label", "text": "#text", "bindings": [{"binding_name": "#title", "binding_name_override": "#text"}]}},
		{"once": {"type": "label", "text": "#title", "bindings": [{"binding_name": "#title", "binding_condition": "once"}]}},
		{"hidden": {"type": "panel", "bindings": [{"binding_name": "#shown", "binding_name_override": "#visible"}]}},
		{"worked": {"type": "panel", "bindings": [{"binding_name": "(#count > 2)", "binding_name_override": "#visible"}]}},
		{"none": {"type": "panel", "bindings": [{"binding_type": "none", "binding_name": "#shown", "binding_name_override": "#visible"}]}},
		{"unknown": {"type": "label", "text": "#nothing", "bindings": [{"binding_name": "#nothing"}]}}
	]}`))
	m.globals["#title"] = "bye"
	s.Update(1, 200, 100)
	for name, want := range map[string]string{"text": "bye", "other": "bye", "once": "hello", "unknown": ""} {
		if got := s.Find(name).Text("text"); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	if got := outline(s.Root()); got != "main(text other once worked none unknown)" {
		t.Errorf("shown are %s", got)
	}
	if u := s.Unknowns(); len(u) != 1 || u[0] != "#nothing" {
		t.Errorf("unknown bindings %q", u)
	}
}

// The game's own file is the lowest pack. What it binds and this program has no
// value for stays hidden.
func TestBindingsWithoutAValue(t *testing.T) {
	below := one(`"main": {"type": "panel", "controls": [{"own": {"type": "panel", "bindings": [{"binding_name": "#of_the_game", "binding_name_override": "#visible"}]}}]}`)
	above := filePack{"ui/t.json": `{"main": {"modifications": [{"array_name": "controls", "operation": "insert_back", "value": {"typo": {"type": "panel", "bindings": [{"binding_name": "#of_teh_game", "binding_name_override": "#visible"}]}}}]}}`}
	s := open(t, nil, nil, above, below)
	if got := outline(s.Root()); got != "main(typo)" {
		t.Errorf("shown are %s", got)
	}
	if got := s.Strangers(); len(got) != 1 || got[0] != "#of_teh_game" {
		t.Errorf("unknown to the client are %q", got)
	}
}

func TestViewBindings(t *testing.T) {
	m := &fixed{globals: map[string]any{"#raw": "x0010y0020ihello"}}
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [
		{"data": {"type": "panel", "property_bag": {"#fixed": "bag"}, "bindings": [{"binding_name": "#raw"}]}},
		{"reader": {"type": "panel", "size": [40, 40], "controls": [
			{"word": {"type": "label", "text": "#text", "bindings": [
				{"binding_type": "view", "source_control_name": "data", "source_property_name": "(#raw - ('%.11s' * #raw))", "target_property_name": "#text"},
				{"binding_type": "view", "source_property_name": "(not (#text = ''))", "target_property_name": "#visible"}]}},
			{"fixed": {"type": "label", "text": "#text", "bindings": [{"binding_type": "view", "source_control_name": "data", "source_property_name": "#fixed", "target_property_name": "#text"}]}},
			{"follows": {"type": "panel", "bindings": [{"binding_type": "view", "source_control_name": "gone", "source_property_name": "#visible", "target_property_name": "#visible"}]}},
			{"gone": {"type": "panel", "visible": false}}
		]}},
		{"near": {"type": "panel", "controls": [{"data": {"type": "panel", "property_bag": {"#fixed": "nearer"}}},
			{"fixed2": {"type": "label", "text": "#text", "bindings": [{"binding_type": "view", "source_control_name": "data", "source_property_name": "#fixed", "target_property_name": "#text"}]}}]}}
	]}`))
	quiet(t, s)
	for name, want := range map[string]string{"word": "hello", "fixed": "bag", "fixed2": "nearer"} {
		if got := s.Find(name).Text("text"); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	if s.Find("follows").seen() {
		t.Error("the visibility of another control was not taken over")
	}
}

// A title that stays after the client's own is gone: a hidden panel takes it
// over only when it changes its visibility.
func TestAKeptText(t *testing.T) {
	m := &fixed{globals: map[string]any{"#title": "keep:one"}}
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [
		{"keeper": {"type": "panel", "bindings": [
			{"binding_name": "#title"},
			{"binding_name": "#title", "binding_name_override": "#kept", "binding_condition": "visibility_changed"},
			{"binding_type": "view", "source_property_name": "(not (#title = #kept) and not ((#title - 'keep:') = #title))", "target_property_name": "#visible"}]}},
		{"shows": {"type": "label", "text": "#text", "bindings": [
			{"binding_type": "view", "source_control_name": "keeper", "source_property_name": "(#kept - 'keep:')", "target_property_name": "#text"}]}}
	]}`))
	said := func() string { return s.Find("shows").Text("text") }
	if said() != "one" {
		t.Fatalf("shows %q", said())
	}
	for i, step := range [][2]string{{"", "one"}, {"other", "one"}, {"keep:two", "two"}, {"", "two"}} {
		m.globals["#title"] = step[0]
		s.Update(float64(i+1), 200, 100)
		if said() != step[1] {
			t.Errorf("after %q it shows %q, not %q", step[0], said(), step[1])
		}
	}
}

func TestCollectionsAndFactories(t *testing.T) {
	m := &fixed{
		globals: map[string]any{"#kinds": []any{"button", "label", "odd", "button"}, "#many": 2.},
		items:   map[string][]map[string]any{"things": {{"#name": "first"}, {"#name": "second"}, {"#name": "third"}, {"#name": "fourth"}}},
		products: map[string][]Product{
			"messages": {{Key: "1", Vars: map[string]any{"$said": "$hi"}}, {Key: "2", ID: "loud", Vars: map[string]any{"$said": "ho"}}, {Key: "3", Vars: map[string]any{"$said": "he"}}}},
	}
	s := open(t, m, nil, one(`
		"entry": {"type": "label", "text": "#name", "bindings": [{"binding_type": "collection", "binding_collection_name": "things", "binding_name": "#name"}, {"binding_type": "collection_details", "binding_collection_name": "things"}]},
		"big@t.entry": {"$is": "big"},
		"message": {"type": "label", "text": "$said"},
		"shout@t.message": {"text": "($said + '!')"},
		"main": {"type": "panel", "controls": [
			{"list": {"type": "stack_panel", "collection_name": "things", "factory": {"name": "buttons", "control_ids": {"button": "@t.big", "label": "small@t.entry"}},
				"bindings": [{"binding_name": "#kinds", "binding_name_override": "#collection_length"}]}},
			{"counted": {"type": "stack_panel", "collection_name": "things", "factory": {"name": "c", "control_name": "t.entry"}, "bindings": [{"binding_name": "#many", "binding_name_override": "#collection_length"}]}},
			{"chat": {"type": "stack_panel", "factory": {"name": "messages", "control_name": "t.message", "control_ids": {"loud": "shout@t.shout"}, "max_children_size": 2}}},
			{"fixed": {"type": "panel", "collection_name": "things", "controls": [{"third@t.entry": {"collection_index": 2}}]}}
		]}`))
	if got := outline(s.Root()); got != "main(list(big small big) counted(entry entry) chat(shout message) fixed(third))" {
		t.Errorf("made were %s", got)
	}
	var said []string
	s.All(func(c *Control) {
		if c.Type == "label" {
			said = append(said, c.Text("text"))
		}
	})
	if got := strings.Join(said, " "); got != "first second fourth first second ho! he third" {
		t.Errorf("they say %s", got)
	}
	if p := s.Problems(); len(p) != 1 || !strings.Contains(p[0], `"odd"`) {
		t.Errorf("problems %q", p)
	}
	if c := s.Find("third"); c.Index("things") != 2 {
		t.Error("the index of a control is lost")
	}
	// What stays keeps its control, and with it what was worked out.
	before := s.Find("message")
	m.products["messages"] = append(m.products["messages"][2:], Product{Key: "4", Vars: map[string]any{"$said": "$not"}})
	s.Update(1, 200, 100)
	if s.Find("message") != before {
		t.Error("a message that stayed was made again")
	}
	if got := s.Find("chat").Children[1].Text("text"); got != "$not" {
		t.Errorf("a given text became %q", got)
	}
	if s.count != s.Root().total() {
		t.Errorf("%d controls are counted, and %d are there", s.count, s.Root().total())
	}
}

// What the client gives to a control that a factory makes is there for all that
// is in it. A property bag in the files is only for the control that has it.
func TestWhatAFactoryGives(t *testing.T) {
	m := &fixed{products: map[string][]Product{"forms": {{Key: "1", Bag: map[string]any{"#title": "given"}}}}}
	s := open(t, m, nil, one(`
		"form": {"type": "panel", "property_bag": {"#own": "own"}, "controls": [{"deep": {"type": "panel", "controls": [
			{"title": {"type": "label", "text": "#title"}},
			{"copy": {"type": "label", "text": "#text", "bindings": [{"binding_type": "view", "source_property_name": "(#title + '!')", "target_property_name": "#text"}]}},
			{"own": {"type": "label", "text": "#own"}}]}}]},
		"main": {"type": "panel", "factory": {"name": "forms", "control_name": "t.form"}}`))
	for name, want := range map[string]string{"title": "given", "copy": "given!", "own": ""} {
		if got := s.Find(name).Text("text"); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	m.products["forms"][0].Bag = map[string]any{"#title": "changed"}
	s.Update(1, 200, 100)
	if got := s.Find("title").Text("text"); got != "changed" {
		t.Errorf("after a change it says %q", got)
	}
}

// A value in a property bag can be a variable, also one that the client gives,
// and the bag a variable as a whole.
func TestVariablesInAPropertyBag(t *testing.T) {
	long := strings.Repeat("x", 111) + "#rest"
	s := open(t, nil, map[string]any{"$title": long}, one(`
		"rest": {"type": "label", "text": "#text", "bindings": [{"binding_type": "view", "source_property_name": "(#own - ('%.111s' * #own))", "target_property_name": "#text"}]},
		"main": {"type": "panel", "$word": "word", "$bag": {"#own": "$title", "#list": ["$word", 2]}, "controls": [
			{"given@t.rest": {"property_bag": {"#own": "$title"}}},
			{"whole@t.rest": {"property_bag": "$bag"}},
			{"short@t.rest": {"property_bag": {"#own": "$word"}}},
			{"direct": {"type": "label", "text": "#own", "property_bag": {"#own": "$title"}}},
			{"file": {"type": "label", "text": "#own", "property_bag": {"#own": "$word"}}},
			{"sum": {"type": "label", "text": "#own", "property_bag": {"#own": "($word + '!')"}}},
			{"name": {"type": "label", "text": "#own", "property_bag": {"#own": "#else"}}}]}`))
	for name, want := range map[string]string{"given": "#rest", "whole": "#rest", "short": "", "direct": long, "file": "word", "sum": "word!", "name": "#else"} {
		if got := s.Find(name).Text("text"); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	if got := s.Find("whole").Prop("list"); !sameValue(got, []any{"word", 2.}) {
		t.Errorf("the list is %v", got)
	}
	quiet(t, s)
}

func TestLengths(t *testing.T) {
	s := open(t, nil, nil, one(`
		"p": {"type": "panel", "anchor_from": "top_left", "anchor_to": "top_left"},
		"main": {"type": "panel", "controls": [
			{"pixels@t.p": {"size": [12, "13px"]}},
			{"share@t.p": {"size": ["50%", "25% + 3px"]}},
			{"less@t.p": {"size": ["100% - 20px", "100%-10px-5px"]}},
			{"square@t.p": {"size": ["50%", "100%x"]}},
			{"square2@t.p": {"size": ["200%y + 1px", 30]}},
			{"sum@t.p": {"size": ["100%c + 2px", "100%c"], "controls": [{"x@t.p": {"size": [10, 4]}}, {"y@t.p": {"size": [20, 6]}}, {"z@t.p": {"size": [50, 50], "visible": false}}]}},
			{"most@t.p": {"size": ["100%cm", "100%cm + 1px"], "controls": [{"m@t.p": {"size": [10, 4]}}, {"n@t.p": {"size": [20, 6]}}, {"o@t.p": {"size": ["100%", "100%"]}}]}},
			{"pair@t.p": {"size": [100, 20], "controls": [{"left@t.p": {"size": ["100%sm", 5]}}, {"right@t.p": {"size": [33, 5]}}]}},
			{"limits@t.p": {"size": [5, "100%"], "min_size": [20, 5], "max_size": [30, "50%"]}},
			{"text@t.p": {"type": "label", "text": "abcd"}},
			{"both@t.p": {"type": "label", "text": "abcd", "size": ["default", 4]}},
			{"narrow@t.p": {"type": "label", "text": "abcd", "max_size": [15, "default"]}},
			{"empty@t.p": {}},
			{"filled@t.p": {"size": ["fill", 3]}},
			{"wrapped@t.p": {"size": ["100%c + 10px", "100%c + 10px"], "controls": [{"inner@t.p": {"type": "label", "text": "abc", "max_size": ["100%", "default"]}}]}},
			{"tall@t.p": {"size": ["30%", "100%c + 1px"], "controls": [{"between@t.p": {"size": ["100%", "100%c"], "controls": [{"lines@t.p": {"type": "label", "text": "0123456789abcdefghij", "size": ["100% - 10px", "default"]}}]}}]}}
		]}`))
	quiet(t, s)
	at(t, s, map[string]string{
		"pixels": "0,0 12x13", "share": "0,0 100x28", "less": "0,0 180x85", "square": "0,0 100x100", "square2": "0,0 61x30", "sum": "0,0 32x10", "most": "0,0 20x7", "o": "0,0 20x7",
		"left": "0,0 33x5", "limits": "0,0 20x50", "text": "0,0 20x10", "both": "0,0 20x4", "narrow": "0,0 15x20", "empty": "0,0 200x100", "filled": "0,0 200x3", "wrapped": "0,0 25x20", "inner": "0,0 15x10", "tall": "0,0 60x21", "lines": "0,0 50x20",
	})
}

func TestAnchorsAndOffsets(t *testing.T) {
	var controls []string
	want := map[string]string{}
	for name, place := range map[string]string{"top_left": "0,0", "top_middle": "95,0", "top_right": "190,0", "left_middle": "0,45", "center": "95,45", "right_middle": "190,45", "bottom_left": "0,90", "bottom_middle": "95,90", "bottom_right": "190,90"} {
		controls = append(controls, fmt.Sprintf(`{"%s": {"type": "panel", "size": [10, 10], "anchor_from": "%s", "anchor_to": "%s"}}`, name, name, name))
		want[name] = place + " 10x10"
	}
	controls = append(controls,
		`{"across": {"type": "panel", "size": [10, 10], "anchor_from": "top_right", "anchor_to": "bottom_left", "offset": [3, "10% + 1px"]}}`,
		`{"own": {"type": "panel", "size": [10, 20], "offset": ["100%x", "-50%y"]}}`,
		`{"unnamed": {"type": "panel", "size": [10, 10]}}`)
	want["across"], want["own"], want["unnamed"] = "203,1 10x10", "105,30 10x20", "95,45 10x10"
	s := open(t, nil, nil, one(`"main": {"type": "panel", "controls": [`+strings.Join(controls, ",")+`]}`))
	quiet(t, s)
	at(t, s, want)
}

// A bound offset and size are shares of the parent, so in a parent without a
// size they do nothing.
func TestAnchoredOffsets(t *testing.T) {
	m := &fixed{globals: map[string]any{"#x": .25, "#y": .5, "#px": 40.}}
	part := `{"type": "panel", "size": [10, 10], "anchor_from": "top_left", "anchor_to": "top_left", "use_anchored_offset": true, "bindings": [
		{"binding_name": "#x", "binding_name_override": "#anchored_offset_value_x"}, {"binding_name": "#y", "binding_name_override": "#anchored_offset_value_y"}]}`
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [
		{"inside": `+part+`},
		{"point": {"type": "panel", "size": [0, 0], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"stays": `+part+`}]}},
		{"off": `+strings.Replace(part, `"use_anchored_offset": true`, `"use_anchored_offset": false`, 1)+`},
		{"pixels": `+strings.ReplaceAll(part, `"#x"`, `"#px"`)+`},
		{"sized": {"type": "panel", "size": [10, 10], "use_anchored_offset": true, "anchor_from": "top_left", "anchor_to": "top_left", "bindings": [{"binding_name": "#x", "binding_name_override": "#size_binding_x"}, {"binding_name": "#y", "binding_name_override": "#size_binding_y"}]}}
	]}`))
	quiet(t, s)
	at(t, s, map[string]string{"inside": "50,50 10x10", "stays": "0,0 10x10", "off": "0,0 10x10", "pixels": "8000,50 10x10", "sized": "0,0 50x50"})
}

func TestStacks(t *testing.T) {
	s := open(t, nil, nil, one(`
		"p": {"type": "panel", "size": [10, 10]},
		"main": {"type": "panel", "controls": [
			{"down": {"type": "stack_panel", "size": [50, 100], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"d1@t.p": {}}, {"d2@t.p": {"visible": false}}, {"d3@t.p": {"offset": [1, 2]}}, {"rest": {"type": "panel", "size": ["100%", "fill"]}}, {"d4@t.p": {}}]}},
			{"side": {"type": "stack_panel", "orientation": "horizontal", "size": [100, 20], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [
				{"f1": {"type": "panel", "size": ["fill", "100%"]}}, {"s1@t.p": {}}, {"f2": {"type": "panel", "size": ["fill", 5]}}]}},
			{"grown": {"type": "stack_panel", "size": ["100%cm", "100%c"], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"g1": {"type": "panel", "size": [30, 7]}}, {"g2": {"type": "panel", "size": ["100%", 8]}}]}},
			{"middle": {"type": "stack_panel", "use_child_anchors": true, "size": [50, 40], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"m1@t.p": {}}, {"m2@t.p": {"anchor_from": "top_right", "anchor_to": "top_right"}}]}},
			{"open": {"type": "stack_panel", "size": [40, "default"], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"o1@t.p": {}}, {"o2@t.p": {}}]}}
		]}`))
	quiet(t, s)
	at(t, s, map[string]string{
		"d1": "0,0 10x10", "d3": "1,12 10x10", "rest": "0,20 50x70", "d4": "0,90 10x10",
		"f1": "0,0 45x20", "s1": "45,0 10x10", "f2": "55,0 45x5",
		"grown": "0,0 30x15", "g2": "0,7 30x8", "m1": "20,0 10x10", "m2": "40,10 10x10", "open": "0,0 40x20",
	})
}

func TestGrids(t *testing.T) {
	m := &fixed{globals: map[string]any{"#cells": []any{3., 2.}, "#many": 5.}, items: map[string][]map[string]any{"cells": {{"#n": "a"}, {"#n": "b"}, {"#n": "c"}, {"#n": "d"}, {"#n": "e"}, {"#n": "f"}}}}
	s := open(t, m, nil, one(`
		"cell": {"type": "label", "text": "#n", "size": [20, 10], "bindings": [{"binding_type": "collection", "binding_collection_name": "cells", "binding_name": "#n"}]},
		"grid": {"type": "grid", "anchor_from": "top_left", "anchor_to": "top_left", "size": ["100%c", "100%c"], "collection_name": "cells", "grid_item_template": "t.cell"},
		"main": {"type": "panel", "controls": [
			{"fixed@t.grid": {"grid_dimensions": [2, 2]}},
			{"bound@t.grid": {"grid_dimension_binding": "#cells", "bindings": [{"binding_name": "#cells"}]}},
			{"down@t.grid": {"grid_dimensions": [2, 3], "grid_fill_direction": "vertical"}},
			{"flows@t.grid": {"size": [70, "100%c"], "grid_rescaling_type": "horizontal", "grid_fill_direction": "horizontal", "bindings": [{"binding_name": "#many", "binding_name_override": "#maximum_grid_items"}]}},
			{"placed": {"type": "grid", "grid_dimensions": [3, 1], "anchor_from": "top_left", "anchor_to": "top_left", "size": [60, 10], "controls": [{"q@t.cell": {"grid_position": [0, 2], "text": "q", "bindings": []}}, {"r@t.cell": {"grid_position": [0, 0], "text": "r", "bindings": []}}]}}
		]}`))
	quiet(t, s)
	places := func(name string) string {
		var out []string
		for _, c := range s.Find(name).Children {
			out = append(out, fmt.Sprintf("%s:%g,%g", c.Text("text"), c.Box().X, c.Box().Y))
		}
		return strings.Join(out, " ")
	}
	for name, want := range map[string]string{
		"fixed": "a:0,0 b:20,0 c:0,10 d:20,10", "bound": "a:0,0 b:20,0 c:40,0 d:0,10 e:20,10 f:40,10", "down": "a:0,0 b:0,10 c:0,20 d:20,0 e:20,10 f:20,20",
		"flows": "a:0,0 b:20,0 c:40,0 d:0,10 e:20,10", "placed": "q:40,0 r:0,0",
	} {
		if got := places(name); got != want {
			t.Errorf("%s has %s, not %s", name, got, want)
		}
	}
	at(t, s, map[string]string{"fixed": "0,0 40x20", "bound": "0,0 60x20", "flows": "0,0 70x20"})
}

func TestScrolling(t *testing.T) {
	s := open(t, nil, nil, one(`"main": {"type": "panel", "controls": [{"view": {"type": "scroll_view", "size": [100, 50], "anchor_from": "top_left", "anchor_to": "top_left",
		"scroll_view_port": "port", "scroll_content": "content", "scrollbar_track": "track", "scrollbar_box": "knob", "controls": [
			{"port": {"type": "panel", "size": ["100%", "100%"], "clips_children": true, "controls": [{"content": {"type": "stack_panel", "size": ["100%", "100%c"], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [
				{"first": {"type": "image", "size": [10, 80]}}, {"last": {"type": "image", "size": [10, 20]}}]}}]}},
			{"track": {"type": "panel", "size": [6, "100%"], "anchor_from": "top_right", "anchor_to": "top_right", "controls": [{"knob": {"type": "scrollbar_box", "size": ["100%", 1], "anchor_from": "top_left", "anchor_to": "top_left", "controls": [{"handle": {"type": "panel", "size": ["50%", "100%"]}}]}}]}}
	]}}]}`))
	quiet(t, s)
	at(t, s, map[string]string{"first": "0,0 10x80", "last": "0,80 10x20", "knob": "94,0 6x25", "handle": "95.5,0 3x25"})
	if !s.Scroll(5, 5, 30) {
		t.Error("nothing scrolled")
	}
	at(t, s, map[string]string{"first": "0,-30 10x80", "last": "0,50 10x20", "knob": "94,15 6x25"})
	s.Scroll(5, 5, 1000)
	at(t, s, map[string]string{"last": "0,30 10x20", "knob": "94,25 6x25"})
	if s.Scroll(5, 5, 1) || s.Scroll(150, 5, -1) {
		t.Error("it scrolled past the end, or from outside")
	}
	for _, item := range s.Items() {
		if item.Clip.String() != "0,0 100x50" {
			t.Errorf("%s is cut to %v", item.Name, item.Clip)
		}
	}
}

func TestSliders(t *testing.T) {
	m := &fixed{globals: map[string]any{"#value": .25}}
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [{"slider": {"type": "slider", "size": [100, 10], "anchor_from": "top_left", "anchor_to": "top_left",
		"slider_box_control": "knob", "progress_control": "done", "bindings": [{"binding_name": "#value", "binding_name_override": "#slider_value"}], "controls": [
			{"knob": {"type": "slider_box", "size": [10, 16]}}, {"bar": {"type": "panel", "controls": [{"done": {"type": "image", "anchor_from": "top_left", "anchor_to": "top_left"}}]}}]}}]}`))
	quiet(t, s)
	at(t, s, map[string]string{"knob": "20,-3 10x16", "done": "0,0 25x10"})
}

func TestWhatIsDrawn(t *testing.T) {
	s := open(t, nil, nil, one(`"main": {"type": "panel", "alpha": 0.5, "propagate_alpha": true, "controls": [
		{"high": {"type": "image", "layer": 3}},
		{"group": {"type": "panel", "layer": 1, "size": [20, 20], "clips_children": true, "controls": [
			{"in_group": {"type": "image", "layer": 1, "size": [100, 10], "alpha": 0.5}},
			{"free": {"type": "image", "layer": 1, "size": [100, 10], "allow_clipping": false}}]}},
		{"low": {"type": "label", "text": "x"}},
		{"nothing": {"type": "panel", "layer": 9}},
		{"gone": {"type": "image", "visible": false}}
	]}`))
	quiet(t, s)
	var got []string
	for _, item := range s.Items() {
		got = append(got, fmt.Sprintf("%s@%d a%g %v", item.Name, item.Layer, item.Alpha, item.Clip))
	}
	if want := "low@0 a0.5 0,0 200x100; in_group@2 a0.25 90,40 20x20; free@2 a0.5 0,0 200x100; high@3 a0.5 0,0 200x100"; strings.Join(got, "; ") != want {
		t.Errorf("drawn are %s", strings.Join(got, "; "))
	}
}

func TestButtons(t *testing.T) {
	m := &fixed{globals: map[string]any{"#on": true}}
	s := open(t, m, nil, one(`
		"button": {"type": "button", "size": [20, 10], "anchor_from": "top_left", "anchor_to": "top_left", "default_control": "default", "hover_control": "hover", "pressed_control": "hover", "locked_control": "locked",
			"button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "$pressed", "mapping_type": "pressed"}],
			"controls": [{"default": {"type": "image"}}, {"hover": {"type": "image"}}, {"locked": {"type": "image"}}]},
		"main": {"type": "panel", "controls": [
			{"one@t.button": {"$pressed": "button.one"}},
			{"two@t.button": {"$pressed": "button.two", "layer": 2, "offset": [10, 0]}},
			{"off@t.button": {"$pressed": "button.off", "enabled": false, "offset": [100, 0]}},
			{"toggle": {"type": "toggle", "size": [10, 10], "checked_control": "yes", "unchecked_control": "no", "controls": [{"yes": {"type": "image"}}, {"no": {"type": "image"}}], "bindings": [{"binding_name": "#on", "binding_name_override": "#toggle_state"}]}}
		]}`))
	quiet(t, s)
	if got := outline(s.Root()); got != "main(one(default) two(default) off(locked) toggle(yes))" {
		t.Errorf("shown are %s", got)
	}
	s.Point(15, 5)
	s.Update(1, 200, 100)
	if got := outline(s.Root()); got != "main(one(default) two(hover) off(locked) toggle(yes))" {
		t.Errorf("with the cursor on the upper one: %s", got)
	}
	if id, ok := s.Hovered().Button("button.menu_select"); !ok || id != "button.two" {
		t.Errorf("a click means %q", id)
	}
	s.Point(5, 5)
	if s.Hovered().Name != "one" {
		t.Errorf("the cursor is on %s", s.Hovered().Name)
	}
	if s.Point(150, 90); s.Hovered() != nil {
		t.Error("the cursor is on something")
	}
}

func TestAnimations(t *testing.T) {
	p := one(`
		"fade": {"anim_type": "alpha", "duration": 2, "from": 1, "to": 0, "easing": "linear", "destroy_at_end": "main"},
		"stay": {"anim_type": "wait", "duration": 3, "next": "@t.fade"},
		"in": {"anim_type": "alpha", "duration": 1, "from": 0, "to": 1, "next": "@t.stay"},
		"slide": {"anim_type": "offset", "duration": 2, "from": [0, 0], "to": [10, "20"], "easing": "linear"},
		"opens": {"anim_type": "alpha", "duration": 1, "from": 0, "to": 1, "play_event": "screen.entrance_push"},
		"main": {"type": "panel", "controls": [
			{"title": {"type": "image", "alpha": "@t.in"}},
			{"moving": {"type": "image", "size": [10, 10], "anchor_from": "top_left", "anchor_to": "top_left", "anims": ["@t.slide"]}},
			{"screen": {"type": "image", "anims": ["@t.opens"]}}]}`)
	s := open(t, nil, nil, p)
	for _, step := range []struct {
		now, alpha float64
		gone       bool
	}{{0, 0, false}, {.5, .5, false}, {1, 1, false}, {3.9, 1, false}, {5, .5, false}, {6, 0, true}} {
		s.Update(step.now, 200, 100)
		if got := s.Find("title").Number("alpha", 1); math.Abs(got-step.alpha) > 1e-6 {
			t.Errorf("after %g s the title has the alpha %g, not %g", step.now, got, step.alpha)
		}
		if got := !s.Root().seen(); got != step.gone {
			t.Errorf("after %g s gone is %v", step.now, got)
		}
		if got := s.Find("screen").Number("alpha", 1); got != 1 {
			t.Errorf("the screen itself has the alpha %g", got)
		}
	}
	quiet(t, s)
	for _, tc := range []struct {
		name string
		t, v float64
	}{{"linear", .25, .25}, {"in_quad", .5, .25}, {"out_quad", .5, .75}, {"in_out_quad", .25, .125}, {"in_cubic", .5, .125}, {"out_expo", 1, 1}, {"in_sine", 0, 0}, {"", .3, .3}} {
		if got := ease(tc.name, tc.t); math.Abs(got-tc.v) > 1e-6 {
			t.Errorf("%s at %g is %g, not %g", tc.name, tc.t, got, tc.v)
		}
	}
}

// What a factory made a while ago is that far into its animations, with all that
// is in it.
func TestAnimationsOfWhatWasMadeBefore(t *testing.T) {
	m := &fixed{products: map[string][]Product{"titles": {{Key: "1", Since: 8}}}}
	l := Load([]Pack{one(`"fade": {"anim_type": "alpha", "duration": 4, "from": 0, "to": 1},
		"title": {"type": "panel", "controls": [{"back": {"type": "image", "alpha": "@t.fade"}}]},
		"main": {"type": "panel", "factory": {"name": "titles", "control_name": "t.title"}}`)})
	s, err := l.Open("t.main", nil, m, square{})
	if err != nil {
		t.Fatal(err)
	}
	s.Update(10, 200, 100)
	if got := s.Find("back").Number("alpha", 9); got != .5 {
		t.Errorf("the alpha is %g", got)
	}
}

func TestValuesOfTheWrongType(t *testing.T) {
	m := &fixed{globals: map[string]any{"#number": 3., "#text": "yes", "#flag": true}}
	s := open(t, m, nil, one(`"main": {"type": "panel", "controls": [
		{"a": {"type": "label", "text": "#text", "bindings": [{"binding_name": "#number", "binding_name_override": "#text"}]}},
		{"b": {"type": "panel", "bindings": [{"binding_name": "#text", "binding_name_override": "#visible"}]}},
		{"c": {"type": "panel", "bindings": [{"binding_name": "#flag", "binding_name_override": "#visible"}]}}]}`))
	got := s.Mismatches()
	if len(got) != 2 || got[0].Control != "main/a" || got[0].Wants != "text" || got[0].Got != "number" || got[1].Property != "#visible" || got[1].Got != "text" || got[1].Source != "#text" {
		t.Errorf("found %+v", got)
	}
}

// Whatever a server sends, the screen stays within bounds.
func TestHostileScreens(t *testing.T) {
	var lists, sums strings.Builder
	for i := range 30 {
		fmt.Fprintf(&lists, `"$a%d": ["$a%d", "$a%d"], `, i, i+1, i+1)
		fmt.Fprintf(&sums, `"$a%d": "($a%d + $a%d)", `, i, i+1, i+1)
	}
	joined := "(#a" + strings.Repeat(" + #a", 2000) + ")"
	deep := strings.Repeat(`{"type":"panel","controls":[{"x":`, 400) + `{}` + strings.Repeat(`}]}`, 400)
	for name, body := range map[string]string{
		"a ring of bases":       `"main@t.b": {}, "b@t.main": {}`,
		"its own child":         `"main": {"type": "panel", "controls": [{"a@t.main": {}}, {"b@t.main": {}}]}`,
		"variables in a ring":   `"main": {"type": "label", "$a": "$b", "$b": "$a", "text": "$a", "size": ["$a", "($b + $a)"]}`,
		"sizes in a ring":       `"main": {"type": "panel", "size": ["100%c", "100%x"], "controls": [{"a": {"type": "panel", "size": ["100%sm", "100%sm"]}}, {"b": {"type": "panel", "size": ["100%y", "100%"]}}, {"c": {"type": "panel", "size": ["fill", "100%sm"]}}]}`,
		"bindings in a ring":    `"main": {"type": "panel", "controls": [{"a": {"type": "panel", "bindings": [{"binding_type": "view", "source_control_name": "b", "source_property_name": "(not #visible)", "target_property_name": "#visible"}]}}, {"b": {"type": "panel", "bindings": [{"binding_type": "view", "source_control_name": "a", "source_property_name": "#visible", "target_property_name": "#visible"}]}}]}`,
		"a text that grows":     `"main": {"type": "label", "bindings": [{"binding_type": "view", "source_property_name": "(#a + 'xxxxxxxxxxxxxxxxxxxxxx' + #a)", "target_property_name": "#a"}]}`,
		"a huge grid":           `"main": {"type": "grid", "grid_dimensions": [100000, 100000], "grid_item_template": "t.c"}, "c": {"type": "panel"}`,
		"a grid of itself":      `"main": {"type": "grid", "grid_dimensions": [3, 3], "grid_item_template": "t.main"}`,
		"a factory of itself":   `"main": {"type": "panel", "factory": {"name": "f", "control_name": "t.main"}, "property_bag": {"#collection_length": 9}}`,
		"odd values":            `"main": {"type": 3, "size": [[], {}], "controls": {"a": 1}, "bindings": [1, "x", {"binding_type": 4}], "variables": [7], "anims": ["@t.main", 3], "factory": [], "layer": "x", "$": 1, "|default": 2, "offset": "1e999px"}`,
		"an endless animation":  `"a": {"anim_type": "alpha", "duration": 0, "next": "@t.b"}, "b": {"anim_type": "alpha", "duration": 0, "next": "@t.a"}, "main": {"type": "image", "alpha": "@t.a"}`,
		"controls nested deep":  `"main": ` + deep,
		"a list as a reference": `"main": {"type": "panel", "$b": ["x"], "controls": [{"a@$b": {}}, {"c@$c": {}}, {"@": {}}, {"": {}}, "x", 3, null]}`,
		"names of no length":    `"main": {"type": "panel", "": 1, "property_bag": {"": 1}, "variables": [{"requires": true, "": 1}], "controls": [{"@": {"": 2}}, {"a@t.": {}}, {"b@.x": {}}], "bindings": [{"": "", "binding_name": ""}]}`,
		"lists of lists":        `"main": {"type": "label", ` + lists.String() + `"$a30": "x", "text": "$a0", "controls": [{"a": {"type": "label", "text": "$a1"}}]}`,
		"sums of sums":          `"main": {"type": "label", ` + sums.String() + `"$a30": "x", "text": "$a0"}`,
		"sums of bindings":      `"main": {"type": "label", ` + sums.String() + `"$a30": "#a", "property_bag": {"#a": "x"}, "text": "$a0"}`,
		"texts joined often":    `"main": {"type": "grid", "grid_dimensions": [20, 20], "grid_item_template": "t.c"}, "c": {"type": "label", "property_bag": {"#a": "` + strings.Repeat("x", 60000) + `"}, "bindings": [{"binding_type": "view", "source_property_name": "` + joined + `", "target_property_name": "#b"}]}`,
		"objects as values":     `"main": {"type": "panel", "property_bag": {"#a": {"x": [1]}, "#b": [{"x": 1}]}, "bindings": [{"binding_type": "view", "source_property_name": "#a", "target_property_name": "#c"}, {"binding_type": "view", "source_property_name": "#b", "target_property_name": "#d"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			l := Load([]Pack{one(body)})
			s, err := l.Open("t.main", nil, &fixed{}, square{})
			if err != nil {
				return
			}
			start := time.Now()
			for i := range 3 {
				s.Update(float64(i), 200, 100)
				s.Point(100, 50)
				s.Scroll(100, 50, 5)
				s.Items()
			}
			if took := time.Since(start); took > 15*time.Second {
				t.Errorf("three updates took %v", took)
			}
			if s.count > maxControls || s.count != s.Root().total() {
				t.Errorf("%d controls are counted, and %d are there", s.count, s.Root().total())
			}
		})
	}
}
