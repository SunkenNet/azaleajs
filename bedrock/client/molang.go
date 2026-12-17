package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
)

// One bounded MoLang evaluator shared by particles, render controllers,
// animations and animation controllers. Programs are compiled once per pack.
// The node budget bounds a program's size and a shared iteration budget
// bounds its loops, so every evaluation terminates.
const (
	molangMaxSource = 4096
	molangMaxNodes  = 1024
	molangMaxDepth  = 400
	molangMaxLoop   = 1024
	molangMaxSteps  = 1 << 16
)

type molangFlow int

const (
	flowNone molangFlow = iota
	flowBreak
	flowContinue
	flowReturn
)

// A value is a number, a string, an entity reference or an array of entity
// references (what for_each iterates).
type value struct {
	n    float64
	s    string
	str  bool
	ref  any
	list []value
}

func num(f float64) value { return value{n: f} }
func text(s string) value { return value{s: s, str: true} }
func boolean(b bool) value {
	if b {
		return value{n: 1}
	}
	return value{}
}
func (v value) truth() bool { return v.str || v.n != 0 || v.ref != nil || len(v.list) > 0 }
func (v value) equal(w value) bool {
	if v.ref != nil || w.ref != nil {
		return v.ref == w.ref
	}
	if v.str || w.str {
		return v.str == w.str && v.s == w.s
	}
	return v.n == w.n
}

// A host that can resolve entity references, for -> and for_each.
type entityResolver interface {
	entity(ref any) (molangHost, map[string]value, bool)
}

// The host supplies queries, resources and per-entity variables. Temporaries
// live for one program execution and are never visible to another actor.
type molangHost interface {
	query(name string, args []value) value
	resource(kind, name string) value
	array(name string, index value) value
}

type scope struct {
	host      molangHost
	variables map[string]value
	context   map[string]value
	temps     map[string]value
	rng       *rand.Rand
	flow      molangFlow
	result    value
	steps     int
	exhausted bool
}

func (s *scope) random() float64 {
	if s.rng == nil {
		s.rng = rand.New(rand.NewPCG(1, 2))
	}
	return s.rng.Float64()
}

type node func(*scope) value

type molang struct {
	source string
	run    func(*scope) value
	reads  []string
}

// Supported queries and their arity, -1 for any. Unknown names are rejected
// at load time so a typo shows up in the diagnostics instead of a silent zero.
var molangQueries = map[string]int{
	"anim_time": 0, "life_time": 0, "delta_time": 0, "time_stamp": 0, "time_of_day": 0, "day": 0, "frame_alpha": 0,
	"variant": 0, "mark_variant": 0, "skin_id": 0, "property": 1, "has_property": 1,
	"health": 0, "max_health": 0, "is_alive": 0, "is_on_ground": 0, "is_moving": 0, "ground_speed": 0,
	"modified_distance_moved": 0, "body_y_rotation": 0, "head_y_rotation": -1, "target_x_rotation": 0, "target_y_rotation": 0,
	"all_animations_finished": 0, "any_animation_finished": 0, "is_baby": 0, "scale": 0, "actor_count": 0,
	"position": 1, "position_delta": 1, "is_first_person": 0, "state_time": 0, "is_on_fire": 0, "hurt_time": 0,
	"get_nearby_entities": -1, "get_nearby_entities_except_self": -1,
}

var molangFunctions = map[string][2]int{
	"abs": {1, 1}, "sin": {1, 1}, "cos": {1, 1}, "asin": {1, 1}, "acos": {1, 1}, "atan": {1, 1}, "atan2": {2, 2},
	"ceil": {1, 1}, "floor": {1, 1}, "round": {1, 1}, "trunc": {1, 1}, "sqrt": {1, 1}, "exp": {1, 1}, "ln": {1, 1},
	"pow": {2, 2}, "mod": {2, 2}, "min": {2, 2}, "max": {2, 2}, "clamp": {3, 3}, "lerp": {3, 3}, "lerprotate": {3, 3},
	"hermite_blend": {1, 1}, "pi": {0, 0}, "random": {2, 2}, "random_integer": {2, 2}, "die_roll": {3, 3},
	"die_roll_integer": {3, 3}, "min_angle": {1, 1}, "sign": {1, 1}, "copy_sign": {2, 2},
}

