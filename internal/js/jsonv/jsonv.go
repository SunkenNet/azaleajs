// Package jsonv is a JSON value that keeps object keys in insertion order and reads and writes numbers and strings
// as serde_json (with preserve_order) does, so that what the Go build writes (the run report, the curve) is byte for
// byte what the Rust build wrote.
//
// A Value is one of: nil (null), bool, Number, string, []Value, *Object, or Raw text.
package jsonv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type Value = any

type Number struct {
	text string
}

func Int(value int64) Number {
	return Number{text: strconv.FormatInt(value, 10)}
}

func Uint(value uint64) Number {
	return Number{text: strconv.FormatUint(value, 10)}
}

// Float is an f64 as serde_json writes one: always with a fraction or an exponent ("3.0", "1e16"), and null when it
// is not finite.
func Float(value float64) Number {
	return Number{text: FormatFloat(value)}
}

// JSNumber is a JavaScript number as JSON.stringify writes it: whole numbers without a fraction.
func JSNumber(value float64) Number {
	if value == math.Trunc(value) && math.Abs(value) < 9.007199254740992e15 {
		return Int(int64(value))
	}
	return Float(value)
}

func (n Number) String() string {
	return n.text
}

func (n Number) IsInteger() bool {
	return !strings.ContainsAny(n.text, ".eEn")
}

func (n Number) Float64() float64 {
	value, err := strconv.ParseFloat(n.text, 64)
	if err != nil {
		return math.NaN()
	}
	return value
}

func (n Number) Uint64() (uint64, bool) {
	if !n.IsInteger() {
		return 0, false
	}
	value, err := strconv.ParseUint(n.text, 10, 64)
	return value, err == nil
}

func (n Number) Int64() (int64, bool) {
	if !n.IsInteger() {
		return 0, false
	}
	value, err := strconv.ParseInt(n.text, 10, 64)
	return value, err == nil
}

// FormatFloat writes an f64 as ryu (serde_json's float writer) does.
func FormatFloat(value float64) string {
	// A stack buffer, so that a float costs one allocation: the snapshots write millions a minute.
	var buffer [40]byte
	return string(AppendFloat(buffer[:0], value))
}

// AppendFloat appends FormatFloat(value) to out.
func AppendFloat(out []byte, value float64) []byte {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return append(out, "null"...)
	}
	if value == 0 {
		if math.Signbit(value) {
			return append(out, "-0.0"...)
		}
		return append(out, "0.0"...)
	}
	if value < 0 {
		out = append(out, '-')
		value = -value
	}
	if value >= 1e-5 && value < 1e15 {
		// Plain decimals, nearly every number a snapshot writes.
		if whole := int64(value); float64(whole) == value {
			return append(strconv.AppendInt(out, whole, 10), ".0"...)
		}
		return strconv.AppendFloat(out, value, 'f', -1, 64)
	}
	return appendDigits(out, value)
}

// appendDigits writes a positive value from its shortest digits.
func appendDigits(out []byte, value float64) []byte {
	var scratch, digitBuffer [32]byte
	scientific := strconv.AppendFloat(scratch[:0], value, 'e', -1, 64)
	exponentAt := bytes.IndexByte(scientific, 'e')
	digits := digitBuffer[:0]
	for _, char := range scientific[:exponentAt] {
		if char != '.' {
			digits = append(digits, char)
		}
	}
	exponent := 0
	for _, char := range scientific[exponentAt+2:] {
		exponent = exponent*10 + int(char-'0')
	}
	if scientific[exponentAt+1] == '-' {
		exponent = -exponent
	}
	length := len(digits)
	k := exponent - (length - 1)
	kk := length + k
	switch {
	case k >= 0 && kk <= 16:
		out = append(out, digits...)
		for range k {
			out = append(out, '0')
		}
		out = append(out, ".0"...)
	case kk > 0 && kk <= 16:
		out = append(out, digits[:kk]...)
		out = append(out, '.')
		out = append(out, digits[kk:]...)
	case kk > -5 && kk <= 0:
		out = append(out, "0."...)
		for range -kk {
			out = append(out, '0')
		}
		out = append(out, digits...)
	case length == 1:
		out = append(out, digits...)
		out = append(out, 'e')
		out = strconv.AppendInt(out, int64(kk-1), 10)
	default:
		out = append(out, digits[0], '.')
		out = append(out, digits[1:]...)
		out = append(out, 'e')
		out = strconv.AppendInt(out, int64(kk-1), 10)
	}
	return out
}

