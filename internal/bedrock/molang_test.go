package bedrock

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

type fakeHost struct {
	queries map[string]float64
	props   map[string]value
}

func (h fakeHost) query(name string, args []value) value {
	if name == "property" {
		return h.props[args[0].s]
	}
	return num(h.queries[name])
}
func (h fakeHost) resource(kind, name string) value { return text(kind + ":" + name) }
func (h fakeHost) array(name string, index value) value {
	return text(fmt.Sprintf("%s[%d]", name, int(index.n)))
}

func eval(t *testing.T, src string, s *scope) value {
	t.Helper()
	m, err := parseMolang(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return m.eval(s)
}

func TestMolangKnownResults(t *testing.T) {
	host := fakeHost{queries: map[string]float64{"anim_time": 1.5, "life_time": 3, "variant": 2, "time_of_day": .25}, props: map[string]value{"labtest:phase": num(1)}}
	cases := map[string]float64{
		"1 + 2 * 3":                       7,
		"(1 + 2) * 3":                     9,
		"-2 * -3":                         6,
		"10 / 4":                          2.5,
		"1 / 0":                           0,
		"7 - 2 - 1":                       4,
		"2 < 3":                           1,
		"3 <= 2":                          0,
		"2 == 2.0":                        1,
		"2 != 2":                          0,
		"1 && 0":                          0,
		"0 || 2":                          1,
		"!0":                              1,
		"!(1 > 0) || 2 >= 2":              1,
		"1 ? 4 : 5":                       4,
		"0 ? 4 : 5":                       5,
		"0 ? 4":                           0,
		"1 > 0 ? 2 > 1 ? 7 : 8 : 9":       7,
		"math.sin(90)":                    1,
		"math.cos(180)":                   -1,
		"math.atan2(1, 1)":                45,
		"math.asin(1)":                    90,
		"math.abs(-3)":                    3,
		"math.clamp(5, 0, 2)":             2,
		"math.lerp(0, 10, 0.25)":          2.5,
		"math.lerprotate(350, 10, 0.5)":   360,
		"math.min(2, 3) + math.max(2, 3)": 5,
		"math.floor(-1.5) + math.ceil(1.2) + math.round(2.5) + math.trunc(-1.7)": 2,
		"math.mod(7, 3)":                   1,
		"math.pow(2, 10)":                  1024,
		"math.sqrt(16)":                    4,
		"math.hermite_blend(0.5)":          .5,
		"math.pi > 3.14":                   1,
		"math.min_angle(270)":              -90,
		"query.anim_time * 2":              3,
		"q.anim_time + Query.Life_Time":    4.5,
		"q.variant == 2":                   1,
		"q.time_of_day * 4":                1,
		"q.property('labtest:phase') == 1": 1,
		"'a' == 'a'":                       1,
		"'a' == 'b'":                       0,
		"v.unset ?? 6":                     6,
	}
	for src, want := range cases {
		s := &scope{host: host, variables: map[string]value{}}
		if got := eval(t, src, s).n; math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
	if got := eval(t, "Texture.default", &scope{host: host}); got.s != "texture:default" {
		t.Error(got)
	}
	if got := eval(t, "Array.skin[q.variant == 2 ? 1 : 0]", &scope{host: host}); got.s != "skin[1]" {
		t.Error(got)
	}
}

func TestMolangStatementsVariablesAndTemps(t *testing.T) {
	vars := map[string]value{}
	s := &scope{variables: vars}
	got := eval(t, "t.a = 2; temp.b = t.a * 3; v.total = t.b + 1; return v.total * 10;", s)
	if got.n != 70 || vars["total"].n != 7 {
		t.Fatal(got, vars)
	}
	if _, leaked := vars["a"]; leaked {
		t.Fatal("temporary stored as a variable")
	}
	// Temporaries do not survive to the next execution.
	if got := eval(t, "return t.b ?? 42;", s); got.n != 42 {
		t.Fatal("temporary leaked between executions", got)
	}
	if got := eval(t, "variable.total = variable.total + 1; return v.total;", s); got.n != 8 {
		t.Fatal(got)
	}
	if got := eval(t, "{ v.x = 1; v.y = 2; }; return v.x + v.y;", s); got.n != 3 {
		t.Fatal(got)
	}
}

func TestMolangActorIsolationAndDeterminism(t *testing.T) {
	m := mustMolang("v.count = v.count + 1; return v.count + math.random(0, 1);")
	a := &scope{variables: map[string]value{}, rng: rand.New(rand.NewPCG(7, 1))}
	b := &scope{variables: map[string]value{}, rng: rand.New(rand.NewPCG(7, 1))}
	var first []float64
	for range 3 {
		first = append(first, m.number(a))
	}
	if b.variables["count"].n != 0 {
		t.Fatal("variables shared between actors")
	}
	for i := range 3 {
		if got := m.number(b); got != first[i] {
			t.Fatal("replay with the same seed differs", got, first[i])
		}
	}
	if a.variables["count"].n != 3 || b.variables["count"].n != 3 {
		t.Fatal(a.variables, b.variables)
	}
}

func TestMolangMalformedAndUnsupported(t *testing.T) {
	cases := map[string]string{
		"1 +":                      "unexpected end",
		"(1 + 2":                   "expected )",
		"math.unknown(1)":          "unsupported function math.unknown",
		"q.no_such_query":          "unsupported query q.no_such_query",
		"math.sin(1, 2)":           "math.sin expects 1",
		"break;":                   "break outside loop",
		"loop(2, 1); continue":     "continue outside loop",
		"loop(3)":                  "loop expects a count and a body",
		"for_each(1, q.health, 1)": "for_each expects a variable",
		"for_each(t.x, q.health)":  "for_each expects a variable, a collection and a body",
		"v.e->1":                   "-> must be followed by a query or variable",
		"v.e->t.x":                 "-> must be followed by a query or variable",
		"v.a..b = 1":               "cannot assign to v.a..b",
		"v.a. = 1":                 "cannot assign to v.a.",
		"1 $ 2":                    "unexpected character",
		"'open":                    "unterminated string",
		"geometry.default = 2":     "cannot assign",
		strings.Repeat("(", 60) + "1" + strings.Repeat(")", 60): "nested too deeply",
		strings.Repeat("1+", 20000) + "1":                       "too long",
	}
	for src, want := range cases {
		_, err := parseMolang(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: got %v, want %q", src, err, want)
		}
		if err != nil && !strings.Contains(err.Error(), " at ") {
			t.Errorf("diagnostic without a position: %v", err)
		}
	}
	var complexity []string
	for range 5000 {
		complexity = append(complexity, "1")
	}
	if _, err := parseMolang(strings.Join(complexity, "+")); err == nil || !strings.Contains(err.Error(), "too complex") {
		t.Error("node budget", err)
	}
	var m molang
	if err := json.Unmarshal([]byte(`"q.anim_time * 2"`), &m); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`0.5`), &m); err != nil || m.number(&scope{}) != .5 {
		t.Fatal("numeric field", err)
	}
	if err := json.Unmarshal([]byte(`true`), &m); err != nil || m.number(&scope{}) != 1 {
		t.Fatal("boolean field", err)
	}
}

