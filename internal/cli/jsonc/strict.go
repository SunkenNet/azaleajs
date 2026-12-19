package jsonc

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"azaleajs/internal/js/jsonv"
)

// SyntaxError is a parse error worded and placed as serde_json words and places it.
type SyntaxError struct {
	Message string
	Line    int
	Column  int
}

func (e *SyntaxError) Error() string {
	if e.Line == 0 {
		return e.Message
	}
	return fmt.Sprintf("%s at line %d column %d", e.Message, e.Line, e.Column)
}

const (
	eofWhileParsingList        = "EOF while parsing a list"
	eofWhileParsingObject      = "EOF while parsing an object"
	eofWhileParsingString      = "EOF while parsing a string"
	eofWhileParsingValue       = "EOF while parsing a value"
	expectedColon              = "expected `:`"
	expectedListCommaOrEnd     = "expected `,` or `]`"
	expectedObjectCommaOrEnd   = "expected `,` or `}`"
	expectedSomeIdent          = "expected ident"
	expectedSomeValue          = "expected value"
	invalidEscape              = "invalid escape"
	invalidNumber              = "invalid number"
	numberOutOfRange           = "number out of range"
	controlCharacterInString   = "control character (\\u0000-\\u001F) found while parsing a string"
	keyMustBeAString           = "key must be a string"
	loneLeadingSurrogate       = "lone leading surrogate in hex escape"
	trailingComma              = "trailing comma"
	trailingCharacters         = "trailing characters"
	unexpectedEndOfHexEscape   = "unexpected end of hex escape"
	recursionLimitExceeded     = "recursion limit exceeded"
	initialRemainingDepth      = 128
	maxUint64DividedByTen      = math.MaxUint64 / 10
	maxUint64RemainderOfTen    = math.MaxUint64 % 10
	maxInt32DividedByTen       = math.MaxInt32 / 10
	maxInt32RemainderOfTen     = math.MaxInt32 % 10
	powersOfTenInFloatingRange = 309
)

var powersOfTen = func() [powersOfTenInFloatingRange]float64 {
	var table [powersOfTenInFloatingRange]float64
	for exponent := range table {
		table[exponent], _ = strconv.ParseFloat("1e"+strconv.Itoa(exponent), 64)
	}
	return table
}()

// Strict reads JSON text as serde_json::from_str::<Value> does, with its error texts and positions.
func Strict(text string) (jsonv.Value, error) {
	reader := &parser{data: text, remainingDepth: initialRemainingDepth}
	value, err := reader.value()
	if err != nil {
		return nil, err
	}
	if _, ok := reader.whitespace(); ok {
		return nil, reader.peekError(trailingCharacters)
	}
	return value, nil
}

type parser struct {
	data           string
	index          int
	remainingDepth int
}

func (p *parser) positionOf(index int) (int, int) {
	startOfLine := strings.LastIndexByte(p.data[:index], '\n') + 1
	return 1 + strings.Count(p.data[:startOfLine], "\n"), index - startOfLine
}

func (p *parser) errorHere(message string) error {
	line, column := p.positionOf(p.index)
	return &SyntaxError{Message: message, Line: line, Column: column}
}

func (p *parser) peekError(message string) error {
	line, column := p.positionOf(min(len(p.data), p.index+1))
	return &SyntaxError{Message: message, Line: line, Column: column}
}

func (p *parser) peek() (byte, bool) {
	if p.index < len(p.data) {
		return p.data[p.index], true
	}
	return 0, false
}

func (p *parser) peekOrNull() byte {
	next, _ := p.peek()
	return next
}

func (p *parser) next() (byte, bool) {
	if p.index < len(p.data) {
		p.index++
		return p.data[p.index-1], true
	}
	return 0, false
}

func (p *parser) whitespace() (byte, bool) {
	for {
		next, ok := p.peek()
		if ok && (next == ' ' || next == '\n' || next == '\t' || next == '\r') {
			p.index++
			continue
		}
		return next, ok
	}
}