type molangError struct {
	source string
	at     int
	reason string
}

func (e *molangError) Error() string {
	src := e.source
	if len(src) > 80 {
		src = src[:80] + "..."
	}
	return fmt.Sprintf("molang %q at %d: %s", src, e.at, e.reason)
}

func parseMolang(src string) (*molang, error) {
	if len(src) > molangMaxSource {
		return nil, &molangError{src, 0, "expression too long"}
	}
	p := &molangParser{src: src}
	p.lex()
	if p.err != nil {
		return nil, p.err
	}
	body, _ := p.statements(0)
	if p.err == nil && p.peek().kind != tokEnd {
		p.fail("unexpected " + p.peek().text)
	}
	if p.err != nil {
		return nil, p.err
	}
	run := func(s *scope) value {
		s.temps, s.flow, s.steps, s.exhausted = nil, flowNone, 0, false
		v := body(s)
		if s.flow == flowReturn {
			v = s.result
		}
		s.flow = flowNone
		return v
	}
	return &molang{source: src, run: run, reads: p.reads}, nil
}

func mustMolang(src string) *molang {
	m, err := parseMolang(src)
	if err != nil {
		panic(err)
	}
	return m
}

func (m *molang) eval(s *scope) value {
	if m == nil || m.run == nil {
		return value{}
	}
	return m.run(s)
}
func (m *molang) number(s *scope) float64 { return m.eval(s).n }

// JSON fields accept numbers, booleans and strings, as Bedrock packs do.
func (m *molang) UnmarshalJSON(b []byte) error {
	src := strings.TrimSpace(string(b))
	if len(src) > molangMaxSource {
		return &molangError{src[:80], 0, "expression too long"}
	}
	if strings.HasPrefix(src, `"`) {
		unquoted, err := strconv.Unquote(src)
		if err != nil {
			return err
		}
		src = unquoted
	}
	parsed, err := parseMolang(src)
	if err != nil {
		return err
	}
	*m = *parsed
	return nil
}

type tokenKind int

const (
	tokEnd tokenKind = iota
	tokNumber
	tokString
	tokName
	tokOp
)

type token struct {
	kind tokenKind
	text string
	num  float64
	at   int
}

type molangParser struct {
	src    string
	tokens []token
	pos    int
	nodes  int
	loops  int
	err    error
	reads  []string
}

func (p *molangParser) fail(reason string) {
	if p.err == nil {
		at := len(p.src)
		if p.pos < len(p.tokens) {
			at = p.tokens[p.pos].at
		}
		p.err = &molangError{p.src, at, reason}
	}
}

func (p *molangParser) lex() {
	src := p.src
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.') {
				j++
			}
			f, err := strconv.ParseFloat(src[i:j], 64)
			if err != nil {
				p.err = &molangError{src, i, "bad number"}
				return
			}
			if j < len(src) && (src[j] == 'f' || src[j] == 'F') {
				j++
			}
			p.tokens = append(p.tokens, token{tokNumber, src[i:j], f, i})
			i = j
		case c == '\'':
			j := strings.IndexByte(src[i+1:], '\'')
			if j < 0 {
				p.err = &molangError{src, i, "unterminated string"}
				return
			}
			p.tokens = append(p.tokens, token{tokString, src[i+1 : i+1+j], 0, i})
			i += j + 2
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			j := i
			for j < len(src) && (src[j] == '_' || src[j] == '.' || src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9') {
				j++
			}
			p.tokens = append(p.tokens, token{tokName, strings.ToLower(src[i:j]), 0, i})
			i = j
		default:
			op := string(c)
			if i+1 < len(src) {
				switch two := src[i : i+2]; two {
				case "==", "!=", "<=", ">=", "&&", "||", "??", "->":
					op = two
				}
			}
			if len(op) == 1 && !strings.Contains("+-*/()[]{}<>=!?:;,", op) {
				p.err = &molangError{src, i, "unexpected character " + strconv.Quote(op)}
				return
			}
			p.tokens = append(p.tokens, token{tokOp, op, 0, i})
			i += len(op)
		}
	}
	p.tokens = append(p.tokens, token{kind: tokEnd, at: len(src)})
}