func TestMolangLoopsAndStructs(t *testing.T) {
	cases := map[string]float64{
		"t.i = 0; loop(10, {t.i = t.i + 1;}); return t.i;":                                                       10,
		"t.i = 0; loop(10, {t.i = t.i + 1; t.i >= 4 ? break;}); return t.i;":                                     4,
		"t.n = 0; t.i = 0; loop(6, {t.i = t.i + 1; math.mod(t.i, 2) ? continue; t.n = t.n + t.i;}); return t.n;": 12,
		"t.i = 0; loop(5, {t.i = t.i + 1; t.i == 3 ? {return t.i * 10;};}); return -1;":                          30,
		"t.i = 0; loop(-4, {t.i = t.i + 1;}); return t.i;":                                                       0,
		"t.i = 0; loop(5000, {t.i = t.i + 1;}); return t.i;":                                                     1024,
		"t.i = 0; loop(2.9, {t.i = t.i + 1;}); return t.i;":                                                      2,
		"t.n = 0; loop(3, {loop(4, {t.n = t.n + 1; break;}); t.n = t.n + 10;}); return t.n;":                     33,
		"v.pos.x = 2; v.pos.y = 5; return v.pos.x * v.pos.y;":                                                    10,
		"t.a.b.c = 7; return t.a.b.c + 1;":                                                                       8,
	}
	for src, want := range cases {
		m, err := parseMolang(src)
		if err != nil {
			t.Fatal(src, err)
		}
		if got := m.number(&scope{variables: map[string]value{}}); got != want {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
	s := &scope{variables: map[string]value{}}
	if mustMolang("v.pos.x = 3").number(s); s.variables["pos.x"].n != 3 || s.variables["pos"].n != 0 {
		t.Fatal("struct member stored apart from its parent", s.variables)
	}
	nested := mustMolang("t.n = 0; loop(1024, {loop(1024, {loop(1024, {t.n = t.n + 1;});});}); return t.n;")
	if got := nested.number(s); got >= molangMaxSteps || !s.exhausted {
		t.Fatal("nested loops escaped the step budget", got, s.exhausted)
	}
	if mustMolang("loop(3, {v.k = 1;})").number(s); s.exhausted || s.flow != flowNone {
		t.Fatal("loop state leaked into the next evaluation")
	}
}

// A host with three entities; each resolves to a host of its own.
type worldHost struct {
	self   int
	health map[int]float64
	vars   map[int]map[string]value
}

func (h worldHost) query(name string, args []value) value {
	switch name {
	case "health":
		return num(h.health[h.self])
	case "get_nearby_entities", "get_nearby_entities_except_self":
		out := value{list: []value{}}
		for id := 1; id <= 3; id++ {
			if id != h.self || name == "get_nearby_entities" {
				out.list = append(out.list, value{ref: id})
			}
		}
		return out
	}
	return value{}
}
func (h worldHost) resource(kind, name string) value     { return value{} }
func (h worldHost) array(name string, index value) value { return value{} }
func (h worldHost) entity(ref any) (molangHost, map[string]value, bool) {
	id, ok := ref.(int)
	if !ok || h.vars[id] == nil {
		return nil, nil, false
	}
	return worldHost{id, h.health, h.vars}, h.vars[id], true
}

func TestMolangEntityReferencesForEachAndStructCopy(t *testing.T) {
	vars := map[int]map[string]value{1: {}, 2: {"mood": num(7)}, 3: {"mood": num(9)}}
	host := worldHost{1, map[int]float64{1: 10, 2: 20, 3: 30}, vars}
	cases := map[string]float64{
		"t.n = 0; for_each(t.e, q.get_nearby_entities(8), { t.n = t.n + t.e->q.health; }); return t.n;":                  60,
		"t.n = 0; for_each(t.e, q.get_nearby_entities_except_self(8), { t.n = t.n + t.e->v.mood; }); return t.n;":        16,
		"t.n = 0; for_each(t.e, q.get_nearby_entities(8), { t.n = t.n + 1; t.e->q.health > 15 ? break; }); return t.n;":  2,
		"t.n = 0; for_each(t.e, q.get_nearby_entities(8), { t.e->v.mood == 7 ? continue; t.n = t.n + 1; }); return t.n;": 2,
		"t.last = 0; for_each(t.e, q.get_nearby_entities(8), { t.last = t.e; }); return t.last->q.health;":               30,
		"return (1)->q.health;": 0,
		"return q.health;":      10,
		"v.a.x = 1; v.a.y = 2; v.b = v.a; v.a.x = 5; return v.b.x * 10 + v.b.y;": 12,
		"t.p.x = 3; v.q = t.p; return v.q.x;":                                    3,
		"v.c.z = 4; v.c = v.empty; return v.c.z;":                                0,
	}
	for src, want := range cases {
		m, err := parseMolang(src)
		if err != nil {
			t.Fatal(src, err)
		}
		vars[1] = map[string]value{}
		if got := m.number(&scope{host: host, variables: vars[1]}); got != want {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
	// Without a resolving host, references read as zero.
	if got := mustMolang("for_each(t.e, q.get_nearby_entities(8), { v.x = 1; }); return v.x;").number(&scope{host: fakeHost{}, variables: map[string]value{}}); got != 0 {
		t.Fatal("for_each over nothing", got)
	}
}

// Particles, render controllers and animations share one evaluator.
func TestMolangSharedAcrossSystems(t *testing.T) {
	parse := func(x string) (*effect, error) {
		_, e, err := parseEffect([]byte(`{"particle_effect":{"description":{"identifier":"test:motion"},"components":{"minecraft:particle_appearance_billboard":{"size":[1,1]},
			"minecraft:particle_motion_parametric":{"relative_position":["` + x + `", "math.sin(90)", 0]}}}}`))
		return e, err
	}
	e, err := parse("v.particle_age * 2")
	if err != nil {
		t.Fatal(err)
	}
	p := &scope{variables: map[string]value{"particle_age": num(1.5)}}
	if at := evalTriple(e.parametric.position, p); at != [3]float64{3, 1, 0} {
		t.Fatal("particle scope", at)
	}
	if _, err := parse("math.nope(1)"); err == nil {
		t.Fatal("particles accepted an unsupported function")
	}
	s := fixtureSession(t, "probe", "lantern")
	for _, c := range []*molang{s.assets.renderers["controller.render.azaleajs.signal"].textures[0],
		s.assets.animations["animation.azaleajs.idle"].bones["chassis"].position.constant[1]} {
		if c == nil || c.run == nil {
			t.Fatal("expression not compiled by the shared evaluator")
		}
	}
}
