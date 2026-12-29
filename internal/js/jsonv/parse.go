package jsonv

import (
	"strings"
	"unicode/utf8"
)

// reader reads valid JSON straight into values. What it doesn't know it leaves to the decoder of encoding/json, which
// has the last word on what is valid and on the errors.
type reader struct {
	text string
	at   int
}

const (
	// deepest is how far a reader follows nested values.
	deepest = 500
	// Pieces of a text up to this long are kept as part of it; a longer one isn't held for the sake of a few of them.
	keptWhole = 4096
)

func (r *reader) document() (Value, bool) {
	r.space()
	value, ok := r.value(0)
	r.space()
	return value, ok && r.at == len(r.text)
}

// next is the byte ahead, 0 at the end.
func (r *reader) next() byte {
	if r.at < len(r.text) {
		return r.text[r.at]
	}
	return 0
}

func (r *reader) space() {
	for r.at < len(r.text) && (r.text[r.at] == ' ' || r.text[r.at] == '\n' || r.text[r.at] == '\t' || r.text[r.at] == '\r') {
		r.at++
	}
}

func (r *reader) piece(from, to int) string {
	if len(r.text) > keptWhole {
		return strings.Clone(r.text[from:to])
	}
	return r.text[from:to]
}

func (r *reader) word(word string) bool {
	if !strings.HasPrefix(r.text[r.at:], word) {
		return false
	}
	r.at += len(word)
	return true
}

func (r *reader) value(depth int) (Value, bool) {
	switch char := r.next(); {
	case char == '{':
		return r.object(depth)
	case char == '[':
		return r.array(depth)
	case char == '"':
		return r.string()
	case char == '-' || char >= '0' && char <= '9':
		return r.number()
	case char == 't':
		return true, r.word("true")
	case char == 'f':
		return false, r.word("false")
	case char == 'n':
		return nil, r.word("null")
	}
	return nil, false
}

func (r *reader) object(depth int) (Value, bool) {
	r.at++
	object := NewObject()
	r.space()
	if r.next() == '}' {
		r.at++
		return object, true
	}
	if depth == deepest {
		return nil, false
	}
	object.members = make([]member, 0, 4)
	for {
		if r.next() != '"' {
			return nil, false
		}
		key, ok := r.string()
		r.space()
		if !ok || r.next() != ':' {
			return nil, false
		}
		r.at++
		r.space()
		value, ok := r.value(depth + 1)
		if !ok {
			return nil, false
		}
		object.Set(key.(string), value)
		r.space()
		switch r.next() {
		case ',':
			r.at++
			r.space()
		case '}':
			r.at++
			return object, true
		default:
			return nil, false
		}
	}
}

func (r *reader) array(depth int) (Value, bool) {
	r.at++
	list := []Value{}
	r.space()
	if r.next() == ']' {
		r.at++
		return list, true
	}
	if depth == deepest {
		return nil, false
	}
	for {
		value, ok := r.value(depth + 1)
		if !ok {
			return nil, false
		}
		list = append(list, value)
		r.space()
		switch r.next() {
		case ',':
			r.at++
			r.space()
		case ']':
			r.at++
			return list, true
		default:
			return nil, false
		}
	}
}

func (r *reader) string() (Value, bool) {
	r.at++
	start := r.at
	var out []byte // what is read so far, once there was an escape
	ascii := true
	for ; r.at < len(r.text); r.at++ {
		switch char := r.text[r.at]; {
		case char == '"':
			end := r.at
			r.at++
			if !ascii && !utf8.ValidString(r.text[start:end]) {
				return nil, false
			}
			if out == nil {
				return r.piece(start, end), true
			}
			return string(append(out, r.text[start:end]...)), true
		case char == '\\':
			if !ascii && !utf8.ValidString(r.text[start:r.at]) || r.at+1 == len(r.text) {
				return nil, false
			}
			escaped := strings.IndexByte(`"\/bfnrt`, r.text[r.at+1])
			if escaped < 0 {
				return nil, false
			}
			out = append(append(out, r.text[start:r.at]...), "\"\\/\b\f\n\r\t"[escaped])
			r.at++
			start, ascii = r.at+1, true
		case char < 0x20:
			return nil, false
		case char >= utf8.RuneSelf:
			ascii = false
		}
	}
	return nil, false
}

func (r *reader) digits() (count int) {
	for ; r.at < len(r.text) && r.text[r.at] >= '0' && r.text[r.at] <= '9'; r.at++ {
		count++
	}
	return count
}

func (r *reader) number() (Value, bool) {
	start := r.at
	if r.next() == '-' {
		r.at++
	}
	zero := r.next() == '0'
	digits := r.digits()
	if digits == 0 || zero && digits > 1 {
		return nil, false
	}
	whole := true
	if r.next() == '.' {
		r.at++
		if whole = false; r.digits() == 0 {
			return nil, false
		}
	}
	if char := r.next(); char == 'e' || char == 'E' {
		r.at++
		if char := r.next(); char == '+' || char == '-' {
			r.at++
		}
		if whole = false; r.digits() == 0 {
			return nil, false
		}
	}
	text := r.piece(start, r.at)
	if whole && digits < 19 && !(zero && text[0] == '-') {
		return Number{text: text}, true
	}
	return parseNumber(text), true
}