// Raw is compact JSON text, written as it is: a value built straight into text where building it as values first
// cost too much.
type Raw string

type Object struct {
	members []member
	// index finds a key in a large object; the small ones, most of them, are searched in order, which saves
	// building a map for every object a snapshot writes.
	index map[string]int
}

type member struct {
	key   string
	value Value
}

const indexedAbove = 12

func NewObject() *Object {
	return &Object{}
}

// Obj builds an object from key, value pairs in order.
func Obj(pairs ...any) *Object {
	object := &Object{members: make([]member, 0, len(pairs)/2)}
	for index := 0; index+1 < len(pairs); index += 2 {
		object.Set(pairs[index].(string), pairs[index+1])
	}
	return object
}

func (o *Object) Len() int {
	return len(o.members)
}

func (o *Object) Keys() []string {
	if len(o.members) == 0 {
		return nil
	}
	keys := make([]string, len(o.members))
	for index, member := range o.members {
		keys[index] = member.key
	}
	return keys
}

func (o *Object) find(key string) int {
	if o.index != nil {
		if index, ok := o.index[key]; ok {
			return index
		}
		return -1
	}
	for index := range o.members {
		if o.members[index].key == key {
			return index
		}
	}
	return -1
}

func (o *Object) reindex() {
	if len(o.members) <= indexedAbove {
		o.index = nil
		return
	}
	o.index = make(map[string]int, len(o.members))
	for index, member := range o.members {
		o.index[member.key] = index
	}
}

func (o *Object) Get(key string) (Value, bool) {
	if index := o.find(key); index >= 0 {
		return o.members[index].value, true
	}
	return nil, false
}

// Set replaces the value of a key where it is, or adds the key last.
func (o *Object) Set(key string, value Value) {
	if index := o.find(key); index >= 0 {
		o.members[index].value = value
		return
	}
	o.members = append(o.members, member{key: key, value: value})
	if o.index != nil {
		o.index[key] = len(o.members) - 1
	} else if len(o.members) > indexedAbove {
		o.reindex()
	}
}

func (o *Object) Delete(key string) {
	index := o.find(key)
	if index < 0 {
		return
	}
	o.members = append(o.members[:index], o.members[index+1:]...)
	o.reindex()
}

func (o *Object) Clone() *Object {
	clone := &Object{members: make([]member, len(o.members))}
	for index, member := range o.members {
		clone.members[index] = member
		clone.members[index].value = Clone(member.value)
	}
	clone.reindex()
	return clone
}

func Clone(value Value) Value {
	switch typed := value.(type) {
	case *Object:
		return typed.Clone()
	case []Value:
		return mapSlice(typed, Clone)
	default:
		return value
	}
}

// Get reads `value[key]` as serde_json's index does: null when value is no object or has no such key.
func Get(value Value, key string) Value {
	object, ok := value.(*Object)
	if !ok {
		return nil
	}
	found, _ := object.Get(key)
	return found
}

// At reads `value[index]`: null when value is no array or too short.
func At(value Value, index int) Value {
	list, ok := value.([]Value)
	if !ok || index < 0 || index >= len(list) {
		return nil
	}
	return list[index]
}

// Path reads nested keys.
func Path(value Value, keys ...string) Value {
	for _, key := range keys {
		value = Get(value, key)
	}
	return value
}

func AsString(value Value) (string, bool) {
	text, ok := value.(string)
	return text, ok
}

func AsBool(value Value) (bool, bool) {
	flag, ok := value.(bool)
	return flag, ok
}