func (p *molangParser) peek() token { return p.tokens[p.pos] }
func (p *molangParser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEnd {
		p.pos++
	}
	return t
}
func (p *molangParser) accept(op string) bool {
	if t := p.peek(); t.kind == tokOp && t.text == op {
		p.pos++
		return true
	}
	return false
}
func (p *molangParser) grow(depth int) bool {
	p.nodes++
	if p.nodes > molangMaxNodes {
		p.fail("expression too complex")
	}
	if depth > molangMaxDepth {
		p.fail("expression nested too deeply")
	}
	return p.err == nil
}

var zero node = func(*scope) value { return value{} }

// A complex expression is a list of statements. Its value is the first
// executed return, or zero. A simple expression is a single value.
func (p *molangParser) statements(depth int) (node, bool) {
	var list []node
	var returns []bool
	complex := false
	for p.err == nil {
		if t := p.peek(); t.kind == tokEnd || t.kind == tokOp && t.text == "}" {
			break
		}
		ret := false
		if t := p.peek(); t.kind == tokName && t.text == "return" {
			p.next()
			ret, complex = true, true
		}
		list = append(list, p.expression(depth+1))
		returns = append(returns, ret)
		if !p.accept(";") {
			break
		}
		complex = true
	}
	if p.err != nil {
		return zero, false
	}
	if len(list) == 0 {
		return zero, complex
	}
	if !complex {
		return list[0], false
	}
	// break, continue and return unwind through nested blocks to the
	// enclosing loop or program.
	return func(s *scope) value {
		for i, n := range list {
			v := n(s)
			if returns[i] && s.flow == flowNone {
				s.flow, s.result = flowReturn, v
			}
			if s.flow != flowNone {
				return value{}
			}
		}
		return value{}
	}, true
}

func (p *molangParser) expression(depth int) node {
	if !p.grow(depth) {
		return zero
	}
	if t := p.peek(); t.kind == tokName && p.tokens[p.pos+1].kind == tokOp && p.tokens[p.pos+1].text == "=" {
		target := t.text
		set := p.assignable(target)
		if set == nil {
			return zero
		}
		p.pos += 2
		if src := p.peek(); src.kind == tokName && p.structSource(src.text) {
			// Assigning a variable copies its struct members as well.
			rhs := p.expression(depth + 1)
			from, to := src.text, target
			return func(s *scope) value {
				v := rhs(s)
				copyStruct(s, from, to)
				set(s, v)
				return v
			}
		}
		rhs := p.expression(depth + 1)
		return func(s *scope) value {
			v := rhs(s)
			set(s, v)
			return v
		}
	}
	return p.conditional(depth + 1)
}

func (p *molangParser) assignable(name string) func(*scope, value) {
	ns, field, ok := strings.Cut(name, ".")
	if !ok || !validField(field) {
		p.fail("cannot assign to " + name)
		return nil
	}
	switch ns {
	case "v", "variable":
		return func(s *scope, v value) {
			if s.variables != nil {
				s.variables[field] = v
			}
		}
	case "t", "temp":
		return func(s *scope, v value) {
			if s.temps == nil {
				s.temps = map[string]value{}
			}
			s.temps[field] = v
		}
	}
	p.fail("cannot assign to " + name)
	return nil
}

