package jsonvalue

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxDepth bounds the nesting of arrays and objects Unmarshal accepts.
const MaxDepth = 512

var ErrDepth = errors.New("jsonvalue: nesting too deep")

// SyntaxError is malformed JSON at byte Offset.
type SyntaxError struct {
	Offset int
	Msg    string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("jsonvalue: %s at offset %d", e.Msg, e.Offset)
}

// Unmarshal parses one JSON value, strictly as serde_json does. Integers
// become int64, or uint64 above the int64 range; anything with a fraction or
// an exponent, and integers past uint64, become float64. A repeated key keeps
// its first position and its last value.
func Unmarshal(data []byte) (any, error) {
	p := parser{data: data}
	p.skipSpace()
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.data) {
		return nil, p.fail("trailing characters")
	}
	return v, nil
}

type parser struct {
	data []byte
	pos  int
}

func (p *parser) fail(msg string) error { return &SyntaxError{Offset: p.pos, Msg: msg} }

func (p *parser) skipSpace() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) literal(word string, v any) (any, error) {
	if len(p.data)-p.pos < len(word) || string(p.data[p.pos:p.pos+len(word)]) != word {
		return nil, p.fail("expected " + word)
	}
	p.pos += len(word)
	return v, nil
}

func (p *parser) value(depth int) (any, error) {
	if p.pos >= len(p.data) {
		return nil, p.fail("unexpected end of input")
	}
	switch c := p.data[p.pos]; {
	case c == '{':
		return p.object(depth + 1)
	case c == '[':
		return p.array(depth + 1)
	case c == '"':
		return p.string()
	case c == 't':
		return p.literal("true", true)
	case c == 'f':
		return p.literal("false", false)
	case c == 'n':
		return p.literal("null", nil)
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	return nil, p.fail("expected value")
}

func (p *parser) object(depth int) (any, error) {
	if depth > MaxDepth {
		return nil, ErrDepth
	}
	o := NewObject()
	if p.open('}') {
		return o, nil
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.data) || p.data[p.pos] != '"' {
			return nil, p.fail("expected object key")
		}
		key, err := p.string()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.pos >= len(p.data) || p.data[p.pos] != ':' {
			return nil, p.fail("expected ':'")
		}
		p.pos++
		p.skipSpace()
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		o.Set(key.(string), v)
		if done, err := p.next('}'); done || err != nil {
			return o, err
		}
	}
}

func (p *parser) array(depth int) (any, error) {
	if depth > MaxDepth {
		return nil, ErrDepth
	}
	items := []any{}
	if p.open(']') {
		return items, nil
	}
	for {
		p.skipSpace()
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
		if done, err := p.next(']'); done || err != nil {
			return items, err
		}
	}
}

// open steps over an opening bracket and reports whether close follows it.
func (p *parser) open(close byte) bool {
	p.pos++
	p.skipSpace()
	if p.pos < len(p.data) && p.data[p.pos] == close {
		p.pos++
		return true
	}
	return false
}

// next reads the ',' or the closing bracket after an item.
func (p *parser) next(close byte) (bool, error) {
	p.skipSpace()
	if p.pos >= len(p.data) {
		return false, p.fail("unexpected end of input")
	}
	switch p.data[p.pos] {
	case ',':
		p.pos++
		return false, nil
	case close:
		p.pos++
		return true, nil
	}
	return false, p.fail("expected ',' or '" + string(close) + "'")
}

func (p *parser) string() (any, error) {
	p.pos++
	var out []byte
	start := p.pos
	for {
		if p.pos >= len(p.data) {
			return nil, p.fail("unterminated string")
		}
		c := p.data[p.pos]
		switch {
		case c == '"':
			chunk := p.data[start:p.pos]
			if !utf8.Valid(chunk) {
				return nil, p.fail("invalid UTF-8 in string")
			}
			p.pos++
			if out == nil {
				return string(chunk), nil
			}
			return string(append(out, chunk...)), nil
		case c == '\\':
			chunk := p.data[start:p.pos]
			if !utf8.Valid(chunk) {
				return nil, p.fail("invalid UTF-8 in string")
			}
			out = append(out, chunk...)
			var err error
			if out, err = p.escape(out); err != nil {
				return nil, err
			}
			start = p.pos
		case c < 0x20:
			return nil, p.fail("control character in string")
		default:
			p.pos++
		}
	}
}

func (p *parser) escape(out []byte) ([]byte, error) {
	p.pos++
	if p.pos >= len(p.data) {
		return nil, p.fail("unterminated escape")
	}
	c := p.data[p.pos]
	p.pos++
	if i := strings.IndexByte(`"\/bfnrt`, c); i >= 0 {
		return append(out, "\"\\/\b\f\n\r\t"[i]), nil
	}
	if c == 'u' {
		r, err := p.hex4()
		if err != nil {
			return nil, err
		}
		switch {
		case utf16.IsSurrogate(r) && r < 0xdc00:
			if len(p.data)-p.pos < 2 || p.data[p.pos] != '\\' || p.data[p.pos+1] != 'u' {
				return nil, p.fail("lone leading surrogate in hex escape")
			}
			p.pos += 2
			low, err := p.hex4()
			if err != nil {
				return nil, err
			}
			if low < 0xdc00 || low > 0xdfff {
				return nil, p.fail("lone leading surrogate in hex escape")
			}
			return utf8.AppendRune(out, utf16.DecodeRune(r, low)), nil
		case utf16.IsSurrogate(r):
			return nil, p.fail("lone trailing surrogate in hex escape")
		}
		return utf8.AppendRune(out, r), nil
	}
	return nil, p.fail("invalid escape")
}

func (p *parser) hex4() (rune, error) {
	if len(p.data)-p.pos < 4 {
		return 0, p.fail("unterminated escape")
	}
	var r rune
	for _, c := range p.data[p.pos : p.pos+4] {
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			r |= rune(c-'A') + 10
		default:
			return 0, p.fail("invalid escape")
		}
	}
	p.pos += 4
	return r, nil
}

func (p *parser) number() (any, error) {
	start := p.pos
	negative := p.data[p.pos] == '-'
	if negative {
		p.pos++
	}
	if p.pos >= len(p.data) || p.data[p.pos] < '0' || p.data[p.pos] > '9' {
		return nil, p.fail("invalid number")
	}
	if p.data[p.pos] == '0' {
		p.pos++
		if p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			return nil, p.fail("invalid number")
		}
	} else {
		p.digits()
	}
	integer := true
	if p.pos < len(p.data) && p.data[p.pos] == '.' {
		integer = false
		p.pos++
		if p.digits() == 0 {
			return nil, p.fail("invalid number")
		}
	}
	if p.pos < len(p.data) && (p.data[p.pos] == 'e' || p.data[p.pos] == 'E') {
		integer = false
		p.pos++
		if p.pos < len(p.data) && (p.data[p.pos] == '+' || p.data[p.pos] == '-') {
			p.pos++
		}
		if p.digits() == 0 {
			return nil, p.fail("invalid number")
		}
	}
	text := string(p.data[start:p.pos])
	if integer {
		if negative {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				return n, nil
			}
		} else if n, err := strconv.ParseUint(text, 10, 64); err == nil {
			if n <= math.MaxInt64 {
				return int64(n), nil
			}
			return n, nil
		}
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || math.IsInf(f, 0) {
		return nil, p.fail("number out of range")
	}
	return f, nil
}

func (p *parser) digits() int {
	n := 0
	for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
		p.pos++
		n++
	}
	return n
}
