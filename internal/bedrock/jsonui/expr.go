package jsonui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The small language of the UI files, which stands in parentheses: texts in
// single quotes, numbers, $variables, #bindings, arithmetic, comparisons, and,
// or and not. A value is nil, bool, float64, string or a list.

type op int

const (
	opLiteral op = iota
	opVariable
	opBinding
	opNot
	opNegate
	opMultiply
	opDivide
	opAdd
	opSubtract
	opEqual
	opGreater
	opLess
	opAnd
	opOr
)

type expr struct {
	op          op
	value       any
	name        string
	left, right *expr
}

const (
	maxExprSource = 1 << 14
	maxExprDepth  = 128
	// maxJoined is how long a text can get by adding to it.
	maxJoined = 1 << 16
)

type exprParser struct {
	src   string
	pos   int
	depth int
	err   error
}

func (p *exprParser) fail(format string, args ...any) *expr {
	if p.err == nil {
		p.err = fmt.Errorf("%s at %d of %q", fmt.Sprintf(format, args...), p.pos, clip(p.src, 120))
	}
	return &expr{}
}

func parseExpr(src string) (*expr, error) {
	if len(src) > maxExprSource {
		return nil, fmt.Errorf("an expression of %d bytes", len(src))
	}
	p := &exprParser{src: src}
	e := p.or()
	p.space()
	if p.err == nil && p.pos < len(src) && strings.Trim(src[p.pos:], ") \t\r\n") != "" {
		p.fail("unexpected %q", src[p.pos:p.pos+1])
	}
	return e, p.err
}

func (p *exprParser) space() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		p.pos++
	}
}

func nameByte(c byte) bool {
	return c == '_' || c == '.' || c == '|' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// word takes a keyword if it is next.
func (p *exprParser) word(w string) bool {
	p.space()
	end := p.pos + len(w)
	if end > len(p.src) || !strings.EqualFold(p.src[p.pos:end], w) || end < len(p.src) && nameByte(p.src[end]) {
		return false
	}
	p.pos = end
	return true
}

func (p *exprParser) sign(list string) byte {
	p.space()
	if p.pos < len(p.src) && strings.IndexByte(list, p.src[p.pos]) >= 0 {
		p.pos++
		return p.src[p.pos-1]
	}
	return 0
}

func (p *exprParser) or() *expr {
	e := p.and()
	for p.err == nil && p.word("or") {
		e = &expr{op: opOr, left: e, right: p.and()}
	}
	return e
}

func (p *exprParser) and() *expr {
	e := p.not()
	for p.err == nil && p.word("and") {
		e = &expr{op: opAnd, left: e, right: p.not()}
	}
	return e
}

// not takes a whole comparison: it turns around what follows as far as the next
// and, or or parenthesis.
func (p *exprParser) not() *expr {
	if p.depth++; p.depth > maxExprDepth {
		return p.fail("nested too deeply")
	}
	defer func() { p.depth-- }()
	if p.word("not") {
		return &expr{op: opNot, left: p.not()}
	}
	return p.compare()
}

func (p *exprParser) compare() *expr {
	e := p.sum()
	for p.err == nil {
		switch p.sign("=<>") {
		case '=':
			p.sign("=")
			e = &expr{op: opEqual, left: e, right: p.sum()}
		case '<':
			e = &expr{op: opLess, left: e, right: p.sum()}
		case '>':
			e = &expr{op: opGreater, left: e, right: p.sum()}
		default:
			return e
		}
	}
	return e
}

func (p *exprParser) sum() *expr {
	e := p.product()
	for p.err == nil {
		switch p.sign("+-") {
		case '+':
			e = &expr{op: opAdd, left: e, right: p.product()}
		case '-':
			e = &expr{op: opSubtract, left: e, right: p.product()}
		default:
			return e
		}
	}
	return e
}

func (p *exprParser) product() *expr {
	e := p.single()
	for p.err == nil {
		switch p.sign("*/") {
		case '*':
			e = &expr{op: opMultiply, left: e, right: p.single()}
		case '/':
			e = &expr{op: opDivide, left: e, right: p.single()}
		default:
			return e
		}
	}
	return e
}

func (p *exprParser) single() *expr {
	p.space()
	if p.pos >= len(p.src) {
		return p.fail("unexpected end")
	}
	switch c := p.src[p.pos]; {
	case c == '(':
		if p.depth++; p.depth > maxExprDepth {
			return p.fail("nested too deeply")
		}
		p.pos++
		e := p.or()
		p.space()
		// Some files of the game forget the last one.
		if p.pos < len(p.src) && p.src[p.pos] == ')' {
			p.pos++
		} else if p.pos < len(p.src) && p.err == nil {
			return p.fail("expected )")
		}
		p.depth--
		return e
	case c == '-':
		p.pos++
		return &expr{op: opNegate, left: p.single()}
	case c == '\'':
		end := strings.IndexByte(p.src[p.pos+1:], '\'')
		if end < 0 {
			return p.fail("a text without its end")
		}
		e := &expr{value: p.src[p.pos+1 : p.pos+1+end]}
		p.pos += end + 2
		return e
	case c >= '0' && c <= '9' || c == '.':
		at := p.pos
		for p.pos < len(p.src) && (p.src[p.pos] >= '0' && p.src[p.pos] <= '9' || p.src[p.pos] == '.') {
			p.pos++
		}
		n, err := strconv.ParseFloat(p.src[at:p.pos], 64)
		if err != nil {
			return p.fail("the number %q", p.src[at:p.pos])
		}
		return &expr{value: n}
	case c == '$' || c == '#' || nameByte(c):
		at := p.pos
		p.pos++
		for p.pos < len(p.src) && nameByte(p.src[p.pos]) {
			p.pos++
		}
		switch name := p.src[at:p.pos]; {
		case c == '$':
			return &expr{op: opVariable, name: name}
		case c == '#':
			return &expr{op: opBinding, name: name}
		case name == "true" || name == "false":
			return &expr{value: name == "true"}
		default:
			// A bare word is a text.
			return &expr{value: name}
		}
	}
	return p.fail("unexpected %q", p.src[p.pos:p.pos+1])
}

// with puts values for variables into an expression.
func (e *expr) with(variable func(string) any) *expr {
	if e == nil {
		return nil
	}
	if e.op == opVariable {
		v := variable(e.name)
		if text, ok := v.(verbatim); ok {
			return &expr{value: string(text)}
		}
		if inner, ok := v.(*expr); ok {
			return inner
		}
		// A variable may name a binding.
		if name, ok := v.(string); ok && len(name) > 1 && name[0] == '#' {
			return &expr{op: opBinding, name: name}
		}
		return &expr{value: v}
	}
	out := *e
	out.left, out.right = e.left.with(variable), e.right.with(variable)
	return &out
}

// constant tells whether an expression has no bindings.
func (e *expr) constant() bool {
	return e == nil || e.op != opBinding && e.op != opVariable && e.left.constant() && e.right.constant()
}

func (e *expr) names(out []string) []string {
	if e == nil {
		return out
	}
	if e.op == opBinding {
		out = append(out, e.name)
	}
	return e.right.names(e.left.names(out))
}

func (e *expr) eval(w *work, binding func(string) any) any {
	switch e.op {
	case opLiteral:
		return e.value
	case opVariable:
		return nil
	case opBinding:
		return binding(e.name)
	case opNot:
		return !truth(e.left.eval(w, binding))
	case opNegate:
		if n, ok := number(e.left.eval(w, binding)); ok {
			return -n
		}
		return nil
	case opAnd:
		return truth(e.left.eval(w, binding)) && truth(e.right.eval(w, binding))
	case opOr:
		return truth(e.left.eval(w, binding)) || truth(e.right.eval(w, binding))
	}
	a, b := e.left.eval(w, binding), e.right.eval(w, binding)
	if (e.op == opAdd || e.op == opSubtract || e.op == opMultiply) && !w.write(a, b) {
		return nil
	}
	switch e.op {
	case opEqual:
		return equal(a, b)
	case opAdd:
		return add(a, b)
	case opSubtract:
		if x, ok := a.(string); ok {
			if y, ok := b.(string); ok {
				if y == "" {
					return x
				}
				return strings.ReplaceAll(x, y, "")
			}
		}
	case opMultiply:
		if format, ok := a.(string); ok && strings.HasPrefix(format, "%") {
			return formatText(format, asText(b))
		}
	}
	x, okX := number(a)
	y, okY := number(b)
	if !okX || !okY {
		if e.op == opGreater || e.op == opLess {
			return false
		}
		return nil
	}
	switch e.op {
	case opSubtract:
		return x - y
	case opMultiply:
		return x * y
	case opDivide:
		if y == 0 {
			return nil
		}
		return x / y
	case opGreater:
		return x > y
	}
	return x < y
}

// add joins texts and adds numbers. A text that is a number, or empty, counts
// as one beside a number.
func add(a, b any) any {
	x, textA := a.(string)
	y, textB := b.(string)
	if textA && textB {
		return clip(x+y, maxJoined)
	}
	n, okA := number(a)
	m, okB := number(b)
	if okA && okB {
		return n + m
	}
	if !textA && !textB {
		return nil
	}
	for _, v := range []any{a, b} {
		// A fraction beside a text gives nothing.
		if f, ok := v.(float64); ok && f != math.Trunc(f) {
			return nil
		}
	}
	return clip(asText(a)+asText(b), maxJoined)
}

func truth(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != "" && x != "false"
	case []any:
		return len(x) > 0
	}
	return false
}