func (p *parser) value() (jsonv.Value, error) {
	peeked, ok := p.whitespace()
	if !ok {
		return nil, p.peekError(eofWhileParsingValue)
	}
	switch {
	case peeked == 'n':
		p.index++
		return nil, p.ident("ull")
	case peeked == 't':
		p.index++
		return true, p.ident("rue")
	case peeked == 'f':
		p.index++
		return false, p.ident("alse")
	case peeked == '-':
		p.index++
		return p.integer(false)
	case peeked >= '0' && peeked <= '9':
		return p.integer(true)
	case peeked == '"':
		p.index++
		return p.str()
	case peeked == '[' || peeked == '{':
		p.remainingDepth--
		if p.remainingDepth == 0 {
			return nil, p.peekError(recursionLimitExceeded)
		}
		p.index++
		if peeked == '[' {
			list, err := p.seq()
			p.remainingDepth++
			if err != nil {
				return nil, err
			}
			return list, p.endSeq()
		}
		object, err := p.object()
		p.remainingDepth++
		if err != nil {
			return nil, err
		}
		return object, p.endMap()
	}
	return nil, p.peekError(expectedSomeValue)
}

func (p *parser) ident(rest string) error {
	for index := range len(rest) {
		next, ok := p.next()
		if !ok {
			return p.errorHere(eofWhileParsingValue)
		}
		if next != rest[index] {
			return p.errorHere(expectedSomeIdent)
		}
	}
	return nil
}