func AsF64(value Value) (float64, bool) {
	number, ok := value.(Number)
	if !ok {
		return 0, false
	}
	return number.Float64(), true
}

func AsU64(value Value) (uint64, bool) {
	number, ok := value.(Number)
	if !ok {
		return 0, false
	}
	return number.Uint64()
}

func AsArray(value Value) ([]Value, bool) {
	list, ok := value.([]Value)
	return list, ok
}

func AsObject(value Value) (*Object, bool) {
	object, ok := value.(*Object)
	return object, ok
}

// From converts plain Go values (numbers, strings, slices) to a Value.
func From(value any) Value {
	switch typed := value.(type) {
	case nil:
		return nil
	case bool, string, Number, *Object:
		return typed
	case []Value:
		return mapSlice(typed, From)
	case int:
		return Int(int64(typed))
	case int32:
		return Int(int64(typed))
	case int64:
		return Int(typed)
	case uint:
		return Uint(uint64(typed))
	case uint8:
		return Uint(uint64(typed))
	case uint16:
		return Uint(uint64(typed))
	case uint32:
		return Uint(uint64(typed))
	case uint64:
		return Uint(typed)
	case float64:
		return Float(typed)
	case float32:
		return Float(float64(typed))
	case []string:
		return mapSlice(typed, func(item string) Value { return item })
	case []uint16:
		return mapSlice(typed, func(item uint16) Value { return Uint(uint64(item)) })
	}
	panic(fmt.Sprintf("jsonv: cannot convert %T", value))
}

func mapSlice[T any](items []T, convert func(T) Value) []Value {
	out := make([]Value, len(items))
	for index, item := range items {
		out[index] = convert(item)
	}
	return out
}

var errTrailing = errors.New("trailing characters")

// Parse reads JSON text, keeping the order of object keys; a key given twice keeps its first place and its last value.
func Parse(text string) (Value, error) {
	if value, ok := (&reader{text: text}).document(); ok {
		return value, nil
	}
	return decode(text)
}

func decode(text string) (Value, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	value, err := parseValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errTrailing
	}
	return value, nil
}

// ParseOrNull is serde_json::from_str(...).unwrap_or(Value::Null).
func ParseOrNull(text string) Value {
	value, err := Parse(text)
	if err != nil {
		return nil
	}
	return value
}

func parseValue(decoder *json.Decoder) (Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	return parseToken(decoder, token)
}