// number reads a value as one, which a text is when all of it is.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		x = strings.TrimSpace(x)
		if x == "" {
			return 0, true
		}
		n, err := strconv.ParseFloat(x, 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

func asText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case verbatim:
		return string(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func equal(a, b any) bool {
	if a == nil {
		a = zeroLike(b)
	}
	if b == nil {
		b = zeroLike(a)
	}
	x, textA := a.(string)
	y, textB := b.(string)
	if textA && textB {
		return x == y
	}
	if textA != textB {
		return false
	}
	n, okA := number(a)
	m, okB := number(b)
	return okA && okB && n == m
}

func zeroLike(v any) any {
	switch v.(type) {
	case string:
		return ""
	case bool:
		return false
	}
	return 0.
}

// formatText is what the client does with a format times a text: %.5s keeps
// five bytes, %5s and %-5s add spaces before or behind, and %05s gives 0 for a
// text that is shorter.
func formatText(format, text string) string {
	spec, ok := strings.CutSuffix(strings.TrimPrefix(format, "%"), "s")
	if !ok {
		return text
	}
	left := strings.HasPrefix(spec, "-")
	spec = strings.TrimPrefix(spec, "-")
	width, precision, cut := strings.Cut(spec, ".")
	if cut {
		if n, err := strconv.Atoi(precision); err == nil && n >= 0 && n < len(text) {
			text = text[:n]
		}
	}
	if strings.HasPrefix(width, "0") && len(width) > 1 {
		if n, err := strconv.Atoi(width); err == nil && len(text) < n {
			return "0"
		}
		return text
	}
	n, err := strconv.Atoi(width)
	if err != nil || n <= len(text) || n > maxExprSource {
		return text
	}
	if left {
		return text + strings.Repeat(" ", n-len(text))
	}
	return strings.Repeat(" ", n-len(text)) + text
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