func (p *molangParser) conditional(depth int) node {
	cond := p.coalesce(depth + 1)
	if !p.accept("?") {
		return cond
	}
	yes := p.conditional(depth + 1)
	no := zero
	if p.accept(":") {
		no = p.conditional(depth + 1)
	}
	return func(s *scope) value {
		if cond(s).truth() {
			return yes(s)
		}
		return no(s)
	}
}

func (p *molangParser) coalesce(depth int) node {
	left := p.binary(depth+1, 0)
	for p.err == nil && p.accept("??") {
		right := p.binary(depth+1, 0)
		l := left
		left = func(s *scope) value {
			// Uninitialised variables read as zero, which is how the
			// default branch of ?? is observed.
			if v := l(s); v.truth() {
				return v
			}
			return right(s)
		}
	}
	return left
}

var molangLevels = [][]string{{"||"}, {"&&"}, {"==", "!="}, {"<", "<=", ">", ">="}, {"+", "-"}, {"*", "/"}}

func (p *molangParser) binary(depth, level int) node {
	if level == len(molangLevels) {
		return p.unary(depth + 1)
	}
	left := p.binary(depth+1, level+1)
	for p.err == nil {
		t := p.peek()
		matched := ""
		for _, op := range molangLevels[level] {
			if t.kind == tokOp && t.text == op {
				matched = op
			}
		}
		if matched == "" {
			return left
		}
		p.next()
		if !p.grow(depth) {
			return zero
		}
		right := p.binary(depth+1, level+1)
		left = combine(matched, left, right)
	}
	return left
}

func combine(op string, l, r node) node {
	switch op {
	case "||":
		return func(s *scope) value { return boolean(l(s).truth() || r(s).truth()) }
	case "&&":
		return func(s *scope) value { return boolean(l(s).truth() && r(s).truth()) }
	case "==":
		return func(s *scope) value { return boolean(l(s).equal(r(s))) }
	case "!=":
		return func(s *scope) value { return boolean(!l(s).equal(r(s))) }
	case "<":
		return func(s *scope) value { return boolean(l(s).n < r(s).n) }
	case "<=":
		return func(s *scope) value { return boolean(l(s).n <= r(s).n) }
	case ">":
		return func(s *scope) value { return boolean(l(s).n > r(s).n) }
	case ">=":
		return func(s *scope) value { return boolean(l(s).n >= r(s).n) }
	case "+":
		return func(s *scope) value { return num(l(s).n + r(s).n) }
	case "-":
		return func(s *scope) value { return num(l(s).n - r(s).n) }
	case "*":
		return func(s *scope) value { return num(l(s).n * r(s).n) }
	}
	return func(s *scope) value {
		if d := r(s).n; d != 0 {
			return num(l(s).n / d)
		}
		return value{}
	}
}

// A bare v./t. name followed by the end of the statement.
func (p *molangParser) structSource(name string) bool {
	ns, _, _ := strings.Cut(name, ".")
	if ns != "v" && ns != "variable" && ns != "t" && ns != "temp" {
		return false
	}
	next := p.tokens[p.pos+1]
	return next.kind == tokEnd || next.kind == tokOp && strings.Contains(";)},", next.text)
}

func structTable(s *scope, ns string) map[string]value {
	if ns == "t" || ns == "temp" {
		if s.temps == nil {
			s.temps = map[string]value{}
		}
		return s.temps
	}
	return s.variables
}

func copyStruct(s *scope, from, to string) {
	fromNs, fromField, _ := strings.Cut(from, ".")
	toNs, toField, _ := strings.Cut(to, ".")
	src, dst := structTable(s, fromNs), structTable(s, toNs)
	if src == nil || dst == nil {
		return
	}
	members := map[string]value{}
	for k, v := range src {
		if rest, ok := strings.CutPrefix(k, fromField+"."); ok {
			members[rest] = v
		}
	}
	for k := range dst {
		if strings.HasPrefix(k, toField+".") {
			delete(dst, k)
		}
	}
	for rest, v := range members {
		dst[toField+"."+rest] = v
	}
}