func (p *parser) seq() ([]jsonv.Value, error) {
	list := []jsonv.Value{}
	first := true
	for {
		peeked, ok := p.whitespace()
		if !ok {
			return nil, p.peekError(eofWhileParsingList)
		}
		switch {
		case peeked == ']':
			return list, nil
		case first:
			first = false
		case peeked == ',':
			p.index++
			after, ok := p.whitespace()
			if !ok {
				return nil, p.peekError(eofWhileParsingValue)
			}
			if after == ']' {
				return nil, p.peekError(trailingComma)
			}
		default:
			return nil, p.peekError(expectedListCommaOrEnd)
		}
		item, err := p.value()
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
}

func (p *parser) object() (*jsonv.Object, error) {
	object := jsonv.NewObject()
	first := true
	for {
		peeked, ok := p.whitespace()
		if !ok {
			return nil, p.peekError(eofWhileParsingObject)
		}
		switch {
		case peeked == '}':
			return object, nil
		case first:
			first = false
			if peeked != '"' {
				return nil, p.peekError(keyMustBeAString)
			}
		case peeked == ',':
			p.index++
			after, ok := p.whitespace()
			switch {
			case !ok:
				return nil, p.peekError(eofWhileParsingValue)
			case after == '}':
				return nil, p.peekError(trailingComma)
			case after != '"':
				return nil, p.peekError(keyMustBeAString)
			}
		default:
			return nil, p.peekError(expectedObjectCommaOrEnd)
		}
		p.index++
		key, err := p.str()
		if err != nil {
			return nil, err
		}
		colon, ok := p.whitespace()
		if !ok {
			return nil, p.peekError(eofWhileParsingObject)
		}
		if colon != ':' {
			return nil, p.peekError(expectedColon)
		}
		p.index++
		item, err := p.value()
		if err != nil {
			return nil, err
		}
		object.Set(key.(string), item)
	}
}

func (p *parser) endSeq() error {
	peeked, ok := p.whitespace()
	switch {
	case !ok:
		return p.peekError(eofWhileParsingList)
	case peeked == ']':
		p.index++
		return nil
	case peeked == ',':
		p.index++
		if after, ok := p.whitespace(); ok && after == ']' {
			return p.peekError(trailingComma)
		}
		return p.peekError(trailingCharacters)
	}
	return p.peekError(trailingCharacters)
}

func (p *parser) endMap() error {
	peeked, ok := p.whitespace()
	switch {
	case !ok:
		return p.peekError(eofWhileParsingObject)
	case peeked == '}':
		p.index++
		return nil
	case peeked == ',':
		return p.peekError(trailingComma)
	}
	return p.peekError(trailingCharacters)
}

func (p *parser) str() (jsonv.Value, error) {
	var scratch strings.Builder
	start := p.index
	for {
		for p.index < len(p.data) && p.data[p.index] != '"' && p.data[p.index] != '\\' && p.data[p.index] >= 0x20 {
			p.index++
		}
		if p.index == len(p.data) {
			return nil, p.errorHere(eofWhileParsingString)
		}
		switch p.data[p.index] {
		case '"':
			scratch.WriteString(p.data[start:p.index])
			p.index++
			return scratch.String(), nil
		case '\\':
			scratch.WriteString(p.data[start:p.index])
			p.index++
			if err := p.escape(&scratch); err != nil {
				return nil, err
			}
			start = p.index
		default:
			p.index++
			return nil, p.errorHere(controlCharacterInString)
		}
	}
}

func (p *parser) escape(scratch *strings.Builder) error {
	next, ok := p.next()
	if !ok {
		return p.errorHere(eofWhileParsingString)
	}
	switch next {
	case '"', '\\', '/':
		scratch.WriteByte(next)
	case 'b':
		scratch.WriteByte('\b')
	case 'f':
		scratch.WriteByte('\f')
	case 'n':
		scratch.WriteByte('\n')
	case 'r':
		scratch.WriteByte('\r')
	case 't':
		scratch.WriteByte('\t')
	case 'u':
		return p.unicodeEscape(scratch)
	default:
		return p.errorHere(invalidEscape)
	}
	return nil
}

func (p *parser) hexEscape() (rune, error) {
	if len(p.data)-p.index < 4 {
		p.index = len(p.data)
		return 0, p.errorHere(eofWhileParsingString)
	}
	digits := p.data[p.index : p.index+4]
	p.index += 4
	var value rune
	for index := range len(digits) {
		digit := digits[index]
		var nibble byte
		switch {
		case digit >= '0' && digit <= '9':
			nibble = digit - '0'
		case digit >= 'a' && digit <= 'f':
			nibble = digit - 'a' + 10
		case digit >= 'A' && digit <= 'F':
			nibble = digit - 'A' + 10
		default:
			return 0, p.errorHere(invalidEscape)
		}
		value = value<<4 | rune(nibble)
	}
	return value, nil
}

func (p *parser) unicodeEscape(scratch *strings.Builder) error {
	first, err := p.hexEscape()
	if err != nil {
		return err
	}
	if first >= 0xDC00 && first <= 0xDFFF {
		return p.errorHere(loneLeadingSurrogate)
	}
	if first < 0xD800 || first > 0xDBFF {
		scratch.WriteRune(first)
		return nil
	}
	for _, expected := range []byte{'\\', 'u'} {
		next, ok := p.peek()
		if !ok {
			return p.errorHere(eofWhileParsingString)
		}
		p.index++
		if next != expected {
			return p.errorHere(unexpectedEndOfHexEscape)
		}
	}
	second, err := p.hexEscape()
	if err != nil {
		return err
	}
	if second < 0xDC00 || second > 0xDFFF {
		return p.errorHere(loneLeadingSurrogate)
	}
	scratch.WriteRune(((first-0xD800)<<10 | (second - 0xDC00)) + 0x10000)
	return nil
}

func overflowsUint64(accumulated, digit uint64) bool {
	return accumulated >= maxUint64DividedByTen && (accumulated > maxUint64DividedByTen || digit > maxUint64RemainderOfTen)
}

func (p *parser) integer(positive bool) (jsonv.Value, error) {
	next, ok := p.next()
	if !ok {
		return nil, p.errorHere(eofWhileParsingValue)
	}
	switch {
	case next == '0':
		if peeked := p.peekOrNull(); peeked >= '0' && peeked <= '9' {
			return nil, p.peekError(invalidNumber)
		}
		return p.number(positive, 0)
	case next >= '1' && next <= '9':
		significand := uint64(next - '0')
		for {
			peeked := p.peekOrNull()
			if peeked < '0' || peeked > '9' {
				return p.number(positive, significand)
			}
			digit := uint64(peeked - '0')
			if overflowsUint64(significand, digit) {
				return p.float(p.longInteger(positive, significand))
			}
			p.index++
			significand = significand*10 + digit
		}
	}
	return nil, p.errorHere(invalidNumber)
}

func (p *parser) float(value float64, err error) (jsonv.Value, error) {
	if err != nil {
		return nil, err
	}
	return jsonv.Float(value), nil
}

func (p *parser) number(positive bool, significand uint64) (jsonv.Value, error) {
	switch p.peekOrNull() {
	case '.':
		return p.float(p.decimal(positive, significand, 0))
	case 'e', 'E':
		return p.float(p.exponent(positive, significand, 0))
	}
	if positive {
		return jsonv.Uint(significand), nil
	}
	negated := -int64(significand)
	if negated >= 0 {
		return jsonv.Float(-float64(significand)), nil
	}
	return jsonv.Int(negated), nil
}

func (p *parser) decimal(positive bool, significand uint64, exponentBeforeDecimalPoint int32) (float64, error) {
	p.index++
	var exponentAfterDecimalPoint int32
	for {
		peeked := p.peekOrNull()
		if peeked < '0' || peeked > '9' {
			break
		}
		digit := uint64(peeked - '0')
		if overflowsUint64(significand, digit) {
			return p.decimalOverflow(positive, significand, exponentBeforeDecimalPoint+exponentAfterDecimalPoint)
		}
		p.index++
		significand = significand*10 + digit
		exponentAfterDecimalPoint--
	}
	if exponentAfterDecimalPoint == 0 {
		if _, ok := p.peek(); ok {
			return 0, p.peekError(invalidNumber)
		}
		return 0, p.peekError(eofWhileParsingValue)
	}
	exponent := exponentBeforeDecimalPoint + exponentAfterDecimalPoint
	if peeked := p.peekOrNull(); peeked == 'e' || peeked == 'E' {
		return p.exponent(positive, significand, exponent)
	}
	return p.fromParts(positive, significand, exponent)
}

func (p *parser) exponent(positive bool, significand uint64, startingExponent int32) (float64, error) {
	p.index++
	positiveExponent := true
	switch p.peekOrNull() {
	case '+':
		p.index++
	case '-':
		p.index++
		positiveExponent = false
	}
	next, ok := p.next()
	if !ok {
		return 0, p.errorHere(eofWhileParsingValue)
	}
	if next < '0' || next > '9' {
		return 0, p.errorHere(invalidNumber)
	}
	exponent := int32(next - '0')
	for {
		peeked := p.peekOrNull()
		if peeked < '0' || peeked > '9' {
			break
		}
		p.index++
		digit := int32(peeked - '0')
		if exponent >= maxInt32DividedByTen && (exponent > maxInt32DividedByTen || digit > maxInt32RemainderOfTen) {
			return p.exponentOverflow(positive, significand == 0, positiveExponent)
		}
		exponent = exponent*10 + digit
	}
	finalExponent := int64(startingExponent) - int64(exponent)
	if positiveExponent {
		finalExponent = int64(startingExponent) + int64(exponent)
	}
	return p.fromParts(positive, significand, int32(max(math.MinInt32, min(math.MaxInt32, finalExponent))))
}

func (p *parser) fromParts(positive bool, significand uint64, exponent int32) (float64, error) {
	value := float64(significand)
	for {
		magnitude := int64(exponent)
		if magnitude < 0 {
			magnitude = -magnitude
		}
		if magnitude < powersOfTenInFloatingRange {
			if exponent >= 0 {
				value *= powersOfTen[magnitude]
				if math.IsInf(value, 0) {
					return 0, p.errorHere(numberOutOfRange)
				}
			} else {
				value /= powersOfTen[magnitude]
			}
			break
		}
		if value == 0 {
			break
		}
		if exponent >= 0 {
			return 0, p.errorHere(numberOutOfRange)
		}
		value /= 1e308
		exponent += 308
	}
	if positive {
		return value, nil
	}
	return -value, nil
}

func (p *parser) longInteger(positive bool, significand uint64) (float64, error) {
	var exponent int32
	for {
		switch peeked := p.peekOrNull(); {
		case peeked >= '0' && peeked <= '9':
			p.index++
			exponent++
		case peeked == '.':
			return p.decimal(positive, significand, exponent)
		case peeked == 'e' || peeked == 'E':
			return p.exponent(positive, significand, exponent)
		default:
			return p.fromParts(positive, significand, exponent)
		}
	}
}

func (p *parser) decimalOverflow(positive bool, significand uint64, exponent int32) (float64, error) {
	for peeked := p.peekOrNull(); peeked >= '0' && peeked <= '9'; peeked = p.peekOrNull() {
		p.index++
	}
	if peeked := p.peekOrNull(); peeked == 'e' || peeked == 'E' {
		return p.exponent(positive, significand, exponent)
	}
	return p.fromParts(positive, significand, exponent)
}

func (p *parser) exponentOverflow(positive, zeroSignificand, positiveExponent bool) (float64, error) {
	if !zeroSignificand && positiveExponent {
		return 0, p.errorHere(numberOutOfRange)
	}
	for peeked := p.peekOrNull(); peeked >= '0' && peeked <= '9'; peeked = p.peekOrNull() {
		p.index++
	}
	if positive {
		return 0, nil
	}
	return math.Copysign(0, -1), nil
}

// Equal is serde_json's Value equality: objects equal whatever their key order, 1 and 1.0 unequal.
func Equal(a, b jsonv.Value) bool {
	switch left := normal(a).(type) {
	case nil:
		return normal(b) == nil
	case bool:
		right, ok := normal(b).(bool)
		return ok && left == right
	case string:
		right, ok := normal(b).(string)
		return ok && left == right
	case jsonv.Number:
		right, ok := normal(b).(jsonv.Number)
		return ok && numbersEqual(left, right)
	case []jsonv.Value:
		right, ok := normal(b).([]jsonv.Value)
		if !ok || len(left) != len(right) {
			return false
		}
		for index := range left {
			if !Equal(left[index], right[index]) {
				return false
			}
		}
		return true
	case *jsonv.Object:
		right, ok := normal(b).(*jsonv.Object)
		if !ok || objectLen(left) != objectLen(right) {
			return false
		}
		if left == nil || right == nil {
			return true
		}
		for _, key := range left.Keys() {
			leftValue, _ := left.Get(key)
			rightValue, found := right.Get(key)
			if !found || !Equal(leftValue, rightValue) {
				return false
			}
		}
		return true
	}
	return false
}

func normal(value jsonv.Value) jsonv.Value {
	switch value.(type) {
	case nil, bool, string, jsonv.Number, []jsonv.Value, *jsonv.Object:
		return value
	}
	return jsonv.From(value)
}

func objectLen(object *jsonv.Object) int {
	if object == nil {
		return 0
	}
	return object.Len()
}

func numbersEqual(left, right jsonv.Number) bool {
	if left.IsInteger() != right.IsInteger() {
		return false
	}
	if !left.IsInteger() {
		return left.Float64() == right.Float64()
	}
	leftNegative := strings.HasPrefix(left.String(), "-")
	if leftNegative != strings.HasPrefix(right.String(), "-") {
		return false
	}
	if leftNegative {
		leftValue, _ := left.Int64()
		rightValue, _ := right.Int64()
		return leftValue == rightValue
	}
	leftValue, _ := left.Uint64()
	rightValue, _ := right.Uint64()
	return leftValue == rightValue
}