func parseToken(decoder *json.Decoder, token json.Token) (Value, error) {
	switch typed := token.(type) {
	case json.Delim:
		switch typed {
		case '{':
			object := NewObject()
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, fmt.Errorf("object key is not a string")
				}
				value, err := parseValue(decoder)
				if err != nil {
					return nil, err
				}
				object.Set(key, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return object, nil
		case '[':
			list := []Value{}
			for decoder.More() {
				value, err := parseValue(decoder)
				if err != nil {
					return nil, err
				}
				list = append(list, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return list, nil
		}
		return nil, fmt.Errorf("unexpected %v", typed)
	case json.Number:
		return parseNumber(string(typed)), nil
	case string, bool, nil:
		return typed, nil
	}
	return nil, fmt.Errorf("unexpected token %v", token)
}

// parseNumber keeps an integer that fits u64 or i64 as one, as serde_json does, and reads anything else as an f64.
func parseNumber(text string) Number {
	if !strings.ContainsAny(text, ".eE") {
		if _, err := strconv.ParseUint(text, 10, 64); err == nil {
			return Number{text: text}
		}
		if value, err := strconv.ParseInt(text, 10, 64); err == nil {
			if value == 0 {
				return Float(math.Copysign(0, -1))
			}
			return Number{text: text}
		}
	}
	value, _ := strconv.ParseFloat(text, 64)
	return Float(value)
}

// Ops answer every script call through Marshal, so its buffers are reused rather than grown anew each time.
var marshalBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

const maxPooledBuffer = 1 << 20

// Marshal writes compact JSON (serde_json::to_string).
func Marshal(value Value) string {
	if text, ok := value.(Raw); ok {
		return string(text)
	}
	buffer := marshalBuffers.Get().(*bytes.Buffer)
	buffer.Reset()
	write(buffer, value, "", 0)
	text := buffer.String()
	if buffer.Cap() <= maxPooledBuffer {
		marshalBuffers.Put(buffer)
	}
	return text
}

// MarshalPretty writes indented JSON (serde_json::to_string_pretty).
func MarshalPretty(value Value) string {
	var buffer bytes.Buffer
	write(&buffer, value, "  ", 0)
	return buffer.String()
}

// AppendInts appends the numbers as a JSON array.
func AppendInts[T int32 | int64](out []byte, values []T) []byte {
	out = append(slices.Grow(out, 2+5*len(values)), '[')
	for index, value := range values {
		if index > 0 {
			out = append(out, ',')
		}
		out = strconv.AppendInt(out, int64(value), 10)
	}
	return append(out, ']')
}

func newline(buffer *bytes.Buffer, indent string, depth int) {
	if indent == "" {
		return
	}
	buffer.WriteByte('\n')
	for range depth {
		buffer.WriteString(indent)
	}
}

func write(buffer *bytes.Buffer, value Value, indent string, depth int) {
	switch typed := value.(type) {
	case nil:
		buffer.WriteString("null")
	case bool:
		if typed {
			buffer.WriteString("true")
		} else {
			buffer.WriteString("false")
		}
	case Number:
		if typed.text == "" {
			buffer.WriteString("null")
		} else {
			buffer.WriteString(typed.text)
		}
	case string:
		writeString(buffer, typed)
	case Raw:
		if indent == "" {
			buffer.WriteString(string(typed))
		} else {
			write(buffer, ParseOrNull(string(typed)), indent, depth)
		}
	case []Value:
		if len(typed) == 0 {
			buffer.WriteString("[]")
			return
		}
		buffer.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				buffer.WriteByte(',')
			}
			newline(buffer, indent, depth+1)
			write(buffer, item, indent, depth+1)
		}
		newline(buffer, indent, depth)
		buffer.WriteByte(']')
	case *Object:
		if typed == nil || len(typed.members) == 0 {
			buffer.WriteString("{}")
			return
		}
		buffer.WriteByte('{')
		for index, member := range typed.members {
			if index > 0 {
				buffer.WriteByte(',')
			}
			newline(buffer, indent, depth+1)
			writeString(buffer, member.key)
			buffer.WriteByte(':')
			if indent != "" {
				buffer.WriteByte(' ')
			}
			write(buffer, member.value, indent, depth+1)
		}
		newline(buffer, indent, depth)
		buffer.WriteByte('}')
	default:
		write(buffer, From(value), indent, depth)
	}
}

const hex = "0123456789abcdef"

func writeString(buffer *bytes.Buffer, text string) {
	buffer.Write(AppendString(buffer.AvailableBuffer(), text))
}

// AppendString appends text as a JSON string, quoted and escaped as serde_json does.
func AppendString(out []byte, text string) []byte {
	out = append(out, '"')
	start := 0
	for index := 0; index < len(text); index++ {
		char := text[index]
		var escape string
		switch {
		case char == '"':
			escape = `\"`
		case char == '\\':
			escape = `\\`
		case char == '\n':
			escape = `\n`
		case char == '\r':
			escape = `\r`
		case char == '\t':
			escape = `\t`
		case char == '\b':
			escape = `\b`
		case char == '\f':
			escape = `\f`
		case char < 0x20:
			out = append(out, text[start:index]...)
			out = append(out, '\\', 'u', '0', '0', hex[char>>4], hex[char&0xf])
			start = index + 1
			continue
		default:
			continue
		}
		out = append(out, text[start:index]...)
		out = append(out, escape...)
		start = index + 1
	}
	out = append(out, text[start:]...)
	return append(out, '"')
}

// Display writes a value as serde_json's Display does for `format!("{}", value)`: a string with its quotes.
func Display(value Value) string {
	return Marshal(value)
}