func (p *molangParser) unary(depth int) node {
	if !p.grow(depth) {
		return zero
	}
	switch {
	case p.accept("-"):
		x := p.unary(depth + 1)
		return func(s *scope) value { return num(-x(s).n) }
	case p.accept("+"):
		return p.unary(depth + 1)
	case p.accept("!"):
		x := p.unary(depth + 1)
		return func(s *scope) value { return boolean(!x(s).truth()) }
	}
	n := p.primary(depth + 1)
	for p.err == nil && p.accept("->") {
		t := p.next()
		ns, _, _ := strings.Cut(t.text, ".")
		if t.kind != tokName || ns != "q" && ns != "query" && ns != "v" && ns != "variable" {
			p.pos--
			p.fail("-> must be followed by a query or variable")
			return zero
		}
		rhs := p.name(t, depth+1)
		left := n
		n = func(s *scope) value {
			r, ok := s.host.(entityResolver)
			target := left(s)
			if !ok || target.ref == nil {
				return value{}
			}
			h, vars, found := r.entity(target.ref)
			if !found {
				return value{}
			}
			other := &scope{host: h, variables: vars, context: s.context, rng: s.rng, steps: s.steps}
			v := rhs(other)
			s.steps, s.exhausted = other.steps, s.exhausted || other.exhausted
			return v
		}
	}
	return n
}

func (p *molangParser) primary(depth int) node {
	t := p.next()
	switch t.kind {
	case tokNumber:
		v := num(t.num)
		return func(*scope) value { return v }
	case tokString:
		v := text(t.text)
		return func(*scope) value { return v }
	case tokOp:
		switch t.text {
		case "(":
			n := p.expression(depth + 1)
			if !p.accept(")") {
				p.fail("expected )")
			}
			return n
		case "{":
			n, _ := p.statements(depth + 1)
			if !p.accept("}") {
				p.fail("expected }")
			}
			return n
		}
		p.pos--
		p.fail("unexpected " + t.text)
		return zero
	case tokName:
		return p.name(t, depth)
	}
	p.pos--
	p.fail("unexpected end")
	return zero
}

func (p *molangParser) args(depth int) []node {
	var list []node
	if !p.accept("(") {
		return nil
	}
	if p.accept(")") {
		return []node{}
	}
	for p.err == nil {
		list = append(list, p.expression(depth+1))
		if p.accept(")") {
			return list
		}
		if !p.accept(",") {
			p.fail("expected , or )")
		}
	}
	return list
}

func (p *molangParser) name(t token, depth int) node {
	switch t.text {
	case "true":
		return func(*scope) value { return num(1) }
	case "false":
		return zero
	case "this":
		return zero
	case "loop":
		return p.loop(depth)
	case "break", "continue":
		if p.loops == 0 {
			p.pos--
			p.fail(t.text + " outside loop")
			return zero
		}
		flow := flowBreak
		if t.text == "continue" {
			flow = flowContinue
		}
		return func(s *scope) value {
			s.flow = flow
			return value{}
		}
	case "for_each":
		return p.forEach(depth)
	}
	ns, field, ok := strings.Cut(t.text, ".")
	if !ok || !validField(field) {
		p.pos--
		p.fail("unknown name " + t.text)
		return zero
	}
	switch ns {
	case "q", "query":
		arity, known := molangQueries[field]
		args := p.args(depth)
		if !known {
			p.pos--
			p.fail("unsupported query " + t.text)
			return zero
		}
		if arity >= 0 && len(args) != arity && !(arity == 0 && args == nil) {
			p.fail(fmt.Sprintf("%s expects %d arguments", t.text, arity))
			return zero
		}
		p.reads = append(p.reads, "query."+field)
		return func(s *scope) value {
			vals := make([]value, len(args))
			for i, a := range args {
				vals[i] = a(s)
			}
			if s.host == nil {
				return value{}
			}
			return s.host.query(field, vals)
		}
	case "v", "variable":
		p.reads = append(p.reads, "variable."+field)
		return func(s *scope) value { return s.variables[field] }
	case "t", "temp":
		return func(s *scope) value { return s.temps[field] }
	case "c", "context":
		return func(s *scope) value { return s.context[field] }
	case "math":
		return p.function(field, depth)
	case "geometry", "texture", "material":
		return func(s *scope) value {
			if s.host == nil {
				return value{}
			}
			return s.host.resource(ns, field)
		}
	case "array":
		if !p.accept("[") {
			p.fail("expected [ after " + t.text)
			return zero
		}
		index := p.expression(depth + 1)
		if !p.accept("]") {
			p.fail("expected ]")
		}
		return func(s *scope) value {
			if s.host == nil {
				return value{}
			}
			return s.host.array(field, index(s))
		}
	}
	p.pos--
	p.fail("unsupported name " + t.text)
	return zero
}

// Struct members (v.a.b) are flattened into one variable name.
func validField(field string) bool {
	for _, part := range strings.Split(field, ".") {
		if part == "" {
			return false
		}
	}
	return true
}

// loop(count, body) runs body up to 1024 times, as Bedrock does. Nested
// loops share one per-evaluation step budget; when it runs out every loop
// stops and the scope records that the result was truncated.
func (p *molangParser) loop(depth int) node {
	if !p.accept("(") {
		p.fail("expected ( after loop")
		return zero
	}
	count := p.expression(depth + 1)
	if !p.accept(",") {
		p.fail("loop expects a count and a body")
		return zero
	}
	p.loops++
	body := p.expression(depth + 1)
	p.loops--
	if !p.accept(")") {
		p.fail("expected )")
		return zero
	}
	return func(s *scope) value {
		n := int(math.Min(molangMaxLoop, math.Max(0, count(s).n)))
		for range n {
			if s.steps >= molangMaxSteps {
				s.exhausted = true
				return value{}
			}
			s.steps++
			body(s)
			switch s.flow {
			case flowBreak:
				s.flow = flowNone
				return value{}
			case flowContinue:
				s.flow = flowNone
			case flowReturn:
				return value{}
			}
		}
		return value{}
	}
}

// for_each(t.x, collection, body) runs body once per entity in the array,
// sharing loop's iteration cap and step budget.
func (p *molangParser) forEach(depth int) node {
	if !p.accept("(") {
		p.fail("expected ( after for_each")
		return zero
	}
	t := p.next()
	if t.kind != tokName {
		p.pos--
		p.fail("for_each expects a variable")
		return zero
	}
	set := p.assignable(t.text)
	if set == nil {
		return zero
	}
	if !p.accept(",") {
		p.fail("for_each expects a variable, a collection and a body")
		return zero
	}
	collection := p.expression(depth + 1)
	if !p.accept(",") {
		p.fail("for_each expects a variable, a collection and a body")
		return zero
	}
	p.loops++
	body := p.expression(depth + 1)
	p.loops--
	if !p.accept(")") {
		p.fail("expected )")
		return zero
	}
	return func(s *scope) value {
		items := collection(s).list
		for i, item := range items {
			if i >= molangMaxLoop {
				break
			}
			if s.steps >= molangMaxSteps {
				s.exhausted = true
				return value{}
			}
			s.steps++
			set(s, item)
			body(s)
			switch s.flow {
			case flowBreak:
				s.flow = flowNone
				return value{}
			case flowContinue:
				s.flow = flowNone
			case flowReturn:
				return value{}
			}
		}
		return value{}
	}
}

func degrees(f float64) float64 { return f * math.Pi / 180 }

func (p *molangParser) function(name string, depth int) node {
	arity, known := molangFunctions[name]
	args := p.args(depth)
	if !known {
		p.fail("unsupported function math." + name)
		return zero
	}
	if len(args) < arity[0] || len(args) > arity[1] {
		p.fail(fmt.Sprintf("math.%s expects %d arguments", name, arity[0]))
		return zero
	}
	f1 := func(f func(float64) float64) node {
		a := args[0]
		return func(s *scope) value { return num(f(a(s).n)) }
	}
	f2 := func(f func(float64, float64) float64) node {
		a, b := args[0], args[1]
		return func(s *scope) value { return num(f(a(s).n, b(s).n)) }
	}
	f3 := func(f func(float64, float64, float64) float64) node {
		a, b, c := args[0], args[1], args[2]
		return func(s *scope) value { return num(f(a(s).n, b(s).n, c(s).n)) }
	}
	switch name {
	case "abs":
		return f1(math.Abs)
	case "sin":
		return f1(func(x float64) float64 { return math.Sin(degrees(x)) })
	case "cos":
		return f1(func(x float64) float64 { return math.Cos(degrees(x)) })
	case "asin":
		return f1(func(x float64) float64 { return math.Asin(x) * 180 / math.Pi })
	case "acos":
		return f1(func(x float64) float64 { return math.Acos(x) * 180 / math.Pi })
	case "atan":
		return f1(func(x float64) float64 { return math.Atan(x) * 180 / math.Pi })
	case "atan2":
		return f2(func(y, x float64) float64 { return math.Atan2(y, x) * 180 / math.Pi })
	case "ceil":
		return f1(math.Ceil)
	case "floor":
		return f1(math.Floor)
	case "round":
		return f1(math.Round)
	case "trunc":
		return f1(math.Trunc)
	case "sqrt":
		return f1(math.Sqrt)
	case "exp":
		return f1(math.Exp)
	case "ln":
		return f1(math.Log)
	case "sign":
		return f1(func(x float64) float64 { return math.Copysign(1, x) })
	case "pow":
		return f2(math.Pow)
	case "copy_sign":
		return f2(math.Copysign)
	case "mod":
		return f2(func(a, b float64) float64 {
			if b == 0 {
				return 0
			}
			return math.Mod(a, b)
		})
	case "min":
		return f2(math.Min)
	case "max":
		return f2(math.Max)
	case "clamp":
		return f3(func(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) })
	case "lerp":
		return f3(func(a, b, t float64) float64 { return a + (b-a)*t })
	case "lerprotate":
		return f3(func(a, b, t float64) float64 { return a + wrapDegrees(b-a)*t })
	case "min_angle":
		return f1(wrapDegrees)
	case "hermite_blend":
		return f1(func(t float64) float64 { return 3*t*t - 2*t*t*t })
	case "pi":
		return func(*scope) value { return num(math.Pi) }
	case "random":
		a, b := args[0], args[1]
		return func(s *scope) value {
			lo, hi := a(s).n, b(s).n
			return num(lo + (hi-lo)*s.random())
		}
	case "random_integer":
		a, b := args[0], args[1]
		return func(s *scope) value {
			lo, hi := math.Round(a(s).n), math.Round(b(s).n)
			return num(lo + math.Floor((hi-lo+1)*s.random()))
		}
	case "die_roll", "die_roll_integer":
		n, a, b := args[0], args[1], args[2]
		integer := name == "die_roll_integer"
		return func(s *scope) value {
			count := min(64, max(0, int(n(s).n)))
			lo, hi := a(s).n, b(s).n
			total := 0.0
			for range count {
				if integer {
					total += math.Round(lo) + math.Floor((math.Round(hi)-math.Round(lo)+1)*s.random())
				} else {
					total += lo + (hi-lo)*s.random()
				}
			}
			return num(total)
		}
	}
	p.fail("unsupported function math." + name)
	return zero
}

func wrapDegrees(d float64) float64 {
	d = math.Mod(d+180, 360)
	if d < 0 {
		d += 360
	}
	return d - 180
}
